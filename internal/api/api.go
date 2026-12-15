// Package api is the authenticated HTTPS gateway: routing, the security
// checks every request passes, the command allowlist and the SSE stream.
// See docs/architecture.md §3.6 and docs/security.md.
package api

import (
	"context"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"math"
	"mime"
	"net"
	"net/http"
	"net/netip"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"soloist-hub/internal/audit"
	"soloist-hub/internal/auth"
	"soloist-hub/internal/bus"
	"soloist-hub/internal/clock"
	"soloist-hub/internal/health"
	"soloist-hub/internal/logx"
	"soloist-hub/internal/ratelimit"
	"soloist-hub/internal/state"
	"soloist-hub/internal/store"
	"soloist-hub/internal/upstream"
	"soloist-hub/internal/webapi"
)

const (
	sessionCookie = "__Host-shub_session"
	csrfHeader    = "X-CSRF-Token"
	maxBody       = 4 << 10
	writeTimeout  = 15 * time.Second
)

// Soloist is the part of the upstream client the gateway uses.
type Soloist interface {
	Send(ctx context.Context, cmd upstream.Command) error
	Metrics() upstream.Metrics
}

// Config wires a Server to the rest of the hub.
type Config struct {
	Hosts     []string // Host header allowlist
	MaxVolume int
	Version   string
	Store     *store.Store
	State     *state.Store
	Bus       *bus.Bus
	Soloist   Soloist
	Clock     clock.Clock
	Logger    *slog.Logger
	Dashboard fs.FS // the built web app, or nil
	Spotify   *webapi.Client
}

// Server is the gateway.
type Server struct {
	cfg     Config
	auth    *auth.Service
	audit   *audit.Log
	lockout *ratelimit.Lockout
	limits  map[string]*ratelimit.Limiter
	started time.Time
	build   atomic.Pointer[health.Build]

	commandSlot chan struct{} // one command at a time, see execute
	refresh     time.Duration // SSE snapshot interval

	mu           sync.Mutex
	streams      map[int64]int // open SSE streams by token
	spotifyLogin spotifyLogin  // the latest one started
}

// Rate-limit classes. Public, static and login are counted per IP, the rest per token.
const (
	classPublic  = "public"
	classStatic  = "static"
	classLogin   = "login"
	classRead    = "read"
	classControl = "control"
	classVolume  = "volume"
	classAdmin   = "admin"
	classSearch  = "search"
)

// New returns a Server.
func New(cfg Config) *Server {
	limit := func(perMinute, burst int) *ratelimit.Limiter { return ratelimit.New(cfg.Clock, perMinute, burst) }
	return &Server{
		cfg:     cfg,
		auth:    auth.New(cfg.Store, cfg.Clock),
		audit:   audit.New(cfg.Store, cfg.Clock, cfg.Logger),
		lockout: ratelimit.NewLockout(cfg.Clock),
		limits: map[string]*ratelimit.Limiter{
			classPublic:  limit(60, 20),
			classStatic:  limit(600, 120),
			classLogin:   limit(10, 5),
			classRead:    limit(240, 60),
			classControl: limit(30, 5),
			classVolume:  limit(60, 10),
			classAdmin:   limit(30, 10),
			classSearch:  limit(20, 10),
		},
		started:     cfg.Clock.Now(),
		commandSlot: make(chan struct{}, 1),
		refresh:     refreshEvery,
		streams:     make(map[int64]int),
	}
}

// SetBuild publishes the installed Soloist build for /status.
func (s *Server) SetBuild(b health.Build) { s.build.Store(&b) }

// Run serves HTTPS on addr until ctx is cancelled. There is no plaintext mode.
// Client certificates are optional, but must come from clientCAs.
func (s *Server) Run(ctx context.Context, addr string, cert tls.Certificate, clientCAs *x509.CertPool) error {
	ln, err := (&net.ListenConfig{}).Listen(ctx, "tcp", addr)
	if err != nil {
		return fmt.Errorf("api: listen: %w", err)
	}
	return s.serve(ctx, ln, cert, clientCAs)
}

