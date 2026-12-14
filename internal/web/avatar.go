package web

import (
	"io"
	"net/http"
	"net/url"
	"strconv"
)

// Keep account IDs server-side. The names book uses numeric fields for display names.
func avatarKey(id string) string  { return "avatar:" + id }
func avatarPath(id string) string { return "/avatars/" + id }

func (s *Site) accountAvatar(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if _, err := strconv.ParseUint(id, 10, 64); err != nil || s.cfg.CoreURL == "" {
		http.NotFound(w, r)
		return
	}
	key := avatarKey(id)
	account := s.names.Lookup(r.Context(), []string{key})[key]
	if account == "" {
		http.NotFound(w, r)
		return
	}
	req, err := http.NewRequestWithContext(r.Context(), http.MethodGet, s.cfg.CoreURL+"/media/avatars/"+url.PathEscape(account)+"/256", nil)
	if err != nil {
		http.Error(w, "avatar unavailable", http.StatusBadGateway)
		return
	}
	resp, err := s.cdn.Do(req)
	if err != nil {
		http.Error(w, "avatar unavailable", http.StatusBadGateway)
		return
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK || resp.Header.Get("Content-Type") != "image/png" {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "image/png")
	w.Header().Set("Cache-Control", "public, max-age=300")
	io.Copy(w, resp.Body)
}
