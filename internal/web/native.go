package web

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"github.com/openpak/openverse/internal/store"
	"net/http"
	"os"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

var nativeCommunityID = regexp.MustCompile("^[0-9]{1,24}$")
var nativePostID = regexp.MustCompile("^[a-zA-Z0-9_-]{1,128}$")

func communityAccountAllowed(account string, openHeader bool) bool {
	if strings.TrimSpace(account) == "" {
		return false
	}
	if openHeader || os.Getenv("COMMUNITY_OPEN_ENROLLMENT") == "1" {
		return true
	}
	for _, a := range strings.Split(os.Getenv("COMMUNITY_ACCOUNT_IDS"), ",") {
		if strings.TrimSpace(a) == account {
			return true
		}
	}
	return false
}

// The authenticated account service supplies the same identity as the SSO
// exchange. No website session cookie or guest fallback is used here.
func (s *Site) nativeCommunity(w http.ResponseWriter, r *http.Request) {
	noStore(w)
	key := os.Getenv("COMMUNITY_VERSE_KEY")
	if key == "" || subtle.ConstantTimeCompare([]byte(key), []byte(r.Header.Get("X-Community-Key"))) != 1 {
		http.NotFound(w, r)
		return
	}
	var in struct {
		Account, Name, Community, Action, Post, Body, Emoji string
		PID                                                 *int64
		Spoiler                                             bool
		Page, Reason                                        int
	}
	metadata, video := nativeInput(w, r)
	dec := json.NewDecoder(metadata)
	dec.DisallowUnknownFields()
	if dec.Decode(&in) != nil || (video != nil && in.Action != "post" && in.Action != "reply") || !nativeCommunityID.MatchString(in.Community) || in.Page < 0 || in.Page > 10000 {
		w.WriteHeader(400)
		return
	}
	if !communityAccountAllowed(in.Account, r.Header.Get("X-Community-Enroll") == "member") {
		w.WriteHeader(403)
		return
	}
	ctx := r.Context()
	id, err := s.store.Resolve(ctx, in.Account, in.Name, in.PID)
	if err != nil || id.ID == "" {
		w.WriteHeader(503)
		return
	}
	v, err := s.store.Viewer(ctx, id.ID)
	if err != nil || v.Off {
		w.WriteHeader(403)
		return
	}
	com, err := s.store.Community(ctx, id.ID, in.Community)
	if err != nil || com.ID != in.Community {
		w.WriteHeader(404)
		return
	}
	canReact := id.RulesAccepted && !v.ReadOnly && !com.Family
	canWrite := canReact && com.Open
	fail := func(err error) {
		switch {
		case errors.Is(err, store.ErrForbidden):
			w.WriteHeader(403)
		case errors.Is(err, store.ErrNotFound):
			w.WriteHeader(404)
		case errors.Is(err, store.ErrRateLimit):
			w.WriteHeader(429)
		case errors.Is(err, store.ErrRejected):
			w.WriteHeader(400)
		default:
			w.WriteHeader(503)
		}
	}
	page := pageFor(max(1, in.Page))
	var posts []store.Post
	if in.Action == "reply" || in.Action == "thread" {
		if !nativePostID.MatchString(in.Post) {
			w.WriteHeader(400)
			return
		}
		parent, e := s.store.Post(ctx, id.ID, in.Post)
		if e != nil || parent.Removed || parent.ParentID != "" || parent.Community.ID != com.ID {
			w.WriteHeader(404)
			return
		}
		if in.Action == "thread" {
			posts, err = s.store.Replies(ctx, id.ID, in.Post, false)
			posts = append([]store.Post{parent}, posts...)
		}
	}
	cards := r.Header.Get("X-Community-Projection") == "cards-v2"
	switch in.Action {
	case "delete":
		if !cards || !canWrite {
			w.WriteHeader(403)
			return
		}
		if !nativePostID.MatchString(in.Post) {
			w.WriteHeader(400)
			return
		}
		post, e := s.store.Post(ctx, id.ID, in.Post)
		if e != nil {
			fail(e)
			return
		}
		if post.ID != in.Post || post.Removed || post.Community.ID != com.ID || post.Official || post.Author.ID != id.ID {
			w.WriteHeader(404)
			return
		}
		// The store also supports moderator removals. Community exposes only
		// the authenticated author's action, regardless of elevated access.
		if e = s.store.DeletePost(ctx, id.ID, in.Post); e != nil {
			fail(e)
			return
		}
		removeClip(in.Post)
		if s.reactions != nil {
			if e = s.reactions.DeletePostReactions(ctx, in.Post); e != nil {
				fail(e)
				return
			}
		}
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]string{"deleted": in.Post})
		return
	case "yeah", "unyeah", "react", "unreact", "report":
		if !canReact {
			w.WriteHeader(403)
			return
		}
		if !nativePostID.MatchString(in.Post) {
			w.WriteHeader(400)
			return
		}
		p, e := s.store.Post(ctx, id.ID, in.Post)
		if e != nil || p.Removed || p.Community.ID != com.ID {
			w.WriteHeader(404)
			return
		}
		if p.ParentID != "" {
			parent, e := s.store.Post(ctx, id.ID, p.ParentID)
			if e != nil || parent.Removed || parent.Community.ID != com.ID {
				w.WriteHeader(404)
				return
			}
		}
		if in.Action == "report" {
			if !cards || p.ID != in.Post || p.Author.ID == id.ID || p.Author.ID == "" {
				w.WriteHeader(404)
				return
			}
			switch in.Reason {
			case 9, 11, 12, 13, 15, 20, 23: // OpenVerse post form reasons
			default:
				w.WriteHeader(400)
				return
			}
			note := strings.TrimSpace(in.Body)
			if utf8.RuneCountInString(note) > 280 || strings.ContainsRune(note, 0) {
				w.WriteHeader(400)
				return
			}
			if err = s.store.ReportPost(ctx, id.ID, p.ID, in.Reason, note); err != nil {
				fail(err)
				return
			}
			w.Header().Set("Content-Type", "application/json")
			json.NewEncoder(w).Encode(map[string]string{"reported": p.ID})
			return
		}
		if in.Action == "react" || in.Action == "unreact" {
			err = s.setReaction(ctx, in.Account, p, in.Emoji, in.Action == "react")
			posts = []store.Post{p}
			break
		}
		add := in.Action == "yeah"
		if p.Yeahed != add {
			p.Yeahs, err = s.store.Yeah(ctx, id.ID, p.ID, add)
			p.Yeahed = add
		}
		posts = []store.Post{p}
	case "profile":

		if !cards && r.Header.Get("X-Community-Projection") != "handle" {
			w.WriteHeader(404)
			return
		}
		if !nativePostID.MatchString(in.Post) {
			w.WriteHeader(400)
			return
		}
		p, e := s.store.Post(ctx, id.ID, in.Post)
		if e != nil || p.Removed || p.Community.ID != com.ID {
			w.WriteHeader(404)
			return
		}
		if cards {
			json.NewEncoder(w).Encode(s.nativeBinding(ctx, p, id.ID, in.Account))
			return
		}
		key := avatarKey(p.Author.ID)
		account := s.names.Lookup(ctx, []string{key})[key]
		if account == "" && p.Author.ID == id.ID {
			account = in.Account
		}
		if account == "" {
			w.WriteHeader(404)
			return
		}
		// Only the authenticated website consumes this binding. The feed never contains it.
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]string{"account": account})
		return
	case "fresh", "popular":
		posts, err = s.store.CommunityPosts(ctx, id.ID, com.ID, in.Action == "popular", page)
	case "thread":
	case "post", "reply":
		if !canWrite {
			w.WriteHeader(403)
			return
		}
		n := store.NewPost{Body: strings.TrimSpace(in.Body), Spoiler: in.Spoiler}
		if n.Body == "" || utf8.RuneCountInString(n.Body) > bodyMax {
			w.WriteHeader(400)
			return
		}
		clip, valid := stageClip(w, r, video)
		if !valid {
			return
		}
		defer clip.close()
		s.names.Put(ctx, id.ID, in.Name)
		s.names.Put(ctx, avatarKey(id.ID), in.Account)
		var p store.Post
		if in.Action == "reply" {
			p, err = s.store.Reply(ctx, id.ID, in.Post, n)
		} else {
			p, err = s.store.CreatePost(ctx, id.ID, com.ID, n)
		}
		if err == nil {
			err = clip.attach(p.ID)
		}
		posts = []store.Post{p}
	default:
		w.WriteHeader(400)
		return
	}
	if err != nil {
		fail(err)
		return
	}
	summaries, reactionErr := s.reactionSummary(ctx, in.Account, posts)
	if reactionErr != nil && (in.Action == "react" || in.Action == "unreact") {
		fail(reactionErr)
		return
	}
	bindings := map[string]map[string]string{}
	items := make([]map[string]any, 0, len(posts))
	for _, p := range posts {
		if p.Removed {
			continue
		}
		if cards {
			bindings[p.ID] = s.nativeBinding(ctx, p, id.ID, in.Account)
		}
		items = append(items, map[string]any{"id": p.ID, "canReport": cards && canReact && p.Author.ID != "" && p.Author.ID != id.ID, "canDelete": cards && canWrite && !p.Official && p.Author.ID == id.ID, "reactions": summaries[p.ID].Counts, "myReactions": summaries[p.ID].Mine, "author": p.Author.Name, "avatar": p.Author.Avatar, "official": p.Official, "body": p.Body, "spoiler": p.Spoiler, "attachment": hasImage(p.ID), "video": hasVideo(p.ID), "image": p.Image, "drawing": p.Painting, "replies": p.Replies, "yeahed": p.Yeahed, "yeahs": p.Yeahs, "created": p.Created})
	}
	w.Header().Set("Content-Type", "application/json")
	result := map[string]any{"community": com.ID, "name": com.Name, "icon": com.Icon, "description": com.Description, "followers": com.Followers, "canReact": canReact, "canReactEmoji": canReact && s.reactions != nil && reactionErr == nil, "writable": canWrite, "rules": id.RulesAccepted, "posts": items, "more": in.Action != "thread" && len(posts) >= pageSize}
	if cards {
		result["bindings"] = bindings
	}
	json.NewEncoder(w).Encode(result)
}

