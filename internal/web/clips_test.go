package web

import (
	"bytes"
	"encoding/base64"
	"mime/multipart"
	"net/http/httptest"
	"os/exec"
	"strings"
	"testing"
)

func TestVideo(t *testing.T) {
	if _, e := exec.LookPath("ffmpeg"); e != nil {
		t.Skip("requires ffmpeg")
	}
	data, e := exec.Command("ffmpeg", "-v", "error", "-f", "lavfi", "-i", "color=size=64x64:duration=1", "-c:v", "libx264", "-movflags", "frag_keyframe+empty_moov", "-f", "mp4", "pipe:1").Output()
	if e != nil {
		t.Fatal(e)
	}
	t.Setenv("OPENVERSE_CLIP_DIR", t.TempDir())
	s := newSite(t)
	c := signIn(t, s, "")
	var b bytes.Buffer
	m := multipart.NewWriter(&b)
	m.WriteField("body", "clip test")
	m.WriteField("community", "101")
	m.WriteField("spoiler", "1")
	f, _ := m.CreateFormFile("video", "clip.mp4")
	f.Write(data)
	m.Close()
	r := httptest.NewRequest("POST", "/new", &b)
	r.Header.Set("Content-Type", m.FormDataContentType())
	r.AddCookie(c)
	w := httptest.NewRecorder()
	s.ServeHTTP(w, r)
	loc := w.Header().Get("Location")
	if w.Code != 303 || !strings.Contains(do(t, s, "GET", loc, nil, c).Body.String(), loc+"/video") {
		t.Fatalf("publish %d %s %s", w.Code, loc, w.Body.String())
	}
	r = httptest.NewRequest("GET", loc+"/video", nil)
	r.Header.Set("Range", "bytes=0-15")
	w = httptest.NewRecorder()
	s.ServeHTTP(w, r)
	if w.Code != 206 || w.Body.Len() != 16 {
		t.Fatalf("range %d", w.Code)
	}
	do(t, s, "POST", loc+"/delete", nil, c)
	if do(t, s, "GET", loc+"/video", nil, c).Code != 404 {
		t.Fatal("deleted clip accessible")
	}
	t.Setenv("COMMUNITY_VERSE_KEY", "test-only")
	t.Setenv("COMMUNITY_ACCOUNT_IDS", "demo-account")
	for _, test := range []struct {
		data []byte
		want int
	}{{[]byte("fake"), 422}, {data, 200}} {
		r = httptest.NewRequest("POST", "/internal/community/verse", bytes.NewReader(test.data))
		r.Header.Set("X-Community-Key", "test-only")
		r.Header.Set("Content-Type", "video/mp4")
		r.Header.Set("X-OpenVerse-Post", base64.URLEncoding.EncodeToString([]byte(`{"account":"demo-account","name":"Demo","community":"103","action":"post","body":"Testing video"}`)))
		w = httptest.NewRecorder()
		s.ServeHTTP(w, r)
		if w.Code != test.want || w.Code == 200 && !strings.Contains(w.Body.String(), `"video":true`) {
			t.Fatalf("native %d %s", w.Code, w.Body.String())
		}
	}
}
