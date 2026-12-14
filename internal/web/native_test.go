package web

import (
	"encoding/json"
	"net/http/httptest"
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
	call("reply", "115", id, "test-only", 404)
	call("reply", "103", id, "test-only", 200)
	thread := call("thread", "103", id, "test-only", 200)["posts"].([]any)
	if len(thread) != 2 {
		t.Fatal(len(thread))
	}
	feed := call("fresh", "103", "", "test-only", 200)["posts"].([]any)
	if len(feed) == 0 || feed[0].(map[string]any)["body"] != "Sample native post" {
		t.Fatal("missing post")
	}
	t.Setenv("COMMUNITY_ACCOUNT_IDS", "")
	call("post", "103", "", "test-only", 403)
}
