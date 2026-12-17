package web

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/openpak/openverse/internal/demo"
	"github.com/openpak/openverse/internal/store"
)

type reportingStore struct {
	store.Store
	viewer, target, note string
	reason, received     int
	reject               bool
}

func (s *reportingStore) ReportPost(_ context.Context, viewer, post string, reason int, note string) error {
	if s.reject {
		return store.ErrRateLimit
	}
	s.viewer, s.target, s.reason, s.note = viewer, post, reason, note
	s.received++
	return nil
}
func TestNativeReports(t *testing.T) {
	site := newSite(t)
	db := &reportingStore{Store: site.store}
	site.store = db
	t.Setenv("COMMUNITY_VERSE_KEY", "test-only")
	t.Setenv("COMMUNITY_ACCOUNT_IDS", "demo-account")
	call := func(action, community, target string, reason int, note string, status int) map[string]any {
		t.Helper()
		body, _ := json.Marshal(map[string]any{"account": "demo-account", "name": "Demo", "community": community, "action": action, "post": target, "reason": reason, "body": note})
		req := httptest.NewRequest("POST", "/internal/community/verse", strings.NewReader(string(body)))
		req.Header.Set("X-Community-Key", "test-only")
		req.Header.Set("X-Community-Projection", "cards-v2")
		w := httptest.NewRecorder()
		site.ServeHTTP(w, req)
		if w.Code != status {
			t.Fatalf("%s %s: %d", action, target, w.Code)
		}
		var data map[string]any
		if status == 200 {
			if err := json.Unmarshal(w.Body.Bytes(), &data); err != nil {
				t.Fatal(err)
			}
		}
		return data
	}
	own, err := db.CreatePost(t.Context(), demo.Me, "103", store.NewPost{Body: "Mine"})
	if err != nil {
		t.Fatal(err)
	}
	other, err := db.CreatePost(t.Context(), "1000000005", "103", store.NewPost{Body: "Other"})
	if err != nil {
		t.Fatal(err)
	}
	reply, err := db.Reply(t.Context(), "1000000005", own.ID, store.NewPost{Body: "Reply"})
	if err != nil {
		t.Fatal(err)
	}
	posts := call("thread", "103", own.ID, 0, "", 200)["posts"].([]any)
	if posts[0].(map[string]any)["canReport"] != false || posts[1].(map[string]any)["canReport"] != true {
		t.Fatal("incorrect report permissions")
	}
	call("report", "103", own.ID, 11, "", 404)
	call("report", "115", reply.ID, 11, "", 404)
	call("report", "103", reply.ID, 0, "", 400)
	call("report", "103", reply.ID, 13, strings.Repeat("語", 281), 400)
	call("report", "103", reply.ID, 13, "a\x00b", 400)
	if db.received != 0 {
		t.Fatal("invalid report reached store")
	}
	for _, reason := range []int{9, 11, 12, 13, 15, 20, 23} {
		data := call("report", "103", reply.ID, reason, " private note ", 200)
		if len(data) != 1 || data["reported"] != reply.ID || db.viewer != demo.Me || db.reason != reason || db.target != reply.ID || db.note != "private note" {
			t.Fatal("report payload")
		}
	}
	call("report", "103", other.ID, 9, strings.Repeat("語", 280), 200)
	db.reject = true
	call("report", "103", other.ID, 20, "", 429)
	if err := db.DeletePost(t.Context(), demo.Me, own.ID); err != nil {
		t.Fatal(err)
	}
	call("report", "103", reply.ID, 11, "", 404)
}
