package api

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"time"

	"soloist-hub/internal/auth"
	"soloist-hub/internal/bus"
	"soloist-hub/internal/store"
	"soloist-hub/internal/upstream"
)

// routes is every endpoint. Tests walk it to check 401, 403, 429 and audit.
var routes []route

func init() { // init, because the handlers refer to Server methods
	routes = []route{
		{pattern: "GET /api/v1/health", class: classPublic, public: true, action: "health", handle: (*Server).getHealth},
		{pattern: "POST /api/v1/session", class: classLogin, public: true, action: "session.create", handle: (*Server).postSession},
		{pattern: "GET /api/v1/session", class: classRead, action: "session.read", handle: (*Server).getSession},
		{pattern: "DELETE /api/v1/session", class: classRead, action: "session.delete", handle: (*Server).deleteSession},

		{pattern: "GET /api/v1/status", scope: auth.ScopeRead, class: classRead, action: "status", handle: (*Server).getStatus},
		{pattern: "GET /api/v1/state", scope: auth.ScopeRead, class: classRead, action: "state", handle: (*Server).getState},
		{pattern: "GET /api/v1/queue", scope: auth.ScopeRead, class: classRead, action: "queue", handle: (*Server).getQueue},
		{pattern: "GET /api/v1/events", scope: auth.ScopeRead, class: classRead, action: "events", handle: (*Server).getEvents},
		{pattern: "GET /api/v1/history", scope: auth.ScopeRead, class: classRead, action: "history", handle: (*Server).getHistory},
		{pattern: "GET /api/v1/stats/summary", scope: auth.ScopeRead, class: classRead, action: "stats.summary", handle: (*Server).getSummary},
		{pattern: "GET /api/v1/stats/top", scope: auth.ScopeRead, class: classRead, action: "stats.top", handle: (*Server).getTop},
		{pattern: "GET /api/v1/stats/heatmap", scope: auth.ScopeRead, class: classRead, action: "stats.heatmap", handle: (*Server).getHeatmap},
		{pattern: "GET /api/v1/stats/daily", scope: auth.ScopeRead, class: classRead, action: "stats.daily", handle: (*Server).getDaily},

		// Scope and class depend on the command: see the allowlist.
		{pattern: "POST /api/v1/commands", action: "command", handle: (*Server).postCommand},
		{pattern: "POST /api/v1/intent", action: "intent", handle: (*Server).postIntent},
		{pattern: "GET /api/v1/search", scope: auth.ScopeSearch, class: classSearch, action: "search", handle: (*Server).getSearch},

		{pattern: "GET /api/v1/admin/tokens", scope: auth.ScopeAdmin, class: classAdmin, action: "admin.tokens.list", handle: (*Server).getTokens},
		{pattern: "POST /api/v1/admin/tokens", scope: auth.ScopeAdmin, class: classAdmin, action: "admin.tokens.create", handle: (*Server).postToken},
		{pattern: "DELETE /api/v1/admin/tokens/{id}", scope: auth.ScopeAdmin, class: classAdmin, action: "admin.tokens.revoke", handle: (*Server).deleteToken},
		{pattern: "POST /api/v1/admin/pairing-codes", scope: auth.ScopeAdmin, class: classAdmin, action: "admin.pairing.create", handle: (*Server).postPairingCode},
		{pattern: "GET /api/v1/admin/sessions", scope: auth.ScopeAdmin, class: classAdmin, action: "admin.sessions.list", handle: (*Server).getSessions},
		{pattern: "DELETE /api/v1/admin/sessions/{id}", scope: auth.ScopeAdmin, class: classAdmin, action: "admin.sessions.delete", handle: (*Server).deleteAdminSession},
		{pattern: "GET /api/v1/admin/audit", scope: auth.ScopeAdmin, class: classAdmin, action: "admin.audit.read", handle: (*Server).getAudit},

		// Issuing needs the CA key, which only the command line can read.
		{pattern: "GET /api/v1/admin/certs", scope: auth.ScopeAdmin, class: classAdmin, action: "admin.cert.list", handle: (*Server).getCerts},
		{pattern: "DELETE /api/v1/admin/certs/{id}", scope: auth.ScopeAdmin, class: classAdmin, action: "admin.cert.revoke", handle: (*Server).deleteCert},

		{pattern: "POST /api/v1/admin/spotify/login", scope: auth.ScopeAdmin, class: classAdmin, action: "admin.spotify.login", handle: (*Server).postSpotifyLogin},
		{pattern: "DELETE /api/v1/admin/spotify", scope: auth.ScopeAdmin, class: classAdmin, action: "admin.spotify.disconnect", handle: (*Server).deleteSpotify},
		{pattern: "GET /oauth/callback", class: classLogin, public: true, linked: true, action: "spotify.connect", handle: (*Server).getSpotifyCallback},

		// The dashboard's files hold no data, so they need no credentials.
		{pattern: "GET /{$}", class: classStatic, public: true, linked: true, action: "dashboard", handle: (*Server).getIndex},
		{pattern: "GET /assets/{file}", class: classStatic, public: true, linked: true, action: "dashboard", handle: (*Server).getAsset},
	}
}

