package web

import (
	"strings"
	"testing"
)

func TestCommunityComposer(t *testing.T) {
	s := newSite(t)
	c := signIn(t, s, "")
	for _, tt := range []struct{ id, ref, want string }{
		{"103", "mk8d-73", "https://kart.openpak.org/mk8d/tournaments/73"},
		{"115", "mk8-4", "https://kart.openpak.org/tournaments/4"},
		{"119", "s3-1800000000", "https://splat.openpak.org/splatoon3"},
		{"103", "mk8-73", ""}, {"103", "mk8d-4%2Fsecret", ""}, {"103", "mk8d-0", ""}, {"103", "mk8d-4294967296", ""},
	} {
		w := do(t, s, "GET", "/new?community="+tt.id+"&event="+tt.ref+"&body=secret&room=private", nil, c)
		html := w.Body.String()
		if w.Code != 200 || !strings.Contains(html, "data-body>") || strings.Contains(html, "secret") || (tt.want == "" && !strings.Contains(html, "data-body></textarea>")) || !strings.Contains(html, tt.want+"</textarea>") {
			t.Errorf("composer %s %s: %d", tt.id, tt.ref, w.Code)
		}
	}
}

func TestPilotLink(t *testing.T) {
	s := newSite(t)
	c := signIn(t, s, "")
	for _, ids := range []string{"", "someone-else", "other, demo-account"} {
		t.Setenv("COMMUNITY_OPEN_ENROLLMENT", "")
		t.Setenv("COMMUNITY_ACCOUNT_IDS", ids)
		res := do(t, s, "GET", "/communities/101", nil, c)
		if strings.Contains(res.Body.String(), "account/community?verse=101") != strings.Contains(ids, "demo-account") {
			t.Fatal("unexpected pilot link", ids)
		}
	}
	t.Setenv("COMMUNITY_ACCOUNT_IDS", "")
	t.Setenv("COMMUNITY_OPEN_ENROLLMENT", "1")
	res := do(t, s, "GET", "/communities/101", nil, c)
	if !strings.Contains(res.Body.String(), "account/community?verse=101") {
		t.Fatal("expected community link under open enrollment")
	}
}
