package web

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/openpak/openverse/internal/pgkv"
	"github.com/openpak/openverse/internal/store"
)

const (
	apiDefaultCommunitiesLimit = 30
	apiMaxCommunitiesLimit     = 100
	apiDefaultPostsLimit       = 20
	apiMaxPostsLimit           = 50
)

type apiPerson struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Handle    string `json:"handle,omitempty"`
	AvatarURL string `json:"avatar_url,omitempty"`
	Verified  bool   `json:"verified,omitempty"`
	WebURL    string `json:"web_url"`
}

type apiCommunityRef struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	IconURL string `json:"icon_url,omitempty"`
	WebURL  string `json:"web_url"`
}

type apiCommunity struct {
	ID             string         `json:"id"`
	Name           string         `json:"name"`
	Description    string         `json:"description,omitempty"`
	IconURL        string         `json:"icon_url,omitempty"`
	BannerURL      string         `json:"banner_url,omitempty"`
	Followers      int            `json:"followers"`
	Posts          int            `json:"posts"`
	Open           bool           `json:"open"`
	General        bool           `json:"general"`
	Family         bool           `json:"family"`
	Consoles       []string       `json:"consoles"`
	ParentID       string         `json:"parent_id,omitempty"`
	ParentName     string         `json:"parent_name,omitempty"`
	Members        []apiCommunity `json:"members,omitempty"`
	SubCommunities []apiCommunity `json:"sub_communities,omitempty"`
	WebURL         string         `json:"web_url"`
}

type apiPost struct {
	ID          string          `json:"id"`
	ParentID    string          `json:"parent_id,omitempty"`
	Created     time.Time       `json:"created"`
	Author      apiPerson       `json:"author"`
	Community   apiCommunityRef `json:"community"`
	Body        string          `json:"body"`
	Topic       string          `json:"topic,omitempty"`
	Spoiler     bool            `json:"spoiler"`
	Official    bool            `json:"official"`
	Yeahs       int             `json:"yeahs"`
	Replies     int             `json:"replies"`
	Reactions   map[string]int  `json:"reactions,omitempty"`
	PaintingURL string          `json:"painting_url,omitempty"`
	ImageURL    string          `json:"image_url,omitempty"`
	MediaURL    string          `json:"media_url,omitempty"`
	VideoURL    string          `json:"video_url,omitempty"`
	WebURL      string          `json:"web_url"`
}

type apiProfile struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Handle    string `json:"handle,omitempty"`
	AvatarURL string `json:"avatar_url,omitempty"`
	Verified  bool   `json:"verified,omitempty"`
	Bio       string `json:"bio,omitempty"`
	Country   string `json:"country,omitempty"`
	Followers int    `json:"followers"`
	Posts     int    `json:"posts"`
	Private   bool   `json:"private"`
	WebURL    string `json:"web_url"`
}

func setAPICORS(w http.ResponseWriter) {
	w.Header().Set("Access-Control-Allow-Origin", "*")
	w.Header().Set("Access-Control-Allow-Methods", "GET, OPTIONS")
	w.Header().Set("Access-Control-Allow-Headers", "Content-Type")
}

func (s *Site) apiPreflight(w http.ResponseWriter, _ *http.Request) {
	setAPICORS(w)
	w.WriteHeader(http.StatusNoContent)
}

func (s *Site) absURL(path string) string {
	if path == "" {
		return ""
	}
	if strings.HasPrefix(path, "http://") || strings.HasPrefix(path, "https://") {
		return path
	}
	pub := strings.TrimRight(s.cfg.PublicURL, "/")
	if pub == "" {
		return path
	}
	if !strings.HasPrefix(path, "/") {
		return pub + "/" + path
	}
	return pub + path
}

func writeAPIJSON(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(body)
}

func writeAPIError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, store.ErrNotFound):
		writeAPIJSON(w, http.StatusNotFound, map[string]string{"error": "not found"})
	case errors.Is(err, store.ErrForbidden):
		writeAPIJSON(w, http.StatusForbidden, map[string]string{"error": "forbidden"})
	case errors.Is(err, store.ErrRateLimit):
		writeAPIJSON(w, http.StatusTooManyRequests, map[string]string{"error": "rate limited"})
	default:
		writeAPIJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "service unavailable"})
	}
}