func (s *Server) getHealth(*call) (any, error) { return map[string]string{"status": "ok"}, nil }

// postSession logs in with an API token or a pairing code.
func (s *Server) postSession(c *call) (any, error) {
	if wait := s.lockout.Blocked(c.ip); wait > 0 {
		return nil, tooMany(wait)
	}
	var req struct {
		Credential string `json:"credential"`
	}
	if err := c.readJSON(&req); err != nil {
		return nil, err
	}
	secret, id, err := s.auth.Login(c.r.Context(), req.Credential, c.r.UserAgent(), c.ip)
	if errors.Is(err, auth.ErrInvalid) {
		s.lockout.Fail(c.ip)
		return nil, errUnauthorized
	}
	if err != nil {
		return nil, err
	}
	c.id = id
	setSessionCookie(c.w, secret, int(auth.SessionMax.Seconds()))
	c.status = http.StatusCreated
	return sessionDTO{Name: id.Name, Scopes: id.Scopes, CSRFToken: auth.CSRFToken(secret)}, nil
}

func setSessionCookie(w http.ResponseWriter, value string, maxAge int) {
	http.SetCookie(w, &http.Cookie{
		Name: sessionCookie, Value: value, Path: "/", MaxAge: maxAge,
		Secure: true, HttpOnly: true, SameSite: http.SameSiteStrictMode,
	})
}

func (s *Server) getSession(c *call) (any, error) {
	dto := sessionDTO{Name: c.id.Name, Scopes: c.id.Scopes}
	if c.session != "" {
		dto.CSRFToken = auth.CSRFToken(c.session)
	}
	return dto, nil
}

func (s *Server) deleteSession(c *call) (any, error) {
	if c.session == "" {
		return nil, badRequest("Not a session.")
	}
	setSessionCookie(c.w, "", -1)
	return nil, missing(s.cfg.Store.DeleteSession(c.r.Context(), c.id.SessionID))
}

func (s *Server) getStatus(*call) (any, error) {
	now, m := s.cfg.Clock.Now(), s.cfg.Soloist.Metrics()
	dto := statusDTO{
		Version: s.cfg.Version, StartedAt: s.started.UTC(), ServerTimeMS: now.UnixMilli(), MaxVolume: s.cfg.MaxVolume,
		Soloist: soloistDTO{
			Connected: s.cfg.State.Snapshot().Connected, Connections: m.Connections,
			Frames: m.Frames, UnknownEvents: m.UnknownEvents, DecodeErrors: m.DecodeErrors,
		},
	}
	sp := s.cfg.Spotify.Status()
	dto.Search = searchStatusDTO{Configured: sp.Configured, Connected: sp.Connected, ReconnectBy: opt(sp.ReconnectBy)}
	if b := s.build.Load(); b != nil {
		dto.Soloist.Build = &buildDTO{Version: b.Version, BuiltAt: b.BuiltAt, ExpiresAt: b.ExpiresAt(), Level: b.Level(now)}
	}
	return dto, nil
}

func (s *Server) getState(*call) (any, error) { return s.snapshot(), nil }

const (
	broadcastQueue = 10 // Soloist never broadcasts more entries than this
	maxQueue       = 80
)

func (s *Server) getQueue(c *call) (any, error) {
	limit, err := c.intParam("limit", broadcastQueue, 1, maxQueue)
	if err != nil {
		return nil, err
	}
	q := s.cfg.State.Snapshot().Queue
	if n := int(limit); n > broadcastQueue && len(q.Upcoming) <= broadcastQueue {
		if fresh := s.fetchQueue(c.r.Context()); fresh != nil {
			q = *fresh
		}
	}
	return toQueueDTO(q, int(limit)), nil
}

// fetchQueue asks Soloist for the long queue; nil means no answer in time.
func (s *Server) fetchQueue(ctx context.Context) *bus.Queue {
	ctx, cancel := context.WithTimeout(ctx, confirmTimeout)
	defer cancel()
	sub := s.cfg.Bus.Subscribe(bus.SubscribeOptions{Buffer: 64})
	defer s.cfg.Bus.Unsubscribe(sub)
	if err := s.cfg.Soloist.Send(ctx, upstream.GetQueue(maxQueue)); err != nil {
		return nil
	}
	for {
		select {
		case <-ctx.Done():
			return nil
		case ev := <-sub.C:
			if ev.Kind == bus.KindQueueChanged {
				return ev.Queue
			}
		}
	}
}

