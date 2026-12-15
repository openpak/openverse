package web

import (
	"encoding/json"
	"github.com/openpak/openverse/internal/store"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
)

func TestNativeCommunity(t *testing.T) {
	s := newSite(t)
	t.Setenv("COMMUNITY_VERSE_KEY", "test-only")
	t.Setenv("COMMUNITY_ACCOUNT_IDS", "demo-account")
	call := func(action, community, post, key string, status int) map[string]any {
		t.Helper()
		body, _ := json.Marshal(map[string]string{"account": "demo-account", "name": "Demo", "community": community, "post": post, "action": action, "body": "Sample native post"})
		req := httptest.NewRequest("POST", "/internal/community/verse", strings.NewReader(string(body)))
		req.Header.Set("X-Community-Key", key)
		req.Header.Set("X-Community-Projection", "cards-v2")
		w := httptest.NewRecorder()
		s.ServeHTTP(w, req)
		if w.Code != status {
			t.Fatalf("%s status %d, want %d", action, w.Code, status)
		}
		var data map[string]any
		if status == 200 {
			if err := json.Unmarshal(w.Body.Bytes(), &data); err != nil {
				t.Fatal(err)
			}
		}
		return data
	}
	call("fresh", "103", "", "", 404)
	p := call("post", "103", "", "test-only", 200)["posts"].([]any)[0].(map[string]any)
	id := p["id"].(string)
	call("profile", "115", id, "test-only", 404)
	if got := call("profile", "103", id, "test-only", 200); got["account"] != "demo-account" {
		t.Fatal("wrong author")
	}
	if _, ok := p["account"]; ok {
		t.Fatal("internal identity in feed")
	}
	call("yeah", "115", id, "test-only", 404)
	for _, action := range []string{"yeah", "yeah", "unyeah", "unyeah"} {
		got := call(action, "103", id, "test-only", 200)["posts"].([]any)[0].(map[string]any)
		want := 0.0
		if action == "yeah" {
			want = 1
		}
		if got["yeahs"] != want || got["yeahed"] != (want == 1) {
			t.Fatalf("wrong reaction: %v", got)
		}
	}
	call("reply", "115", id, "test-only", 404)
	call("reply", "103", id, "test-only", 200)
	thread := call("thread", "103", id, "test-only", 200)["posts"].([]any)
	if len(thread) != 2 {
		t.Fatal(len(thread))
	}
	reply := thread[1].(map[string]any)["id"].(string)
	call("yeah", "103", reply, "test-only", 200)
	if call("thread", "103", id, "test-only", 200)["posts"].([]any)[1].(map[string]any)["yeahed"] != true {
		t.Fatal("missing reply heart")
	}
	feed := call("fresh", "103", "", "test-only", 200)["posts"].([]any)
	if len(feed) == 0 || feed[0].(map[string]any)["body"] != "Sample native post" {
		t.Fatal("missing post")
	}
	if p["canDelete"] != true || thread[1].(map[string]any)["canDelete"] != true {
		t.Fatal("missing author actions")
	}
	other, err := s.store.CreatePost(t.Context(), "1000000005", "103", store.NewPost{Body: "other"})
	if err != nil {
		t.Fatal(err)
	}
	call("delete", "103", other.ID, "test-only", 404)
	call("delete", "115", id, "test-only", 404)
	call("delete", "103", "../bad", "test-only", 400)
	call("delete", "103", id, "wrong", 404)
	t.Setenv("OPENVERSE_CLIP_DIR", t.TempDir())
	for _, f := range []string{imagePath(reply), clipPath(reply)} {
		if err := os.WriteFile(f, []byte("fixture"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	if call("delete", "103", reply, "test-only", 200)["deleted"] != reply || hasImage(reply) || hasVideo(reply) {
		t.Fatal("reply or media left behind")
	}
	if len(call("thread", "103", id, "test-only", 200)["posts"].([]any)) != 1 {
		t.Fatal("reply still visible")
	}
	call("delete", "103", reply, "test-only", 404)
	call("delete", "103", id, "test-only", 200)
	call("thread", "103", id, "test-only", 404)
	if _, err := s.store.Post(t.Context(), "1000000005", other.ID); err != nil {
		t.Fatal(err)
	}
	t.Setenv("COMMUNITY_ACCOUNT_IDS", "")
	call("post", "103", "", "test-only", 403)
}