func (s *Server) serve(ctx context.Context, ln net.Listener, cert tls.Certificate, clientCAs *x509.CertPool) error {
	srv := &http.Server{
		Handler: s.Handler(),
		TLSConfig: &tls.Config{
			MinVersion: tls.VersionTLS13, Certificates: []tls.Certificate{cert},
			ClientAuth: tls.VerifyClientCertIfGiven, ClientCAs: clientCAs,
		},
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       10 * time.Second,
		WriteTimeout:      writeTimeout,
		IdleTimeout:       time.Minute,
		MaxHeaderBytes:    16 << 10,
		BaseContext:       func(net.Listener) context.Context { return ctx }, // ends SSE streams
		ErrorLog:          slog.NewLogLogger(s.cfg.Logger.Handler(), slog.LevelDebug),
	}
	stop := context.AfterFunc(ctx, func() {
		grace, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		defer cancel()
		_ = srv.Shutdown(grace)
	})
	defer stop()
	if err := srv.ServeTLS(ln, "", ""); !errors.Is(err, http.ErrServerClosed) {
		return fmt.Errorf("api: serve: %w", err)
	}
	return nil
}

// apiError is an error the client may see. Its text never echoes input.
type apiError struct {
	status     int
	code       string
	message    string
	retryAfter time.Duration
}

func (e *apiError) Error() string { return e.code }

func fail(status int, code, message string) error {
	return &apiError{status: status, code: code, message: message}
}

var (
	errUnauthorized = fail(http.StatusUnauthorized, "unauthorized", "Missing or invalid credentials.")
	errForbidden    = fail(http.StatusForbidden, "forbidden", "This credential can't do that.")
	errOrigin       = fail(http.StatusForbidden, "bad_origin", "Cross-origin requests are not allowed.")
	errCSRF         = fail(http.StatusForbidden, "bad_csrf", "Missing or invalid CSRF token.")
	errNotFound     = fail(http.StatusNotFound, "not_found", "Not found.")
)

func badRequest(message string) error { return fail(http.StatusBadRequest, "bad_request", message) }

func tooMany(after time.Duration) error {
	return &apiError{
		status: http.StatusTooManyRequests, code: "rate_limited",
		message: "Too many requests.", retryAfter: after,
	}
}

// call is one request on its way through the checks.
type call struct {
	w       http.ResponseWriter
	r       *http.Request
	ip      string
	local   bool          // the client is on this machine
	id      auth.Identity // zero on public routes
	session string        // session secret, if a cookie authenticated
	status  int           // success status
	target  string        // for the audit log
	args    any           // for the audit log; never credentials
	audited bool
	change  bool // always worth an audit entry, even for a GET
	written bool // the handler wrote the response itself
}

// route is one endpoint. Everything except a public route needs credentials.
type route struct {
	pattern string
	scope   string // "" = any valid credential, or checked per command
	class   string // "" = charged by the handler
	public  bool
	linked  bool   // other sites may link to it, so there is no Origin check
	action  string // audit name
	handle  func(*Server, *call) (any, error)
}

// Handler returns the complete gateway handler.
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	for _, rt := range routes {
		mux.HandleFunc(rt.pattern, func(w http.ResponseWriter, r *http.Request) { s.dispatch(rt, w, r) })
	}
	mux.HandleFunc("/", func(w http.ResponseWriter, _ *http.Request) { writeError(w, errNotFound) })

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		host := hostname(r.Host)
		secureHeaders(w.Header(), host)
		if !slices.Contains(s.cfg.Hosts, host) {
			err := fail(http.StatusMisdirectedRequest, "bad_host", "Unknown host.")
			c := newCall(w, r)
			s.record(route{action: "request"}, c, err)
			writeError(w, err)
			return
		}
		mux.ServeHTTP(w, r)
	})
}

func hostname(hostport string) string {
	host := hostport
	if h, _, err := net.SplitHostPort(hostport); err == nil {
		host = h
	}
	return strings.ToLower(strings.Trim(host, "[]"))
}

