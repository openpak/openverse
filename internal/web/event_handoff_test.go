package web

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/openpak/openverse/internal/demo"
	"github.com/openpak/openverse/internal/store"
)

type draftStore struct {
	store.Store
	mode       string
	firstVisit bool
	writes     int
}

func (d *draftStore) Resolve(ctx context.Context, account, name string, pid *int64) (store.Identity, error) {
	id, err := d.Store.Resolve(ctx, account, name, pid)
	id.RulesAccepted = !d.firstVisit
	return id, err
}

func (d *draftStore) Viewer(ctx context.Context, id string) (store.Viewer, error) {
	if d.mode == "down" {
		return store.Viewer{}, errors.New("viewer unavailable")
	}
	if d.mode == "different" {
		return store.Viewer{ID: "someone-else"}, nil
	}
	v, err := d.Store.Viewer(ctx, id)
	v.ReadOnly = d.mode != ""
	v.Off = d.mode == "off"
	return v, err
}

func (d *draftStore) CreatePost(ctx context.Context, viewer, community string, n store.NewPost) (store.Post, error) {
	d.writes++
	return d.Store.CreatePost(ctx, viewer, community, n)
}

func draftCookie(t *testing.T, w *httptest.ResponseRecorder, name string) *http.Cookie {
	t.Helper()
	for _, c := range w.Result().Cookies() {
		if c.Name == name && c.Value != "" {
			return c
		}
	}
	t.Fatalf("missing %s", name)
	return nil
}

func TestCalendarSignInAndPost(t *testing.T) {
	core := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "POST" || r.URL.Path != "/internal/sso/token" || r.FormValue("code") != "fixture" || r.FormValue("code_verifier") == "" {
			w.WriteHeader(400)
			return
		}
		w.Write([]byte(`{"account_id":"demo-account","display_name":"Player"}`))
	}))
	defer core.Close()
	for _, tt := range []struct {
		id, ref, link string
		first         bool
	}{
		{"103", "mk8d-73", "https://kart.openpak.org/mk8d/tournaments/73", false},
		{"115", "mk8-73", "https://kart.openpak.org/tournaments/73", true},
		{"119", "s3-1800000000", "https://splat.openpak.org/splatoon3", false},
	} {
		t.Run(tt.ref, func(t *testing.T) {
			s := newSite(t)
			d := &draftStore{Store: s.store, firstVisit: tt.first}
			s.store = d
			s.cfg.Demo = false
			s.cfg.CoreURL = core.URL
			s.cfg.SSOSecret = "fixture"
			path := "/new?community=" + tt.id + "&event=" + tt.ref
			start := do(t, s, "GET", path, nil)
			login := do(t, s, "GET", start.Header().Get("Location"), nil)
			auth, err := login.Result().Location()
			if err != nil || auth.Query().Get("state") == "" {
				t.Fatal("missing account redirect")
			}
			cb := do(t, s, "GET", "/auth/callback?code=fixture&state="+auth.Query().Get("state"), nil, draftCookie(t, login, flowCookie))
			if cb.Code != 303 || cb.Header().Get("Location") != path {
				t.Fatal("event lost on callback")
			}
			c := draftCookie(t, cb, cookieName)
			draft := do(t, s, "GET", path, nil, c)
			if tt.first {
				if draft.Code != 303 || draft.Header().Get("Location") != "/welcome?next="+url.QueryEscape(path) {
					t.Fatal("missing welcome")
				}
				rules := do(t, s, "GET", draft.Header().Get("Location"), nil, c)
				if !strings.Contains(rules.Body.String(), strings.ReplaceAll(path, "&", "&amp;")) {
					t.Fatal("missing draft on rules page")
				}
				accept := do(t, s, "POST", "/welcome", url.Values{"next": {path}}, c)
				if accept.Header().Get("Location") != path {
					t.Fatal("event lost after accepting rules")
				}
				c = draftCookie(t, accept, cookieName)
				draft = do(t, s, "GET", path, nil, c)
			}
			if draft.Code != 200 || !strings.Contains(draft.Body.String(), tt.link+"</textarea>") || !strings.Contains(draft.Body.String(), `name="community" value="`+tt.id+`"`) || d.writes != 0 {
				t.Fatal("expected an unsent draft for the selected game")
			}
			post := do(t, s, "POST", "/new", url.Values{"community": {tt.id}, "body": {"See you there! " + tt.link}}, c)
			if post.Code != 303 || d.writes != 1 {
				t.Fatal("expected one explicit post")
			}
			public := do(t, s, "GET", post.Header().Get("Location"), nil)
			if public.Code != 200 || !strings.Contains(public.Body.String(), `href="`+tt.link+`"`) || !strings.Contains(public.Body.String(), "See you there!") {
				t.Fatal("public thread missing link or message")
			}
		})
	}
}

func TestCalendarRevocation(t *testing.T) {
	for _, mode := range []string{"read", "off", "down", "different"} {
		t.Run(mode, func(t *testing.T) {
			s := newSite(t)
			d := &draftStore{Store: s.store}
			s.store = d
			c := signIn(t, s, "")
			path := "/new?community=103&event=mk8d-73"
			if w := do(t, s, "GET", path, nil, c); !strings.Contains(w.Body.String(), "tournaments/73</textarea>") {
				t.Fatal("draft missing")
			}
			d.mode = mode
			w := do(t, s, "POST", "/new", url.Values{"community": {"103"}, "body": {"test"}}, c)
			if d.writes != 0 || (w.Code != 403 && w.Header().Get("Location") != "/welcome/off") {
				t.Fatalf("write after access changed: %d", w.Code)
			}
			if v := s.access(t.Context(), Me{ID: demo.Me}); !v.ReadOnly {
				t.Fatal("previous grant still cached")
			}
			if w := do(t, s, "GET", path, nil, c); strings.Contains(w.Body.String(), "data-body>") {
				t.Fatal("composer available after revocation")
			}
			d.mode = ""
			if w := do(t, s, "GET", path, nil, c); !strings.Contains(w.Body.String(), "tournaments/73</textarea>") || d.writes != 0 {
				t.Fatal("restoring access should reopen the draft without posting")
			}
		})
	}
}

func TestExpiredViewerOnFailure(t *testing.T) {
	s := newSite(t)
	s.store = &draftStore{Store: s.store, mode: "down"}
	for _, off := range []bool{false, true} {
		s.acc[demo.Me] = accessEntry{at: time.Now().Add(-2 * accessTTL), v: store.Viewer{ID: demo.Me, Moderator: true, Off: off}}
		v := s.access(t.Context(), Me{ID: demo.Me})
		if !v.ReadOnly || v.Moderator || v.Off != off {
			t.Fatal("expired privileges retained or restriction lost")
		}
	}
}
