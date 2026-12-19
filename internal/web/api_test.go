package web

import (
	"encoding/json"
	"net/http"
	"testing"
)

func TestPublicAPICommunitiesAndPosts(t *testing.T) {
	s := newSite(t)

	// List communities without authentication.
	rec := do(t, s, "GET", "/api/v1/communities?limit=5&offset=0", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/v1/communities: status %d, body %s", rec.Code, rec.Body.String())
	}
	if got := rec.Header().Get("Access-Control-Allow-Origin"); got != "*" {
		t.Fatalf("expected CORS *, got %q", got)
	}
	var list struct {
		Total    int            `json:"total"`
		Offset   int            `json:"offset"`
		Limit    int            `json:"limit"`
		Consoles []string       `json:"consoles"`
		Items    []apiCommunity `json:"items"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &list); err != nil {
		t.Fatalf("decode communities: %v", err)
	}
	if list.Total == 0 || len(list.Items) == 0 || list.Limit != 5 {
		t.Fatalf("unexpected communities payload: total=%d len=%d limit=%d", list.Total, len(list.Items), list.Limit)
	}

	// Filter by kind=rooms and q.
	roomsRec := do(t, s, "GET", "/api/v1/communities?kind=rooms", nil)
	if roomsRec.Code != http.StatusOK {
		t.Fatalf("rooms status %d", roomsRec.Code)
	}
	var rooms struct {
		Items []apiCommunity `json:"items"`
	}
	if err := json.Unmarshal(roomsRec.Body.Bytes(), &rooms); err != nil {
		t.Fatal(err)
	}
	for _, c := range rooms.Items {
		if !c.General {
			t.Fatalf("expected general room, got %+v", c)
		}
	}

	// Single community detail.
	firstID := list.Items[0].ID
	comRec := do(t, s, "GET", "/api/v1/communities/"+firstID, nil)
	if comRec.Code != http.StatusOK {
		t.Fatalf("GET /api/v1/communities/%s: status %d", firstID, comRec.Code)
	}
	var com apiCommunity
	if err := json.Unmarshal(comRec.Body.Bytes(), &com); err != nil {
		t.Fatal(err)
	}
	if com.ID != firstID {
		t.Fatalf("got community %q want %q", com.ID, firstID)
	}

	// Missing community returns 404 JSON.
	if rec := do(t, s, "GET", "/api/v1/communities/999999999", nil); rec.Code != http.StatusNotFound {
		t.Fatalf("missing community status %d want 404", rec.Code)
	}

	// Community posts (fresh and popular).
	postsRec := do(t, s, "GET", "/api/v1/communities/"+firstID+"/posts?sort=fresh&limit=10", nil)
	if postsRec.Code != http.StatusOK {
		t.Fatalf("GET community posts status %d: %s", postsRec.Code, postsRec.Body.String())
	}
	var feed struct {
		Community apiCommunity `json:"community"`
		Sort      string       `json:"sort"`
		Limit     int          `json:"limit"`
		Items     []apiPost    `json:"items"`
	}
	if err := json.Unmarshal(postsRec.Body.Bytes(), &feed); err != nil {
		t.Fatal(err)
	}
	if feed.Sort != "fresh" || feed.Community.ID != firstID {
		t.Fatalf("unexpected community posts response: %+v", feed)
	}
	popRec := do(t, s, "GET", "/api/v1/communities/"+firstID+"/posts?sort=popular", nil)
	if popRec.Code != http.StatusOK {
		t.Fatalf("popular community posts status %d", popRec.Code)
	}

	// Preflight OPTIONS.
	optRec := do(t, s, "OPTIONS", "/api/v1/communities", nil)
	if optRec.Code != http.StatusNoContent || optRec.Header().Get("Access-Control-Allow-Origin") != "*" {
		t.Fatalf("OPTIONS status %d cors=%q", optRec.Code, optRec.Header().Get("Access-Control-Allow-Origin"))
	}
}

func TestPublicAPIPostsRepliesUsersAndFeed(t *testing.T) {
	s := newSite(t)

	// Single post and replies.
	postRec := do(t, s, "GET", "/api/v1/posts/p101", nil)
	if postRec.Code != http.StatusOK {
		t.Fatalf("GET /api/v1/posts/p101 status %d: %s", postRec.Code, postRec.Body.String())
	}
	var p apiPost
	if err := json.Unmarshal(postRec.Body.Bytes(), &p); err != nil {
		t.Fatal(err)
	}
	if p.ID != "p101" || p.Author.ID == "" {
		t.Fatalf("unexpected post: %+v", p)
	}

	repRec := do(t, s, "GET", "/api/v1/posts/p101/replies?sort=newest", nil)
	if repRec.Code != http.StatusOK {
		t.Fatalf("GET replies status %d: %s", repRec.Code, repRec.Body.String())
	}
	var replies struct {
		PostID string    `json:"post_id"`
		Sort   string    `json:"sort"`
		Items  []apiPost `json:"items"`
	}
	if err := json.Unmarshal(repRec.Body.Bytes(), &replies); err != nil {
		t.Fatal(err)
	}
	if replies.PostID != "p101" || replies.Sort != "newest" {
		t.Fatalf("unexpected replies payload: %+v", replies)
	}

	// User profile & posts.
	uRec := do(t, s, "GET", "/api/v1/users/"+p.Author.ID, nil)
	if uRec.Code != http.StatusOK {
		t.Fatalf("GET user status %d: %s", uRec.Code, uRec.Body.String())
	}
	var prof apiProfile
	if err := json.Unmarshal(uRec.Body.Bytes(), &prof); err != nil {
		t.Fatal(err)
	}
	if prof.ID != p.Author.ID {
		t.Fatalf("got user %q want %q", prof.ID, p.Author.ID)
	}

	upRec := do(t, s, "GET", "/api/v1/users/"+p.Author.ID+"/posts", nil)
	if upRec.Code != http.StatusOK {
		t.Fatalf("GET user posts status %d: %s", upRec.Code, upRec.Body.String())
	}

	// Feed requires OpenVerse site session and never returns wildcard CORS.
	anonFeed := do(t, s, "GET", "/api/v1/feed", nil)
	if anonFeed.Code != http.StatusUnauthorized {
		t.Fatalf("anonymous /api/v1/feed status %d want 401", anonFeed.Code)
	}
	if anonFeed.Header().Get("Access-Control-Allow-Origin") != "" {
		t.Fatalf("feed must not set wildcard CORS")
	}

	c := signIn(t, s, "")
	authedFeed := do(t, s, "GET", "/api/v1/feed?scope=everyone&limit=5", nil, c)
	if authedFeed.Code != http.StatusOK {
		t.Fatalf("signed-in /api/v1/feed status %d: %s", authedFeed.Code, authedFeed.Body.String())
	}
	var feedResp struct {
		Scope string    `json:"scope"`
		Limit int       `json:"limit"`
		Items []apiPost `json:"items"`
	}
	if err := json.Unmarshal(authedFeed.Body.Bytes(), &feedResp); err != nil {
		t.Fatal(err)
	}
	if feedResp.Scope != "everyone" || feedResp.Limit != 5 {
		t.Fatalf("unexpected feed payload: %+v", feedResp)
	}
}
