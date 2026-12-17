package web

import (
	"context"
	"encoding/json"
	"github.com/openpak/openverse/internal/pgkv"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"testing"
)

func TestNativeWebReactions(t *testing.T) {
	dsn := os.Getenv("OPENVERSE_TEST_DB")
	if dsn == "" {
		t.Skip("OPENVERSE_TEST_DB not set")
	}
	s := newSite(t)
	db, err := pgkv.Open(context.Background(), dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	s.reactions = db
	t.Setenv("COMMUNITY_VERSE_KEY", "reaction-test")
	t.Setenv("COMMUNITY_ACCOUNT_IDS", "example")
	call := func(action, community, post, emoji string, status int) []any {
		t.Helper()
		data, _ := json.Marshal(map[string]string{"action": action, "community": community, "post": post, "account": "example", "emoji": emoji, "name": "Player", "body": "test"})
		r := httptest.NewRequest("POST", "/internal/community/verse", strings.NewReader(string(data)))
		r.Header.Set("X-Community-Key", "reaction-test")
		w := httptest.NewRecorder()
		s.ServeHTTP(w, r)
		if w.Code != status {
			t.Fatalf("%s %d", action, w.Code)
		}
		if status != 200 {
			return nil
		}
		var result map[string]any
		if err := json.Unmarshal(w.Body.Bytes(), &result); err != nil || result["canReactEmoji"] != true {
			t.Fatal(result, err)
		}
		return result["posts"].([]any)
	}
	id := call("post", "103", "", "", 200)[0].(map[string]any)["id"].(string)
	db.DeletePostReactions(context.Background(), id)
	defer db.DeletePostReactions(context.Background(), id)
	reply := call("reply", "103", id, "", 200)[0].(map[string]any)["id"].(string)
	call("react", "115", id, "🎮", 404)
	call("react", "103", id, "not emoji", 400)
	for range 2 {
		call("react", "103", id, "🎮", 200)
	}
	call("react", "103", reply, "👩🏽‍💻", 200)
	thread := call("thread", "103", id, "", 200)
	for i, e := range []string{"🎮", "👩🏽‍💻"} {
		post := thread[i].(map[string]any)
		if post["reactions"].(map[string]any)[e] != 1.0 || post["myReactions"].(map[string]any)[e] != true {
			t.Fatal(post)
		}
	}
	c := signIn(t, s, "")
	if w := do(t, s, "GET", "/posts/"+id, nil, c); w.Code != 200 || !strings.Contains(w.Body.String(), "🎮 1") || !strings.Contains(w.Body.String(), "👩🏽‍💻 1") {
		t.Fatalf("missing web counts %d", w.Code)
	}
	if w := do(t, s, "POST", "/posts/"+id+"/reaction", url.Values{"action": {"add"}, "emoji": {"🔥"}}, c); w.Code != 303 {
		t.Fatalf("web add %d", w.Code)
	}
	post := call("thread", "103", id, "", 200)[0].(map[string]any)
	if post["reactions"].(map[string]any)["🔥"] != 1.0 || post["myReactions"].(map[string]any)["🔥"] != nil {
		t.Fatal(post)
	}
	for range 2 {
		call("unreact", "103", id, "🎮", 200)
	}
	t.Setenv("COMMUNITY_ACCOUNT_IDS", "")
	call("react", "103", id, "🎮", 403)
	for _, auth := range []bool{false, true, true} {
		r := httptest.NewRequest("DELETE", "/internal/accounts/example/data", nil)
		if auth {
			r.Header.Set("Authorization", "Bearer reaction-test")
		}
		w := httptest.NewRecorder()
		s.ServeHTTP(w, r)
		if (auth && w.Code != 204) || (!auth && w.Code != 404) {
			t.Fatal(w.Code)
		}
	}
	results, err := db.Reactions(context.Background(), "example", []string{id, reply})
	if err != nil || len(results[reply].Counts) != 0 || len(results[id].Counts) != 1 || results[id].Counts["🔥"] != 1 {
		t.Fatal(results, err)
	}
}