func (s *Server) getHistory(c *call) (any, error) {
	limit, err := c.intParam("limit", 50, 1, 200)
	if err != nil {
		return nil, err
	}
	before, err := c.intParam("before", 0, 0, 1<<53)
	if err != nil {
		return nil, err
	}
	var cursor time.Time
	if before > 0 {
		cursor = time.UnixMilli(before)
	}
	query := c.r.URL.Query()
	text, skipped := query.Get("q"), query.Get("skipped")
	if len(text) > 200 {
		return nil, badRequest("q must be at most 200 bytes.")
	}
	if skipped != "" && skipped != "true" && skipped != "false" {
		return nil, badRequest("skipped must be true or false.")
	}
	plays, err := s.cfg.Store.History(c.r.Context(), store.HistoryQuery{
		Limit: int(limit), Before: cursor, Text: text, Skipped: skipped == "true",
	})
	if err != nil {
		return nil, err
	}
	out := historyDTO{Plays: make([]playDTO, 0, len(plays))}
	for _, p := range plays {
		out.Plays = append(out.Plays, toPlayDTO(p))
	}
	if len(plays) == int(limit) {
		out.NextBefore = plays[len(plays)-1].StartedAt.UnixMilli()
	}
	return out, nil
}

// since reads the days parameter shared by the stats endpoints.
func (s *Server) since(c *call) (time.Time, error) {
	days, err := c.intParam("days", 30, 1, 3650)
	return s.cfg.Clock.Now().AddDate(0, 0, -int(days)), err
}

func (s *Server) getSummary(c *call) (any, error) {
	since, err := s.since(c)
	if err != nil {
		return nil, err
	}
	sum, err := s.cfg.Store.Summarise(c.r.Context(), since)
	if err != nil {
		return nil, err
	}
	dto := summaryDTO{
		Entries: sum.Plays, Plays: sum.Counted, Completed: sum.Completed,
		Skipped: sum.Skipped, ListenedMS: sum.ListenedMS,
	}
	if judged := sum.Counted + sum.Skipped; judged > 0 {
		dto.SkipRate = float64(sum.Skipped) / float64(judged)
	}
	return dto, nil
}

func (s *Server) getTop(c *call) (any, error) {
	since, err := s.since(c)
	if err != nil {
		return nil, err
	}
	limit, err := c.intParam("limit", 10, 1, 100)
	if err != nil {
		return nil, err
	}
	query := s.cfg.Store.TopTracks
	switch c.r.URL.Query().Get("by") {
	case "", "track":
	case "artist":
		query = s.cfg.Store.TopArtists
	case "album":
		query = s.cfg.Store.TopAlbums
	default:
		return nil, badRequest("by must be track, artist or album.")
	}
	top, err := query(c.r.Context(), since, int(limit))
	if err != nil {
		return nil, err
	}
	out := make([]topDTO, 0, len(top))
	for _, e := range top {
		out = append(out, topDTO{
			URI: e.URI, Name: e.Name, Creators: toCreators(e.Creators), Covers: toCovers(e.Covers),
			Plays: e.Plays, ListenedMS: e.ListenedMS,
		})
	}
	return map[string]any{"entries": out}, nil
}

// getDaily returns the last n calendar days in the hub's time zone.
func (s *Server) getDaily(c *call) (any, error) {
	days, err := c.intParam("days", 30, 1, 366)
	if err != nil {
		return nil, err
	}
	now := s.cfg.Clock.Now().In(time.Local)
	daily, err := s.cfg.Store.Daily(c.r.Context(), now.AddDate(0, 0, 1-int(days)), now)
	if err != nil {
		return nil, err
	}
	out := make([]dayDTO, 0, len(daily))
	for _, d := range daily {
		out = append(out, dayDTO(d))
	}
	return map[string]any{"days": out}, nil
}

func (s *Server) getHeatmap(c *call) (any, error) {
	since, err := s.since(c)
	if err != nil {
		return nil, err
	}
	grid, err := s.cfg.Store.Heatmap(c.r.Context(), since, time.Local)
	if err != nil {
		return nil, err
	}
	return map[string]any{"listened_ms": grid}, nil
}

func (s *Server) getTokens(c *call) (any, error) {
	tokens, err := s.cfg.Store.Tokens(c.r.Context())
	if err != nil {
		return nil, err
	}
	out := make([]tokenDTO, 0, len(tokens))
	for _, t := range tokens {
		out = append(out, toTokenDTO(t))
	}
	return map[string]any{"tokens": out}, nil
}