func parseLimitOffset(r *http.Request, defLimit, maxLimit int) (int, int) {
	limit := defLimit
	if raw := strings.TrimSpace(r.URL.Query().Get("limit")); raw != "" {
		if n, err := strconv.Atoi(raw); err == nil && n > 0 {
			limit = min(n, maxLimit)
		}
	}
	offset := 0
	if raw := strings.TrimSpace(r.URL.Query().Get("offset")); raw != "" {
		if n, err := strconv.Atoi(raw); err == nil && n > 0 {
			offset = n
		}
	}
	return limit, offset
}

func (s *Site) toAPIPerson(p store.Person) apiPerson {
	return apiPerson{
		ID:        p.ID,
		Name:      p.Name,
		Handle:    p.Handle,
		AvatarURL: s.absURL(p.Avatar),
		Verified:  p.Verified,
		WebURL:    s.absURL("/users/" + url.PathEscape(p.ID)),
	}
}

func (s *Site) toAPICommunity(c store.Community) apiCommunity {
	consoles := c.Consoles
	if consoles == nil {
		consoles = []string{}
	}
	out := apiCommunity{
		ID:          c.ID,
		Name:        c.Name,
		Description: c.Description,
		IconURL:     s.absURL(c.Icon),
		BannerURL:   s.absURL(c.Banner),
		Followers:   c.Followers,
		Posts:       c.Posts,
		Open:        c.Open,
		General:     c.General,
		Family:      c.Family,
		Consoles:    consoles,
		ParentID:    c.Parent,
		ParentName:  c.ParentName,
		WebURL:      s.absURL("/communities/" + url.PathEscape(c.ID)),
	}
	if len(c.Members) > 0 {
		out.Members = make([]apiCommunity, 0, len(c.Members))
		for _, m := range c.Members {
			out.Members = append(out.Members, s.toAPICommunity(m))
		}
	}
	return out
}

func (s *Site) toAPIPosts(r *http.Request, posts []store.Post) []apiPost {
	summaries, _ := s.reactionSummary(r.Context(), "", posts)
	out := make([]apiPost, 0, len(posts))
	for _, p := range posts {
		if p.Removed {
			continue
		}
		out = append(out, s.toAPIPost(p, summaries[p.ID]))
	}
	return out
}

func (s *Site) toAPIPost(p store.Post, summary pgkv.Summary) apiPost {
	item := apiPost{
		ID:       p.ID,
		ParentID: p.ParentID,
		Created:  p.Created.UTC(),
		Author:   s.toAPIPerson(p.Author),
		Community: apiCommunityRef{
			ID:      p.Community.ID,
			Name:    p.Community.Name,
			IconURL: s.absURL(p.Community.Icon),
			WebURL:  s.absURL("/communities/" + url.PathEscape(p.Community.ID)),
		},
		Body:        p.Body,
		Topic:       p.Topic,
		Spoiler:     p.Spoiler,
		Official:    p.Official,
		Yeahs:       p.Yeahs,
		Replies:     p.Replies,
		PaintingURL: s.absURL(p.Painting),
		ImageURL:    s.absURL(p.Image),
		WebURL:      s.absURL("/posts/" + url.PathEscape(p.ID)),
	}
	if len(summary.Counts) > 0 {
		item.Reactions = summary.Counts
	}
	if hasImage(p.ID) {
		item.MediaURL = s.absURL("/posts/" + url.PathEscape(p.ID) + "/media")
	}
	if hasVideo(p.ID) {
		item.VideoURL = s.absURL("/posts/" + url.PathEscape(p.ID) + "/video")
	}
	return item
}

