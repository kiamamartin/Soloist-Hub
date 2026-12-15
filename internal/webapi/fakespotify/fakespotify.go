// Package fakespotify is a stand-in for Spotify's accounts service and search,
// for tests. It checks PKCE and replaces the refresh token on every use, as
// Spotify does.
package fakespotify

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"sync"
	"testing"
)

// Server is a fake Spotify. Its fields may be changed between requests.
type Server struct {
	URL string

	mu        sync.Mutex
	challenge string
	code      string
	redirect  string
	refresh   string // the one valid refresh token
	access    string // the one valid access token
	issued    int
	searches  []url.Values
	refreshes int

	// Override answers a search instead of the default result, if set.
	Override func(w http.ResponseWriter, r *http.Request) bool
	// Token does the same for the token endpoint.
	Token func(w http.ResponseWriter, r *http.Request) bool
}

// New starts a Server for the duration of a test.
func New(t *testing.T) *Server {
	t.Helper()
	s := &Server{}
	mux := http.NewServeMux()
	mux.HandleFunc("POST /api/token", s.token)
	mux.HandleFunc("GET /v1/search", s.search)
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	s.URL = srv.URL
	return s
}

// Approve plays the person who accepts at authURL, and returns the query
// Spotify would send the browser back with.
func (s *Server) Approve(authURL string) url.Values {
	u, err := url.Parse(authURL)
	if err != nil {
		panic(err)
	}
	q := u.Query()
	s.mu.Lock()
	defer s.mu.Unlock()
	s.issued++
	s.code = fmt.Sprintf("code-%d", s.issued)
	s.challenge, s.redirect = q.Get("code_challenge"), q.Get("redirect_uri")
	return url.Values{"code": {s.code}, "state": {q.Get("state")}}
}

// Revoke ends the login, as when the person removes the app's access.
func (s *Server) Revoke() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.refresh, s.access = "", ""
}

// ExpireAccess makes the current access token invalid.
func (s *Server) ExpireAccess() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.access = ""
}

// Searches returns the query parameters of every search that was let in.
func (s *Server) Searches() []url.Values {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]url.Values(nil), s.searches...)
}

// Refreshes returns how often the login was refreshed.
func (s *Server) Refreshes() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.refreshes
}

func (s *Server) token(w http.ResponseWriter, r *http.Request) {
	if s.Token != nil && s.Token(w, r) {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	_ = r.ParseForm()
	f := r.PostForm
	ok := f.Get("client_id") != ""
	switch f.Get("grant_type") {
	case "authorization_code":
		sum := sha256.Sum256([]byte(f.Get("code_verifier")))
		ok = ok && s.code != "" && f.Get("code") == s.code && f.Get("redirect_uri") == s.redirect &&
			base64.RawURLEncoding.EncodeToString(sum[:]) == s.challenge
		s.code = ""
	case "refresh_token":
		ok = ok && s.refresh != "" && f.Get("refresh_token") == s.refresh
		s.refreshes++
	default:
		ok = false
	}
	if !ok {
		write(w, http.StatusBadRequest, map[string]any{"error": "invalid_grant"})
		return
	}
	s.issued++
	s.refresh, s.access = fmt.Sprintf("refresh-%d", s.issued), fmt.Sprintf("access-%d", s.issued)
	write(w, http.StatusOK, map[string]any{
		"access_token": s.access, "refresh_token": s.refresh, "token_type": "Bearer", "expires_in": 3600,
	})
}

func (s *Server) search(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	ok := s.access != "" && r.Header.Get("Authorization") == "Bearer "+s.access
	if ok {
		s.searches = append(s.searches, r.URL.Query())
	}
	s.mu.Unlock()
	if !ok {
		write(w, http.StatusUnauthorized, map[string]any{"error": map[string]any{"status": 401}})
		return
	}
	if s.Override != nil && s.Override(w, r) {
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_, _ = w.Write([]byte(Results))
}

func write(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

// Results is the default search response, in the shape the Web API documents.
const Results = `{
  "best_match": {"items": [{"type": "album", "uri": "spotify:album:best", "name": "Best Album",
    "artists": [{"uri": "spotify:artist:a", "name": "Ansel Roe"}],
    "images": [{"url": "https://i.scdn.co/image/a", "width": 640}, {"url": "https://i.scdn.co/image/b", "width": 64}]}]},
  "tracks": {"items": [{"type": "track", "uri": "spotify:track:one", "name": "First Track", "duration_ms": 1000, "explicit": true,
    "artists": [{"uri": "spotify:artist:a", "name": "Ansel Roe"}],
    "album": {"uri": "spotify:album:x", "name": "X", "images": [{"url": "https://i.scdn.co/image/x", "width": 300}]}}]},
  "albums": {"items": []},
  "playlists": {"items": [null, {"type": "playlist", "uri": "spotify:playlist:p", "name": "Mix",
    "owner": {"display_name": "Juno"}, "images": null}]}
}`
