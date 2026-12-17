package web

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"image"
	"image/color"
	"image/gif"
	"image/jpeg"
	"image/png"
	"net/http/httptest"
	"testing"
)

func TestPostImages(t *testing.T) {
	t.Setenv("OPENVERSE_CLIP_DIR", t.TempDir())
	t.Setenv("COMMUNITY_VERSE_KEY", "test-only")
	t.Setenv("COMMUNITY_ACCOUNT_IDS", "demo-account")
	s := newSite(t)
	img := image.NewPaletted(image.Rect(0, 0, 2, 2), color.Palette{color.Black, color.White})
	for _, kind := range []string{"gif", "png", "jpeg"} {
		var b bytes.Buffer
		switch kind {
		case "gif":
			g := &gif.GIF{Image: []*image.Paletted{img, img}, Delay: []int{5, 10}}
			if e := gif.EncodeAll(&b, g); e != nil {
				t.Fatal(e)
			}
			if gifBudget(b.Bytes(), 20000000) {
				t.Fatal("excessive frame budget")
			}
		case "png":
			png.Encode(&b, img)
		case "jpeg":
			jpeg.Encode(&b, img, nil)
		}
		r := httptest.NewRequest("POST", "/internal/community/verse", &b)
		r.Header.Set("X-Community-Key", "test-only")
		r.Header.Set("Content-Type", "image/"+kind)
		r.Header.Set("X-OpenVerse-Post", base64.URLEncoding.EncodeToString([]byte(`{"account":"demo-account","name":"Demo","community":"103","action":"post","body":"https://example.org/a-link"}`)))
		w := httptest.NewRecorder()
		s.ServeHTTP(w, r)
		var result struct {
			Posts []struct {
				ID         string
				Attachment bool
			}
		}
		if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &result) != nil || len(result.Posts) != 1 || !result.Posts[0].Attachment {
			t.Fatalf("%s %d %s", kind, w.Code, w.Body.String())
		}
		w = do(t, s, "GET", "/posts/"+result.Posts[0].ID+"/media", nil)
		if w.Code != 200 || w.Header().Get("Content-Type") != "image/"+kind {
			t.Fatalf("image %d %s", w.Code, w.Header())
		}
		if kind == "gif" {
			g, e := gif.DecodeAll(w.Body)
			if e != nil || len(g.Image) != 2 || g.Delay[1] != 10 {
				t.Fatal("lost animation")
			}
		}
	}
}
func TestLinkCard(t *testing.T) {
	if previewLink("javascript:bad https://me:password@example.org") != nil {
		t.Fatal("unsafe link")
	}
	c := previewLink("Look https://example.org/my-guide?ref=123.")
	if c == nil || c.Host != "example.org" || c.Title != "my guide" || c.URL != "https://example.org/my-guide?ref=123" {
		t.Fatal(c)
	}
}
