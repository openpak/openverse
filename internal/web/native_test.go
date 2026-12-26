package web

import (
	"context"
	"encoding/json"
	"github.com/openpak/openverse/internal/store"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"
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

	// Open enrollment via env var admits non-allowlisted accounts, while still rejecting empty account IDs.
	t.Setenv("COMMUNITY_OPEN_ENROLLMENT", "1")
	call("fresh", "103", "", "test-only", 200)
	emptyBody, _ := json.Marshal(map[string]string{"account": "", "name": "Demo", "community": "103", "action": "fresh"})
	emptyReq := httptest.NewRequest("POST", "/internal/community/verse", strings.NewReader(string(emptyBody)))
	emptyReq.Header.Set("X-Community-Key", "test-only")
	emptyW := httptest.NewRecorder()
	s.ServeHTTP(emptyW, emptyReq)
	if emptyW.Code != 403 {
		t.Fatalf("empty account under open enrollment status %d, want 403", emptyW.Code)
	}

	// Open enrollment signaled by the authenticated website gateway (X-Community-Enroll: member)
	// also admits non-allowlisted accounts without requiring COMMUNITY_OPEN_ENROLLMENT on OpenVerse,
	// while invalid keys are still rejected with 404.
	t.Setenv("COMMUNITY_OPEN_ENROLLMENT", "")
	enrollBody, _ := json.Marshal(map[string]string{"account": "new-member-account", "name": "NewMember", "community": "103", "action": "fresh"})
	enrollReq := httptest.NewRequest("POST", "/internal/community/verse", strings.NewReader(string(enrollBody)))
	enrollReq.Header.Set("X-Community-Key", "test-only")
	enrollReq.Header.Set("X-Community-Enroll", "member")
	enrollW := httptest.NewRecorder()
	s.ServeHTTP(enrollW, enrollReq)
	if enrollW.Code != 200 {
		t.Fatalf("enrolled header status %d, want 200", enrollW.Code)
	}

	badKeyReq := httptest.NewRequest("POST", "/internal/community/verse", strings.NewReader(string(enrollBody)))
	badKeyReq.Header.Set("X-Community-Key", "wrong")
	badKeyReq.Header.Set("X-Community-Enroll", "member")
	badKeyW := httptest.NewRecorder()
	s.ServeHTTP(badKeyW, badKeyReq)
	if badKeyW.Code != 404 {
		t.Fatalf("enrolled header with bad key status %d, want 404", badKeyW.Code)
	}
}

type recentPostsStub struct {
	store.Store
	resolveCalls int
	items        []store.RecentPost
}

func (r *recentPostsStub) Resolve(ctx context.Context, account, name string, wiiuPID *int64) (store.Identity, error) {
	r.resolveCalls++
	return r.Store.Resolve(ctx, account, name, wiiuPID)
}

func (r *recentPostsStub) RecentPosts(_ context.Context, _ string, _ int) ([]store.RecentPost, error) {
	return r.items, nil
}

func TestNativeRecentPosts(t *testing.T) {
	s := newSite(t)
	t.Setenv("COMMUNITY_VERSE_KEY", "test-only")
	t.Setenv("COMMUNITY_ACCOUNT_IDS", "")

	base := time.Date(2026, 12, 18, 12, 0, 0, 0, time.UTC)
	stub := &recentPostsStub{
		Store: s.store.(*namedStore).Store,
		items: []store.RecentPost{
			{ID: "p-pakka", CommunityID: "103", AuthorID: "2000000000", Official: true, Created: base.Add(2 * time.Minute)},
			{ID: "p-console", CommunityID: "103", AuthorID: "12345", Created: base},
			{ID: "p-web", CommunityID: "115", AuthorID: "1800000042", ParentID: "p-console", Created: base.Add(time.Minute)},
			{ID: "p-tie-a", CommunityID: "115", AuthorID: "12345", Created: base},
		},
	}
	s.store.(*namedStore).Store = stub
	s.names.Put(t.Context(), avatarKey("1800000042"), "acct-web")

	req := httptest.NewRequest("GET", "/internal/community/recent-posts", nil)
	w := httptest.NewRecorder()
	s.ServeHTTP(w, req)
	if w.Code != 404 {
		t.Fatalf("missing key status %d, want 404", w.Code)
	}

	req = httptest.NewRequest("GET", "/internal/community/recent-posts", nil)
	req.Header.Set("X-Community-Key", "test-only")
	w = httptest.NewRecorder()
	s.ServeHTTP(w, req)
	if w.Code != 403 {
		t.Fatalf("missing viewer status %d, want 403", w.Code)
	}

	t.Setenv("COMMUNITY_ACCOUNT_IDS", "demo-account")
	fetch := func() []map[string]any {
		t.Helper()
		r := httptest.NewRequest("GET", "/internal/community/recent-posts?limit=10", nil)
		r.Header.Set("X-Community-Key", "test-only")
		rw := httptest.NewRecorder()
		s.ServeHTTP(rw, r)
		if rw.Code != 200 {
			t.Fatalf("status %d, want 200: %s", rw.Code, rw.Body.String())
		}
		var out struct {
			Items []map[string]any `json:"items"`
		}
		if err := json.Unmarshal(rw.Body.Bytes(), &out); err != nil {
			t.Fatal(err)
		}
		return out.Items
	}

	items := fetch()
	_ = fetch()
	if stub.resolveCalls != 1 {
		t.Fatalf("resolveCalls = %d, want 1 (cached)", stub.resolveCalls)
	}
	if len(items) != 4 {
		t.Fatalf("len(items) = %d, want 4", len(items))
	}
	gotOrder := []string{
		items[0]["id"].(string),
		items[1]["id"].(string),
		items[2]["id"].(string),
		items[3]["id"].(string),
	}
	wantOrder := []string{"p-console", "p-tie-a", "p-web", "p-pakka"}
	for i := range wantOrder {
		if gotOrder[i] != wantOrder[i] {
			t.Fatalf("order = %v, want %v", gotOrder, wantOrder)
		}
	}
	if b := items[0]["binding"].(map[string]any); b["console"] != "12345" {
		t.Fatalf("console binding = %v", b)
	}
	if b := items[2]["binding"].(map[string]any); b["account"] != "acct-web" {
		t.Fatalf("web binding = %v", b)
	}
	if b := items[3]["binding"].(map[string]any); b["service"] != "pakka" {
		t.Fatalf("pakka binding = %v", b)
	}
}
