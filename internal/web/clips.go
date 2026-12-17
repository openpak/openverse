package web

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

const clipLimit = 16 << 20
const clipHint = "Choose an MP4 up to 16 MiB and 60 seconds with H.264 video (up to 1920 × 1080) and optional AAC audio."

var formSlots = make(chan struct{}, 3)
var clipSlot = make(chan struct{}, 1)

func clipDir() string { return os.Getenv("OPENVERSE_CLIP_DIR") }
func clipPath(id string) string {
	if clipDir() == "" || !nativePostID.MatchString(id) {
		return ""
	}
	return filepath.Join(clipDir(), id+".mp4")
}
func hasVideo(id string) bool {
	path := clipPath(id)
	if path == "" {
		return false
	}
	info, e := os.Stat(path)
	return e == nil && info.Mode().IsRegular()
}

func (s *Site) video(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	id := r.PathValue("id")
	isImage := strings.HasSuffix(r.URL.Path, "/media")
	if (isImage && !hasImage(id)) || (!isImage && !hasVideo(id)) {
		http.NotFound(w, r)
		return
	}
	p, e := s.store.Post(r.Context(), "", id)
	if e != nil || p.Removed || p.ID != id {
		http.NotFound(w, r)
		return
	}
	if p.ParentID != "" {
		parent, e := s.store.Post(r.Context(), "", p.ParentID)
		if e != nil || parent.Removed {
			http.NotFound(w, r)
			return
		}
	}
	if isImage {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		// An .img extension maps to a disk image on some hosts. Sniff the
		// re-encoded bytes instead, including on range requests.
		file, err := os.Open(imagePath(id))
		if err != nil {
			http.NotFound(w, r)
			return
		}
		defer file.Close()
		http.ServeContent(w, r, "", time.Time{}, file)
		return
	}
	w.Header().Set("Content-Type", "video/mp4")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	http.ServeFile(w, r, clipPath(id))
}

// Keep only the selected audio and video tracks. Never follow external data references.
func normalizeClip(ctx context.Context, in, out string) bool {
	args := []string{"-v", "error", "-protocol_whitelist", "file", "-f", "mov", "-enable_drefs", "0", "-use_absolute_path", "0", "-i", in}
	probe := exec.CommandContext(ctx, "ffprobe", append(args, "-show_entries", "format=duration:stream=codec_name,codec_type,width,height", "-of", "json")...)
	var data struct {
		Format  struct{ Duration string }
		Streams []struct {
			Codec         string `json:"codec_name"`
			Kind          string `json:"codec_type"`
			Width, Height int
		}
	}
	b, e := probe.Output()
	if e != nil || json.Unmarshal(b, &data) != nil {
		return false
	}
	d, e := strconv.ParseFloat(data.Format.Duration, 64)
	if e != nil || !(d > 0 && d <= 60) {
		return false
	}
	video := false
	for _, st := range data.Streams {
		switch st.Kind {
		case "video":
			if video || st.Codec != "h264" || st.Width < 1 || st.Height < 1 || max(st.Width, st.Height) > 1920 || min(st.Width, st.Height) > 1080 {
				return false
			}
			video = true
		case "audio":
			if st.Codec != "aac" {
				return false
			}
		default:
			return false
		}
	}
	return video && exec.CommandContext(ctx, "ffmpeg", append(args, "-nostdin", "-map", "0:v:0", "-map", "0:a:0?", "-map_metadata", "-1", "-map_chapters", "-1", "-c", "copy", "-t", "60", "-fs", "16777216", "-movflags", "+faststart", "-f", "mp4", out)...).Run() == nil
}

type pendingClip struct {
	dir   string
	image bool
}