func (s *Site) apiCommunities(w http.ResponseWriter, r *http.Request) {
	setAPICORS(w)
	w.Header().Set("Cache-Control", "public, max-age=30")
	list, _, err := s.store.Communities(r.Context(), store.Page{Limit: 600})
	if err != nil {
		writeAPIError(w, err)
		return
	}
	q := strings.TrimSpace(r.URL.Query().Get("q"))
	if utf8.RuneCountInString(q) > 60 {
		q = string([]rune(q)[:60])
	}
	qLower := strings.ToLower(q)
	consoleFilter := strings.TrimSpace(r.URL.Query().Get("console"))
	kind := strings.TrimSpace(r.URL.Query().Get("kind"))
	includeMembers := r.URL.Query().Get("include_members") == "1" || r.URL.Query().Get("include_members") == "true"

	have := map[string]bool{}
	fams := map[string]store.Community{}
	for _, c := range list {
		for _, k := range c.Consoles {
			have[k] = true
		}
		if c.Family {
			fams[c.ID] = c
		}
	}
	var consoles []string
	for _, k := range consoleOrder {
		if have[k] {
			consoles = append(consoles, k)
			delete(have, k)
		}
	}
	var rest []string
	for k := range have {
		rest = append(rest, k)
	}
	sort.Strings(rest)
	consoles = append(consoles, rest...)
	if consoles == nil {
		consoles = []string{}
	}

	matchName := func(c store.Community) bool {
		return qLower == "" || strings.Contains(strings.ToLower(c.Name), qLower)
	}

	var filtered []apiCommunity
	for _, c := range list {
		switch kind {
		case "rooms":
			if !c.General {
				continue
			}
		case "games":
			if c.General {
				continue
			}
		}
		if c.Parent != "" && !includeMembers {
			if qLower == "" || !matchName(c) || matchName(fams[c.Parent]) {
				continue
			}
		}
		if consoleFilter != "" {
			if c.General || !hasConsole(c, consoleFilter) {
				continue
			}
		}
		if !matchName(c) {
			continue
		}
		filtered = append(filtered, s.toAPICommunity(c))
	}

	total := len(filtered)
	limit, offset := parseLimitOffset(r, apiDefaultCommunitiesLimit, apiMaxCommunitiesLimit)
	if offset > total {
		offset = total
	}
	end := min(offset+limit, total)
	items := filtered[offset:end]
	if items == nil {
		items = []apiCommunity{}
	}
	writeAPIJSON(w, http.StatusOK, map[string]any{
		"total":    total,
		"offset":   offset,
		"limit":    limit,
		"consoles": consoles,
		"items":    items,
	})
}

func (s *Site) apiCommunity(w http.ResponseWriter, r *http.Request) {
	setAPICORS(w)
	w.Header().Set("Cache-Control", "public, max-age=30")
	id := r.PathValue("id")
	com, err := s.store.Community(r.Context(), "", id)
	if err != nil {
		writeAPIError(w, err)
		return
	}
	dto := s.toAPICommunity(com)
	if !com.Family {
		if subs, err := s.store.SubCommunities(r.Context(), "", id); err == nil && len(subs) > 0 {
			dto.SubCommunities = make([]apiCommunity, 0, len(subs))
			for _, sub := range subs {
				dto.SubCommunities = append(dto.SubCommunities, s.toAPICommunity(sub))
			}
		}
	}
	writeAPIJSON(w, http.StatusOK, dto)
}

func (s *Site) apiCommunityPosts(w http.ResponseWriter, r *http.Request) {
	setAPICORS(w)
	w.Header().Set("Cache-Control", "public, max-age=15")
	id := r.PathValue("id")
	com, err := s.store.Community(r.Context(), "", id)
	if err != nil {
		writeAPIError(w, err)
		return
	}
	sortBy := "fresh"
	popular := false
	if r.URL.Query().Get("sort") == "popular" {
		sortBy = "popular"
		popular = true
	}
	feedID := id
	if com.Family {
		if g := strings.TrimSpace(r.URL.Query().Get("game")); g != "" {
			matched := false
			for _, m := range com.Members {
				if m.ID == g {
					feedID = g
					matched = true
					break
				}
			}
			if !matched {
				writeAPIJSON(w, http.StatusBadRequest, map[string]string{"error": "unknown game for family community"})
				return
			}
		}
	}
	limit, offset := parseLimitOffset(r, apiDefaultPostsLimit, apiMaxPostsLimit)
	posts, err := s.store.CommunityPosts(r.Context(), "", feedID, popular, store.Page{Limit: limit, Offset: offset})
	if err != nil {
		writeAPIError(w, err)
		return
	}
	writeAPIJSON(w, http.StatusOK, map[string]any{
		"community": s.toAPICommunity(com),
		"sort":      sortBy,
		"offset":    offset,
		"limit":     limit,
		"has_more":  len(posts) == limit,
		"items":     s.toAPIPosts(r, posts),
	})
}

