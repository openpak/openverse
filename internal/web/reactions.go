package web

import (
	"context"
	"crypto/subtle"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"

	"github.com/openpak/openverse/internal/pgkv"
	"github.com/openpak/openverse/internal/store"
)

func (s *Site) reactionSummary(ctx context.Context, account string, posts []store.Post) (map[string]pgkv.Summary, error) {
	if s.reactions == nil {
		return nil, nil
	}
	ids := make([]string, 0, len(posts))
	for _, p := range posts {
		if !p.Removed {
			ids = append(ids, p.ID)
		}
	}
	return s.reactions.Reactions(ctx, account, ids)
}

func (s *Site) setReaction(ctx context.Context, account string, p store.Post, emoji string, add bool) error {
	if s.reactions == nil || account == "" {
		return store.ErrForbidden
	}
	if !s.tries.allow("reaction:"+account, 120, time.Minute) {
		return store.ErrRateLimit
	}
	return s.reactions.React(ctx, account, p.ID, p.ParentID, emoji, add)
}

func (s *Site) reaction(w http.ResponseWriter, r *http.Request) {
	noStore(w)
	me, ok := s.canWrite(w, r)
	if !ok {
		return
	}
	ctx := r.Context()
	viewer, err := s.store.Viewer(ctx, me.ID)
	if err != nil || viewer.ReadOnly || viewer.Off || !me.Rules || me.Account == "" {
		s.fail(w, r, store.ErrForbidden)
		return
	}
	id := r.PathValue("id")
	if !nativePostID.MatchString(id) {
		http.NotFound(w, r)
		return
	}
	p, err := s.store.Post(ctx, me.ID, id)
	if err != nil || p.Removed || p.ID != id {
		http.NotFound(w, r)
		return
	}
	com, err := s.store.Community(ctx, me.ID, p.Community.ID)
	if err != nil || com.ID != p.Community.ID || com.Family {
		http.NotFound(w, r)
		return
	}
	if p.ParentID != "" {
		parent, err := s.store.Post(ctx, me.ID, p.ParentID)
		if err != nil || parent.Removed || parent.Community.ID != com.ID {
			http.NotFound(w, r)
			return
		}
	}
	action := r.PostFormValue("action")
	if action != "add" && action != "remove" {
		http.Error(w, "invalid action", 400)
		return
	}
	add := action == "add"
	emoji := strings.TrimSpace(r.PostFormValue("emoji"))
	if emoji == "❤️" || emoji == "❤" {
		if p.Yeahed != add {
			_, err = s.store.Yeah(ctx, me.ID, id, add)
		}
	} else {
		err = s.setReaction(ctx, me.Account, p, emoji, add)
	}
	if err == store.ErrRejected {
		http.Error(w, "Choose one supported emoji. Each post accepts up to 20 different emoji.", 400)
		return
	}
	if err != nil {
		s.fail(w, r, err)
		return
	}
	http.Redirect(w, r, backTo(r, "/posts/"+url.PathEscape(id)), http.StatusSeeOther)
}

// Account erasure must still work after an invitation has been revoked.
func (s *Site) eraseReactions(w http.ResponseWriter, r *http.Request) {
	noStore(w)
	key := os.Getenv("COMMUNITY_VERSE_KEY")
	if key == "" || subtle.ConstantTimeCompare([]byte("Bearer "+key), []byte(r.Header.Get("Authorization"))) != 1 {
		http.NotFound(w, r)
		return
	}
	if s.reactions == nil || s.reactions.EraseReactions(r.Context(), r.PathValue("id")) != nil {
		w.WriteHeader(503)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