func (c pendingClip) close() {
	if c.dir != "" {
		os.RemoveAll(c.dir)
		<-clipSlot
	}
}
func (c pendingClip) attach(id string) error {
	if c.dir == "" {
		return nil
	}
	path := clipPath(id)
	if c.image {
		path = imagePath(id)
	}
	return os.Rename(filepath.Join(c.dir, "ready"), path)
}
func stageClip(w http.ResponseWriter, r *http.Request, src io.Reader) (pendingClip, bool) {
	var empty pendingClip
	if src == nil {
		return empty, true
	}
	if clipDir() == "" {
		http.Error(w, "Attachment unavailable", 503)
		return empty, false
	}
	select {
	case clipSlot <- struct{}{}:
	default:
		http.Error(w, "Attachment busy", 429)
		return empty, false
	}
	dir, e := os.MkdirTemp(clipDir(), ".upload-")
	if e != nil {
		<-clipSlot
		http.Error(w, "Attachment unavailable", 503)
		return empty, false
	}
	c := pendingClip{dir: dir}
	ok := false
	defer func() {
		if !ok {
			c.close()
		}
	}()
	files, e := os.ReadDir(clipDir())
	if e != nil || len(files) > 512 {
		http.Error(w, "Attachment storage full", 507)
		return empty, false
	}
	in := filepath.Join(dir, "input")
	f, e := os.Create(in)
	if e != nil {
		http.Error(w, "Attachment unavailable", 503)
		return empty, false
	}
	n, e := io.Copy(f, io.LimitReader(src, clipLimit+1))
	closeErr := f.Close()
	if e != nil || closeErr != nil || n > clipLimit {
		http.Error(w, clipHint, 413)
		return empty, false
	}
	ctx, cancel := context.WithTimeout(r.Context(), 12*time.Second)
	defer cancel()
	if imageUpload(in) {
		if !cleanImage(in, filepath.Join(dir, "ready")) {
			http.Error(w, imageHint, 422)
			return empty, false
		}
		c.image = true
	} else if !normalizeClip(ctx, in, filepath.Join(dir, "ready")) {
		http.Error(w, clipHint, 422)
		return empty, false
	}
	ok = true
	return c, true
}

func reserveComposer(w http.ResponseWriter, r *http.Request) (func(), bool) {
	if !strings.HasPrefix(r.Header.Get("Content-Type"), "multipart/form-data") {
		return func() {}, true
	}
	select {
	case formSlots <- struct{}{}:
		return func() { <-formSlots }, true
	default:
		http.Error(w, "Composer busy", 429)
		return nil, false
	}
}

func parseComposer(w http.ResponseWriter, r *http.Request) error {
	if strings.HasPrefix(r.Header.Get("Content-Type"), "multipart/form-data") {
		r.Body = http.MaxBytesReader(w, r.Body, clipLimit+(256<<10))
		return r.ParseMultipartForm(clipLimit + (256 << 10))
	}
	r.Body = http.MaxBytesReader(w, r.Body, 256<<10)
	return r.ParseForm()
}
func formClip(w http.ResponseWriter, r *http.Request) (pendingClip, bool) {
	f, _, e := r.FormFile("video")
	if e == http.ErrMissingFile || e == http.ErrNotMultipart {
		return pendingClip{}, true
	}
	if e != nil {
		http.Error(w, clipHint, 400)
		return pendingClip{}, false
	}
	defer f.Close()
	if strings.TrimSpace(r.FormValue("body")) == "" {
		http.Error(w, "Add a caption", 422)
		return pendingClip{}, false
	}
	return stageClip(w, r, f)
}
func nativeInput(w http.ResponseWriter, r *http.Request) (io.Reader, io.Reader) {
	switch r.Header.Get("Content-Type") {
	case "video/mp4", "image/gif", "image/png", "image/jpeg":
		return base64.NewDecoder(base64.URLEncoding, io.LimitReader(strings.NewReader(r.Header.Get("X-OpenVerse-Post")), 11000)), r.Body
	}
	return http.MaxBytesReader(w, r.Body, 8192), nil
}
func removeClip(id string) {
	if path := imagePath(id); path != "" {
		_ = os.Remove(path)
	}
	if path := clipPath(id); path != "" {
		_ = os.Remove(path)
	}
}