func (s *Server) postToken(c *call) (any, error) {
	var req struct {
		Name          string `json:"name"`
		Scopes        string `json:"scopes"`
		ExpiresInDays int    `json:"expires_in_days"`
	}
	if err := c.readJSON(&req); err != nil {
		return nil, err
	}
	if req.ExpiresInDays < 0 || req.ExpiresInDays > 3650 {
		return nil, badRequest("expires_in_days must be 0 to 3650.")
	}
	if err := checkGrant(req.Name, req.Scopes); err != nil {
		return nil, err
	}
	c.args = req
	t, secret, err := s.auth.CreateToken(c.r.Context(), req.Name, req.Scopes, time.Duration(req.ExpiresInDays)*24*time.Hour)
	if err != nil {
		return nil, err
	}
	c.status, c.target = http.StatusCreated, strconv.FormatInt(t.ID, 10)
	dto := toTokenDTO(t)
	dto.Secret = secret
	return dto, nil
}

// checkGrant turns bad names and scopes into a 400.
func checkGrant(name, scopes string) error {
	if err := auth.CheckName(name); err != nil {
		return badRequest("name must be 1 to 64 printable characters.")
	}
	if _, err := auth.ParseScopes(scopes); err != nil {
		return badRequest("scopes must list read, control, volume, search or admin.")
	}
	return nil
}

func missing(err error) error {
	if errors.Is(err, store.ErrNotFound) {
		return errNotFound
	}
	return err
}

// pathID reads {id} and records it as the audit target.
func (c *call) pathID() (int64, error) {
	id, err := strconv.ParseInt(c.r.PathValue("id"), 10, 64)
	if err != nil {
		return 0, errNotFound
	}
	c.target = strconv.FormatInt(id, 10)
	return id, nil
}

func (s *Server) deleteToken(c *call) (any, error) {
	id, err := c.pathID()
	if err != nil {
		return nil, err
	}
	return nil, missing(s.cfg.Store.RevokeToken(c.r.Context(), id, s.cfg.Clock.Now()))
}

func (s *Server) getCerts(c *call) (any, error) {
	certs, err := s.cfg.Store.ClientCerts(c.r.Context())
	if err != nil {
		return nil, err
	}
	out := make([]certDTO, 0, len(certs))
	for _, cert := range certs {
		out = append(out, certDTO{
			ID: cert.ID, Name: cert.Name, CreatedAt: cert.CreatedAt, ExpiresAt: cert.NotAfter, RevokedAt: opt(cert.RevokedAt),
		})
	}
	return map[string]any{"certs": out}, nil
}

func (s *Server) deleteCert(c *call) (any, error) {
	id, err := c.pathID()
	if err != nil {
		return nil, err
	}
	return nil, missing(s.cfg.Store.RevokeClientCert(c.r.Context(), id, s.cfg.Clock.Now()))
}

func (s *Server) postPairingCode(c *call) (any, error) {
	var req struct {
		Name   string `json:"name"`
		Scopes string `json:"scopes"`
	}
	if err := c.readJSON(&req); err != nil {
		return nil, err
	}
	if err := checkGrant(req.Name, req.Scopes); err != nil {
		return nil, err
	}
	c.args = req
	code, expires, err := s.auth.CreatePairingCode(c.r.Context(), req.Name, req.Scopes)
	if err != nil {
		return nil, err
	}
	c.status = http.StatusCreated
	// hosts lets the dashboard build a link that works from another device.
	return map[string]any{"code": code, "expires_at": expires.UTC(), "hosts": s.remoteHosts()}, nil
}

func (s *Server) getSessions(c *call) (any, error) {
	sessions, err := s.cfg.Store.Sessions(c.r.Context(), s.cfg.Clock.Now(), auth.SessionIdle)
	if err != nil {
		return nil, err
	}
	out := make([]sessionInfoDTO, 0, len(sessions))
	for _, se := range sessions {
		out = append(out, sessionInfoDTO{
			ID: se.ID, TokenID: se.Token.ID, Name: se.Token.Name, CreatedAt: se.CreatedAt, LastSeenAt: se.LastSeenAt,
			ExpiresAt: se.ExpiresAt, UserAgent: se.UserAgent, IP: se.IP, Current: se.ID == c.id.SessionID,
		})
	}
	return map[string]any{"sessions": out}, nil
}

func (s *Server) deleteAdminSession(c *call) (any, error) {
	id, err := c.pathID()
	if err != nil {
		return nil, err
	}
	return nil, missing(s.cfg.Store.DeleteSession(c.r.Context(), id))
}

func (s *Server) getAudit(c *call) (any, error) {
	limit, err := c.intParam("limit", 100, 1, 500)
	if err != nil {
		return nil, err
	}
	before, err := c.intParam("before", 0, 0, 1<<53)
	if err != nil {
		return nil, err
	}
	entries, err := s.cfg.Store.Audit(c.r.Context(), before, int(limit))
	if err != nil {
		return nil, err
	}
	out := make([]auditDTO, 0, len(entries))
	for _, e := range entries {
		out = append(out, auditDTO(e))
	}
	return map[string]any{"entries": out}, nil
}
