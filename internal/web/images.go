package web

import (
	"bytes"
	"encoding/binary"
	"image"
	"image/gif"
	"image/jpeg"
	"image/png"
	"io"
	"net/url"
	"os"
	"strings"
)

const imageLimit = 8 << 20
const imageHint = "Choose a GIF, PNG or JPEG up to 8 MiB. GIFs can have up to 180 frames and 32 million total canvas pixels. Still images can have up to 12 million pixels."

func imagePath(id string) string {
	path := clipPath(id)
	if path == "" {
		return ""
	}
	return strings.TrimSuffix(path, ".mp4") + ".img"
}
func hasImage(id string) bool {
	path := imagePath(id)
	if path == "" {
		return false
	}
	info, e := os.Stat(path)
	return e == nil && info.Mode().IsRegular()
}

// Bound the full animation before DecodeAll allocates a palette and pixels for each frame.
// GIF data and extensions consist of length-prefixed sub-blocks ending at a zero byte.
func gifBudget(data []byte, pixels int64) bool {
	if len(data) < 13 || pixels <= 0 {
		return false
	}
	table := func(flags byte) int {
		if flags&128 == 0 {
			return 0
		}
		return 6 << uint(flags&7)
	}
	i := 13 + table(data[10])
	frames := 0
	for i < len(data) {
		switch data[i] {
		case 0x3b:
			return frames > 0
		case 0x21:
			i += 2
		case 0x2c:
			if i+10 > len(data) {
				return false
			}
			frames++
			if frames > 180 || pixels*int64(frames) > 32000000 {
				return false
			}
			i += 11 + table(data[i+9])
		default:
			return false
		}
		for {
			if i >= len(data) {
				return false
			}
			n := int(data[i])
			i += 1 + n
			if n == 0 {
				break
			}
		}
	}
	return false
}

func cleanImage(in, out string) bool {
	data, e := os.ReadFile(in)
	if e != nil || len(data) > imageLimit {
		return false
	}
	config, format, e := image.DecodeConfig(bytes.NewReader(data))
	pixels := int64(config.Width) * int64(config.Height)
	if e != nil || pixels <= 0 || pixels > 12000000 || max(config.Width, config.Height) > 8192 {
		return false
	}
	var buf bytes.Buffer
	if format == "gif" {
		if !gifBudget(data, pixels) {
			return false
		}
		g, e := gif.DecodeAll(bytes.NewReader(data))
		if e != nil || gif.EncodeAll(&buf, g) != nil {
			return false
		}
	} else {
		img, _, e := image.Decode(bytes.NewReader(data))
		if e != nil {
			return false
		}
		switch format {
		case "png":
			e = png.Encode(&buf, img)
		case "jpeg":
			e = jpeg.Encode(&buf, img, &jpeg.Options{Quality: 90})
		default:
			return false
		}
		if e != nil {
			return false
		}
	}
	return buf.Len() <= imageLimit && os.WriteFile(out, buf.Bytes(), 0600) == nil
}

func imageUpload(in string) bool {
	f, e := os.Open(in)
	if e != nil {
		return false
	}
	defer f.Close()
	var h [8]byte
	if _, e = io.ReadFull(f, h[:]); e != nil {
		return false
	}
	return string(h[:3]) == "GIF" || binary.BigEndian.Uint16(h[:2]) == 0xffd8 || string(h[1:4]) == "PNG"
}

type linkCard struct{ URL, Host, Title string }

func previewLink(body string) *linkCard {
	for _, match := range urlRe.FindAllString(body, -1) {
		raw := strings.TrimRight(match, ".,;:!?)")
		u, e := url.Parse(raw)
		if e != nil || u.User != nil || u.Hostname() == "" || strings.Contains(raw, "\\") {
			continue
		}
		parts := strings.Split(strings.Trim(u.Path, "/"), "/")
		title := strings.TrimSpace(strings.NewReplacer("-", " ", "_", " ").Replace(parts[len(parts)-1]))
		if title == "" {
			title = "Open website"
		}
		return &linkCard{raw, u.Host, title}
	}
	return nil
}