func secureHeaders(h http.Header, host string) {
	h.Set("Content-Security-Policy", "default-src 'self'; img-src 'self' https://i.scdn.co; connect-src 'self'; "+
		"object-src 'none'; frame-ancestors 'none'; base-uri 'none'; form-action 'self'")
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("X-Frame-Options", "DENY")
	h.Set("Referrer-Policy", "no-referrer")
	h.Set("Cross-Origin-Opener-Policy", "same-origin")
	h.Set("Cross-Origin-Resource-Policy", "same-origin")
	h.Set("Cache-Control", "no-store")
	h.Set("X-Request-Id", rand.Text())
	// HSTS covers every port of a host name, so on localhost it would break
	// unrelated plain-HTTP development servers.
	if host != "localhost" {
		h.Set("Strict-Transport-Security", "max-age=31536000")
	}
}

func newCall(w http.ResponseWriter, r *http.Request) *call {
	c := &call{w: w, r: r, status: http.StatusOK}
	// The peer address is the only one trusted: no X-Forwarded-For.
	if ap, err := netip.ParseAddrPort(r.RemoteAddr); err == nil {
		addr := ap.Addr().Unmap().WithZone("")
		c.ip, c.local = addr.String(), addr.IsLoopback()
	}
	return c
}

func (s *Server) dispatch(rt route, w http.ResponseWriter, r *http.Request) {
	c := newCall(w, r)
	result, err := s.run(rt, c)
	if !c.audited {
		s.record(rt, c, err)
	}
	if c.written {
		return
	}
	if err != nil {
		var known *apiError
		if !errors.As(err, &known) {
			s.cfg.Logger.Error("api: request failed", "action", rt.action,
				"request_id", w.Header().Get("X-Request-Id"), "err", logx.RedactValue(err))
		}
		writeError(w, err)
		return
	}
	writeJSON(w, c.status, result)
}

// run applies the checks in order. docs/architecture.md §3.6 lists them.
func (s *Server) run(rt route, c *call) (any, error) {
	if err := checkOrigin(c.r); err != nil && !rt.linked {
		return nil, err
	}
	if rt.public {
		if err := s.limit(rt.class, c.ip); err != nil {
			return nil, err
		}
		return rt.handle(s, c)
	}
	if err := s.authenticate(c); err != nil {
		return nil, err
	}
	if c.session != "" && !safeMethod(c.r.Method) && !auth.CheckCSRF(c.session, c.r.Header.Get(csrfHeader)) {
		return nil, errCSRF
	}
	if rt.class != "" {
		if err := s.charge(c, rt.class); err != nil {
			return nil, err
		}
	}
	if rt.scope != "" && !c.id.Has(rt.scope) {
		return nil, errForbidden
	}
	return rt.handle(s, c)
}

func safeMethod(m string) bool { return m == http.MethodGet || m == http.MethodHead }

// checkOrigin refuses anything a browser marks as coming from another site.
// Non-browser clients send neither header.
func checkOrigin(r *http.Request) error {
	switch r.Header.Get("Sec-Fetch-Site") {
	case "", "same-origin", "none":
	default:
		return errOrigin
	}
	if o := r.Header.Get("Origin"); o != "" && !strings.EqualFold(o, "https://"+r.Host) {
		return errOrigin
	}
	return nil
}

// authenticate fills in c.id from a bearer token or a session cookie.
func (s *Server) authenticate(c *call) error {
	id, err := s.identify(c)
	if errors.Is(err, auth.ErrInvalid) {
		if err := s.limit(classPublic, c.ip); err != nil {
			return err
		}
		return errUnauthorized
	}
	if err != nil {
		return err
	}
	// Away from this machine, admin also needs a client certificate.
	if !c.local && id.Has(auth.ScopeAdmin) {
		ok, err := s.auth.ClientCertOK(c.r.Context(), c.r.TLS)
		if err != nil {
			return err
		}
		if !ok {
			id.Scopes = slices.DeleteFunc(id.Scopes, func(sc string) bool { return sc == auth.ScopeAdmin })
		}
	}
	c.id = id
	return nil
}