// nativeRecentPosts returns recent non-removed posts and replies across all
// communities so the website API can sync unread counters for web, console,
// and Pakka posts alike.
func (s *Site) nativeRecentPosts(w http.ResponseWriter, r *http.Request) {
	noStore(w)
	key := os.Getenv("COMMUNITY_VERSE_KEY")
	if key == "" || subtle.ConstantTimeCompare([]byte(key), []byte(r.Header.Get("X-Community-Key"))) != 1 {
		http.NotFound(w, r)
		return
	}
	limit := 200
	if raw := strings.TrimSpace(r.URL.Query().Get("limit")); raw != "" {
		if n, err := strconv.Atoi(raw); err == nil {
			limit = n
		}
	}
	if limit <= 0 {
		limit = 200
	}
	if limit > 500 {
		limit = 500
	}
	viewerAccount := strings.TrimSpace(r.URL.Query().Get("viewer"))
	if viewerAccount == "" {
		for _, a := range strings.Split(os.Getenv("COMMUNITY_ACCOUNT_IDS"), ",") {
			if trimmed := strings.TrimSpace(a); trimmed != "" {
				viewerAccount = trimmed
				break
			}
		}
	}
	if viewerAccount == "" {
		w.WriteHeader(http.StatusForbidden)
		return
	}
	ctx := r.Context()
	s.viewerPIDMu.Lock()
	viewerPID := s.viewerPIDs[viewerAccount]
	s.viewerPIDMu.Unlock()
	if viewerPID == "" {
		id, err := s.store.Resolve(ctx, viewerAccount, "OpenPak", nil)
		if err != nil || id.ID == "" {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		viewerPID = id.ID
		s.viewerPIDMu.Lock()
		if s.viewerPIDs == nil {
			s.viewerPIDs = map[string]string{}
		}
		s.viewerPIDs[viewerAccount] = viewerPID
		s.viewerPIDMu.Unlock()
	}
	lister, ok := s.store.(recentPostLister)
	if !ok {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"items": []any{}})
		return
	}
	posts, err := lister.RecentPosts(ctx, viewerPID, limit)
	if err != nil {
		w.WriteHeader(http.StatusServiceUnavailable)
		return
	}
	sort.Slice(posts, func(i, j int) bool {
		if !posts[i].Created.Equal(posts[j].Created) {
			return posts[i].Created.Before(posts[j].Created)
		}
		return posts[i].ID < posts[j].ID
	})
	var keys []string
	seenKeys := map[string]bool{}
	for _, p := range posts {
		if p.Official {
			continue
		}
		if pid, err := strconv.ParseInt(p.AuthorID, 10, 64); err == nil && pid >= 1800000000 {
			k := avatarKey(p.AuthorID)
			if !seenKeys[k] {
				seenKeys[k] = true
				keys = append(keys, k)
			}
		}
	}
	resolved := map[string]string{}
	if len(keys) > 0 && s.names != nil {
		resolved = s.names.Lookup(ctx, keys)
	}
	items := make([]map[string]any, 0, len(posts))
	for _, p := range posts {
		if p.ID == "" || p.CommunityID == "" {
			continue
		}
		binding := map[string]string{}
		if p.Official {
			binding["service"] = "pakka"
		} else if pid, err := strconv.ParseInt(p.AuthorID, 10, 64); err == nil && pid > 0 && pid < 1800000000 {
			binding["console"] = p.AuthorID
		} else if acct := resolved[avatarKey(p.AuthorID)]; acct != "" {
			binding["account"] = acct
		}
		items = append(items, map[string]any{
			"id":        p.ID,
			"community": p.CommunityID,
			"parent":    p.ParentID,
			"created":   p.Created.UTC().Format(time.RFC3339Nano),
			"binding":   binding,
		})
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{"items": items})
}

// Only the account service can request this projection. For console authors
// resolve the active console link on each read, even if an old avatar exists.
func (s *Site) nativeBinding(ctx context.Context, p store.Post, viewer, account string) map[string]string {
	if p.Official {
		return map[string]string{"service": "pakka"}
	}
	if pid, err := strconv.ParseInt(p.Author.ID, 10, 64); err == nil && pid > 0 && pid < 1800000000 {
		return map[string]string{"console": p.Author.ID}
	}
	if p.Author.ID != viewer {
		key := avatarKey(p.Author.ID)
		account = s.names.Lookup(ctx, []string{key})[key]
	}
	return map[string]string{"account": account}
}