func (s *Site) apiFeed(w http.ResponseWriter, r *http.Request) {
	noStore(w)
	me, ok := s.me(r)
	if !ok {
		writeAPIJSON(w, http.StatusUnauthorized, map[string]string{"error": "sign in required"})
		return
	}
	if s.access(r.Context(), me).Off {
		writeAPIJSON(w, http.StatusForbidden, map[string]string{"error": "openverse disabled"})
		return
	}
	scope := "following"
	if r.URL.Query().Get("scope") == "everyone" {
		scope = "everyone"
	}
	limit, offset := parseLimitOffset(r, apiDefaultPostsLimit, apiMaxPostsLimit)
	posts, err := s.store.Feed(r.Context(), me.ID, scope, store.Page{Limit: limit, Offset: offset})
	if err != nil {
		writeAPIError(w, err)
		return
	}
	writeAPIJSON(w, http.StatusOK, map[string]any{
		"scope":    scope,
		"offset":   offset,
		"limit":    limit,
		"has_more": len(posts) == limit,
		"items":    s.toAPIPosts(r, posts),
	})
}

func (s *Site) apiPost(w http.ResponseWriter, r *http.Request) {
	setAPICORS(w)
	w.Header().Set("Cache-Control", "public, max-age=15")
	id := r.PathValue("id")
	p, err := s.store.Post(r.Context(), "", id)
	if err != nil {
		writeAPIError(w, err)
		return
	}
	if p.Removed {
		writeAPIJSON(w, http.StatusNotFound, map[string]string{"error": "not found"})
		return
	}
	summaries, _ := s.reactionSummary(r.Context(), "", []store.Post{p})
	writeAPIJSON(w, http.StatusOK, s.toAPIPost(p, summaries[p.ID]))
}

func (s *Site) apiPostReplies(w http.ResponseWriter, r *http.Request) {
	setAPICORS(w)
	w.Header().Set("Cache-Control", "public, max-age=15")
	id := r.PathValue("id")
	parent, err := s.store.Post(r.Context(), "", id)
	if err != nil {
		writeAPIError(w, err)
		return
	}
	if parent.Removed {
		writeAPIJSON(w, http.StatusNotFound, map[string]string{"error": "not found"})
		return
	}
	sortBy := "oldest"
	newest := false
	if r.URL.Query().Get("sort") == "newest" {
		sortBy = "newest"
		newest = true
	}
	replies, err := s.store.Replies(r.Context(), "", id, newest)
	if err != nil {
		writeAPIError(w, err)
		return
	}
	writeAPIJSON(w, http.StatusOK, map[string]any{
		"post_id": id,
		"sort":    sortBy,
		"items":   s.toAPIPosts(r, replies),
	})
}

func (s *Site) apiUser(w http.ResponseWriter, r *http.Request) {
	setAPICORS(w)
	w.Header().Set("Cache-Control", "public, max-age=30")
	id := r.PathValue("id")
	pr, err := s.store.Profile(r.Context(), "", id)
	if err != nil {
		writeAPIError(w, err)
		return
	}
	out := apiProfile{
		ID:        pr.ID,
		Name:      pr.Name,
		Handle:    pr.Handle,
		AvatarURL: s.absURL(pr.Avatar),
		Verified:  pr.Verified,
		Followers: pr.Followers,
		Posts:     pr.Posts,
		Private:   pr.Private,
		WebURL:    s.absURL("/users/" + url.PathEscape(pr.ID)),
	}
	if !pr.Private {
		out.Bio = pr.Bio
		out.Country = pr.Country
	}
	writeAPIJSON(w, http.StatusOK, out)
}

func (s *Site) apiUserPosts(w http.ResponseWriter, r *http.Request) {
	setAPICORS(w)
	w.Header().Set("Cache-Control", "public, max-age=15")
	id := r.PathValue("id")
	pr, err := s.store.Profile(r.Context(), "", id)
	if err != nil {
		writeAPIError(w, err)
		return
	}
	limit, offset := parseLimitOffset(r, apiDefaultPostsLimit, apiMaxPostsLimit)
	if pr.Private {
		writeAPIJSON(w, http.StatusOK, map[string]any{
			"user_id":  pr.ID,
			"offset":   offset,
			"limit":    limit,
			"has_more": false,
			"items":    []apiPost{},
		})
		return
	}
	posts, err := s.store.UserPosts(r.Context(), "", id, store.Page{Limit: limit, Offset: offset})
	if err != nil {
		writeAPIError(w, err)
		return
	}
	writeAPIJSON(w, http.StatusOK, map[string]any{
		"user_id":  pr.ID,
		"offset":   offset,
		"limit":    limit,
		"has_more": len(posts) == limit,
		"items":    s.toAPIPosts(r, posts),
	})
}
