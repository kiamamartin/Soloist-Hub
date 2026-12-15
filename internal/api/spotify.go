package api

import (
	"errors"
	"net/http"
	"slices"
	"strings"

	"soloist-hub/internal/auth"
	"soloist-hub/internal/logx"
	"soloist-hub/internal/webapi"
)

// spotifyLogin remembers who started connecting Spotify, and from which page.
type spotifyLogin struct {
	id   auth.Identity
	host string // checked against the allowlist
}

// spotifyError turns a webapi error into one the client may see.
func (s *Server) spotifyError(err error) error {
	var busy *webapi.BusyError
	switch {
	case err == nil:
		return nil
	case errors.As(err, &busy):
		return tooMany(busy.After)
	case errors.Is(err, webapi.ErrNotConfigured):
		return fail(http.StatusServiceUnavailable, "search_not_configured", "Search isn't set up: the hub has no Spotify client ID.")
	case errors.Is(err, webapi.ErrNotConnected):
		return fail(http.StatusServiceUnavailable, "search_not_connected", "Search isn't connected to Spotify. Connect it in Settings.")
	case errors.Is(err, webapi.ErrBadState):
		return fail(http.StatusBadRequest, "bad_state", "This login has expired. Start again from the dashboard's Settings.")
	case errors.Is(err, webapi.ErrDenied):
		return fail(http.StatusForbidden, "spotify_denied", "Spotify didn't grant access.")
	case errors.Is(err, webapi.ErrUnavailable):
		s.cfg.Logger.Warn("api: Spotify request failed", "err", logx.RedactValue(err))
		return fail(http.StatusBadGateway, "spotify_unavailable", "Spotify didn't answer.")
	}
	return err
}

// postSpotifyLogin starts connecting a Spotify account. The browser goes to
// the returned URL, and comes back to getSpotifyCallback.
func (s *Server) postSpotifyLogin(c *call) (any, error) {
	// Spotify sends the browser to 127.0.0.1, which must be this machine.
	if !c.local {
		return nil, fail(http.StatusConflict, "local_only", "Connect Spotify from a browser on the hub's machine.")
	}
	url, err := s.cfg.Spotify.StartLogin()
	if err != nil {
		return nil, s.spotifyError(err)
	}
	s.mu.Lock()
	s.spotifyLogin = spotifyLogin{id: c.id, host: c.r.Host}
	s.mu.Unlock()
	return map[string]string{"url": url}, nil
}

// getSpotifyCallback is where Spotify sends the browser back to. The session
// cookie is SameSite=Strict, so it isn't there: the single-use state, which
// only an admin's request could have created, takes its place.
func (s *Server) getSpotifyCallback(c *call) (any, error) {
	q := c.r.URL.Query()
	err := s.spotifyError(s.cfg.Spotify.FinishLogin(c.r.Context(), q.Get("state"), q.Get("code")))
	var known *apiError
	if errors.As(err, &known) && known.code == "bad_state" {
		return nil, err
	}
	s.mu.Lock()
	login := s.spotifyLogin
	s.mu.Unlock()
	c.id, c.change, c.written = login.id, true, true
	result := "connected"
	if err != nil {
		result = "failed"
		if known == nil {
			s.cfg.Logger.Error("api: connect Spotify", "err", logx.RedactValue(err))
		}
	}
	// Back to the host name the login started from, where the session is.
	c.w.Header().Set("Location", "https://"+login.host+"/#/settings/"+result)
	c.w.WriteHeader(http.StatusSeeOther)
	return nil, err
}

func (s *Server) deleteSpotify(c *call) (any, error) {
	return nil, s.cfg.Spotify.Disconnect(c.r.Context())
}

const maxQuery = 200 // bytes

// getSearch searches Spotify's catalogue. The query isn't audited.
func (s *Server) getSearch(c *call) (any, error) {
	q := c.r.URL.Query()
	query := strings.Join(strings.Fields(q.Get("q")), " ")
	if query == "" || len(query) > maxQuery {
		return nil, badRequest("q must be 1 to 200 bytes.")
	}
	types := []string{"track", "album", "artist", "playlist"}
	if raw := q.Get("type"); raw != "" {
		types = strings.Split(raw, ",")
		for i, t := range types {
			if !slices.Contains(webapi.Types, t) || slices.Contains(types[:i], t) {
				return nil, badRequest("type must list track, album, artist, playlist, show or episode.")
			}
		}
	}
	limit, err := c.intParam("limit", 5, 1, webapi.MaxLimit)
	if err != nil {
		return nil, err
	}
	return s.search(c, query, types, int(limit))
}

func (s *Server) search(c *call, query string, types []string, limit int) (*searchDTO, error) {
	found, err := s.cfg.Spotify.Search(c.r.Context(), query, types, limit)
	if err != nil {
		return nil, s.spotifyError(err)
	}
	return toSearchDTO(found), nil
}