func (s *Server) identify(c *call) (auth.Identity, error) {
	ctx := c.r.Context()
	if h := c.r.Header.Get("Authorization"); h != "" {
		if wait := s.lockout.Blocked(c.ip); wait > 0 {
			return auth.Identity{}, tooMany(wait)
		}
		scheme, secret, _ := strings.Cut(h, " ")
		if !strings.EqualFold(scheme, "Bearer") {
			return auth.Identity{}, auth.ErrInvalid
		}
		id, err := s.auth.Bearer(ctx, secret)
		if errors.Is(err, auth.ErrInvalid) {
			s.lockout.Fail(c.ip)
		}
		return id, err
	}
	cookie, err := c.r.Cookie(sessionCookie)
	if err != nil {
		return auth.Identity{}, auth.ErrInvalid
	}
	id, err := s.auth.Session(ctx, cookie.Value)
	if err == nil {
		c.session = cookie.Value
	}
	return id, err
}

func (s *Server) limit(class, key string) error {
	if ok, wait := s.limits[class].Allow(key); !ok {
		return tooMany(wait)
	}
	return nil
}

// charge counts against the token, so its sessions share one budget.
func (s *Server) charge(c *call, class string) error {
	return s.limit(class, strconv.FormatInt(c.id.TokenID, 10))
}

// record audits the outcome. Changes are always written; refusals and reads
// repeat too often for that and are written once per minute and hour.
func (s *Server) record(rt route, c *call, err error) {
	c.audited = true
	e := store.AuditEntry{
		Actor: c.id.Name, ActorKind: "token", Action: rt.action, Target: c.target, Result: "ok", IP: c.ip,
	}
	switch {
	case c.id.TokenID == 0:
		e.ActorKind = "anonymous"
	case c.id.SessionID != 0:
		e.ActorKind = "session"
	}
	if c.args != nil {
		if b, err := json.Marshal(c.args); err == nil {
			e.ArgsJSON = string(b)
		}
	}
	var every time.Duration
	if safeMethod(c.r.Method) && !c.change {
		every = time.Hour
	}
	if err != nil {
		e.Result = "error"
		var known *apiError
		if errors.As(err, &known) {
			e.Result = known.code
			if known.status < 500 && !c.change {
				every = time.Minute
			}
		}
	}
	s.audit.Write(c.r.Context(), e, every)
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	if v == nil {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeError(w http.ResponseWriter, err error) {
	known := &apiError{status: http.StatusInternalServerError, code: "internal", message: "Something went wrong."}
	_ = errors.As(err, &known)
	switch known.status {
	case http.StatusUnauthorized:
		w.Header().Set("WWW-Authenticate", "Bearer")
	case http.StatusTooManyRequests:
		w.Header().Set("Retry-After", strconv.Itoa(int(math.Ceil(known.retryAfter.Seconds()))))
	}
	writeJSON(w, known.status, map[string]any{
		"error": map[string]string{"code": known.code, "message": known.message},
	})
}

// readJSON strictly decodes a small JSON body into v.
func (c *call) readJSON(v any) error {
	if mt, _, err := mime.ParseMediaType(c.r.Header.Get("Content-Type")); err != nil || mt != "application/json" {
		return fail(http.StatusUnsupportedMediaType, "bad_content_type", "Send application/json.")
	}
	dec := json.NewDecoder(http.MaxBytesReader(c.w, c.r.Body, maxBody))
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil {
		var tooBig *http.MaxBytesError
		if errors.As(err, &tooBig) {
			return fail(http.StatusRequestEntityTooLarge, "too_large", "Request body too large.")
		}
		return badRequest("Malformed JSON body.")
	}
	if _, err := dec.Token(); !errors.Is(err, io.EOF) {
		return badRequest("Malformed JSON body.")
	}
	return nil
}

// intParam reads an integer query parameter within [lo, hi].
func (c *call) intParam(name string, def, lo, hi int64) (int64, error) {
	raw := c.r.URL.Query().Get(name)
	if raw == "" {
		return def, nil
	}
	n, err := strconv.ParseInt(raw, 10, 64)
	if err != nil || n < lo || n > hi {
		return 0, badRequest(fmt.Sprintf("%s must be a number from %d to %d.", name, lo, hi))
	}
	return n, nil
}
