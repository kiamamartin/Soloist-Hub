package api

import (
	"bufio"
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"testing/fstest"
	"time"

	"soloist-hub/internal/auth"
	"soloist-hub/internal/bus"
	"soloist-hub/internal/clock"
	"soloist-hub/internal/state"
	"soloist-hub/internal/store"
	"soloist-hub/internal/upstream"
	"soloist-hub/internal/webapi"
	"soloist-hub/internal/webapi/fakespotify"
)

const allScopes = "read,control,volume,search,admin"

// fakeSoloist records commands and lets reply publish the resulting events.
type fakeSoloist struct {
	mu    sync.Mutex
	sent  []upstream.Command
	reply func(upstream.Command)
}

func (f *fakeSoloist) Metrics() upstream.Metrics { return upstream.Metrics{Connections: 1} }

func (f *fakeSoloist) Send(_ context.Context, cmd upstream.Command) error {
	f.mu.Lock()
	f.sent = append(f.sent, cmd)
	f.mu.Unlock()
	if f.reply != nil {
		f.reply(cmd)
	}
	return nil
}

func (f *fakeSoloist) count() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.sent)
}

type env struct {
	t       *testing.T
	srv     *Server
	h       http.Handler
	store   *store.Store
	state   *state.Store
	bus     *bus.Bus
	clock   *clock.Fake
	soloist *fakeSoloist
	auth    *auth.Service
	spotify *fakespotify.Server
}

func newEnv(t *testing.T) *env {
	t.Helper()
	st, err := store.Open(t.Context(), filepath.Join(t.TempDir(), "hub.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	e := &env{
		t: t, store: st, bus: bus.New(), soloist: &fakeSoloist{},
		clock: clock.NewFake(time.UnixMilli(1_700_000_000_000)),
	}
	e.state = state.New(e.clock)
	e.auth = auth.New(st, e.clock)
	e.spotify = fakespotify.New(t)
	search, err := webapi.New(t.Context(), webapi.Config{
		ClientID: "client", RedirectURI: "https://127.0.0.1/oauth/callback", Vault: st, Clock: e.clock,
		KeyFile: filepath.Join(t.TempDir(), "webapi.key"), AccountsURL: e.spotify.URL, APIURL: e.spotify.URL,
	})
	if err != nil {
		t.Fatal(err)
	}
	e.srv = New(Config{
		Spotify: search,
		Hosts:   []string{"localhost", "127.0.0.1", "hub.local"}, MaxVolume: 80, Version: "test",
		Store: st, State: e.state, Bus: e.bus, Soloist: e.soloist, Clock: e.clock,
		Logger: slog.New(slog.DiscardHandler),
		Dashboard: fstest.MapFS{
			"index.html":    {Data: []byte("<!doctype html><title>hub</title>")},
			"assets/app.js": {Data: []byte("export {}")},
		},
	})
	e.h = e.srv.Handler()
	e.state.Apply(bus.Event{Kind: bus.KindUpstreamUp})
	e.state.Apply(bus.Event{Kind: bus.KindPlaybackState, Playback: playing(50)})
	return e
}

func playing(volume int) *bus.Playback {
	return &bus.Playback{
		Status: "playing", IsActive: true, Volume: volume,
		Item: &bus.Track{URI: "spotify:track:a", Name: "Example Track", DurationMS: 200_000},
	}
}

func (e *env) token(scopes string) string {
	e.t.Helper()
	_, secret, err := e.auth.CreateToken(e.t.Context(), "test", scopes, 0)
	if err != nil {
		e.t.Fatal(err)
	}
	return secret
}

type option func(*http.Request)

func bearer(secret string) option {
	return func(r *http.Request) { r.Header.Set("Authorization", "Bearer "+secret) }
}
func from(addr string) option { return func(r *http.Request) { r.RemoteAddr = addr } }
func header(k, v string) option {
	return func(r *http.Request) {
		if k == "Host" {
			r.Host = v
			return
		}
		r.Header.Set(k, v)
	}
}

func cookie(secret string) option {
	return func(r *http.Request) { r.AddCookie(&http.Cookie{Name: sessionCookie, Value: secret}) }
}

func (e *env) do(method, path, body string, opts ...option) *httptest.ResponseRecorder {
	e.t.Helper()
	r := httptest.NewRequestWithContext(e.t.Context(), method, "https://localhost"+path, strings.NewReader(body))
	r.RemoteAddr = "127.0.0.1:50000"
	if body != "" {
		r.Header.Set("Content-Type", "application/json")
	}
	for _, o := range opts {
		o(r)
	}
	w := httptest.NewRecorder()
	e.h.ServeHTTP(w, r)
	return w
}

func code(t *testing.T, w *httptest.ResponseRecorder) string {
	t.Helper()
	var body struct {
		Error struct{ Code string }
	}
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
		t.Fatalf("status %d, body %q: %v", w.Code, w.Body, err)
	}
	return body.Error.Code
}

func (e *env) want(w *httptest.ResponseRecorder, status int, wantCode string) {
	e.t.Helper()
	if w.Code != status || (wantCode != "" && code(e.t, w) != wantCode) {
		e.t.Fatalf("got %d %s, want %d %s", w.Code, w.Body, status, wantCode)
	}
}

// audited reports whether an entry with this action and result exists.
func (e *env) audited(action, result string) bool {
	e.t.Helper()
	entries, err := e.store.Audit(e.t.Context(), 0, 1000)
	if err != nil {
		e.t.Fatal(err)
	}
	for _, a := range entries {
		if a.Action == action && a.Result == result {
			return true
		}
	}
	return false
}

func (rt route) request() (method, path string) {
	method, path, _ = strings.Cut(rt.pattern, " ")
	return method, strings.NewReplacer("{id}", "1", "{$}", "", "{file}", "app.js", "/search", "/search?q=x").Replace(path)
}

// Every protected endpoint must refuse missing credentials, wrong scopes and
// floods, and leave an audit entry each time (AGENTS.md hard rule 3).
func TestEveryRouteIsProtected(t *testing.T) {
	for _, rt := range routes {
		method, path := rt.request()
		t.Run(rt.pattern, func(t *testing.T) {
			if rt.public {
				e := newEnv(t)
				for range 200 {
					if w := e.do(method, path, ""); w.Code == http.StatusTooManyRequests {
						if !e.audited(rt.action, "rate_limited") {
							t.Fatal("429 not audited")
						}
						return
					}
				}
				t.Fatal("never rate limited")
			}

			e := newEnv(t)
			e.want(e.do(method, path, ""), 401, "unauthorized")
			e.want(e.do(method, path, "", bearer("shub_wrong")), 401, "unauthorized")
			e.want(e.do(method, path, "", cookie("wrong")), 401, "unauthorized")
			if !e.audited(rt.action, "unauthorized") {
				t.Fatal("401 not audited")
			}

			if rt.scope != "" {
				var others []string
				for s := range strings.SplitSeq(allScopes, ",") {
					if s != rt.scope {
						others = append(others, s)
					}
				}
				e.want(e.do(method, path, "", bearer(e.token(strings.Join(others, ",")))), 403, "forbidden")
				if !e.audited(rt.action, "forbidden") {
					t.Fatal("403 not audited")
				}
			}

			if rt.class != "" {
				secret := e.token(allScopes)
				id, err := e.auth.Bearer(t.Context(), secret)
				if err != nil {
					t.Fatal(err)
				}
				for e.srv.charge(&call{id: id}, rt.class) == nil { // drain the budget
				}
				w := e.do(method, path, "", bearer(secret))
				e.want(w, 429, "rate_limited")
				if w.Header().Get("Retry-After") == "" {
					t.Fatal("429 without Retry-After")
				}
				if !e.audited(rt.action, "rate_limited") {
					t.Fatal("429 not audited")
				}
			}
		})
	}
}

func TestReadsSucceedAndAreAudited(t *testing.T) {
	e := newEnv(t)
	e.connectSpotify()
	secret := e.token(allScopes)
	for _, rt := range routes {
		method, path := rt.request()
		if method != http.MethodGet || rt.action == "events" || rt.action == "spotify.connect" {
			continue
		}
		e.want(e.do(method, path, "", bearer(secret)), 200, "")
		if !e.audited(rt.action, "ok") {
			t.Errorf("%s: success not audited", rt.pattern)
		}
	}
}

func TestEveryCommandChecksScopeAndRate(t *testing.T) {
	args := map[string]string{
		"seek": `{"position_ms":1}`, "add_to_queue": `{"uri":"spotify:track:a"}`, "set_volume": `{"volume":50}`,
		"set_shuffle": `{"enabled":true}`, "set_repeat_context": `{"enabled":true}`, "set_repeat_track": `{"enabled":true}`,
	}
	for name, spec := range commands {
		t.Run(name, func(t *testing.T) {
			e := newEnv(t)
			e.soloist.reply = func(cmd upstream.Command) {
				// Satisfies every predicate in turn.
				on := &bus.Playback{Status: "playing", Volume: 50, Options: bus.Options{Shuffle: true, Repeat: "context"}}
				off := &bus.Playback{Status: "paused", Options: bus.Options{Repeat: "track"}}
				for _, ev := range []bus.Event{
					{Kind: bus.KindCommandResult, Command: cmd.Name},
					{Kind: bus.KindTrackChanged, Playback: on},
					{Kind: bus.KindPlaybackChanged, Playback: off},
					{Kind: bus.KindPositionSync, Playback: on},
					{Kind: bus.KindQueueChanged, Queue: &bus.Queue{}},
					{Kind: bus.KindDeviceChanged, Auth: &bus.AuthState{IsActive: cmd.Name == "activate"}},
				} {
					_ = e.bus.Publish(t.Context(), ev)
				}
			}
			body := `{"command":"` + name + `"}`
			if a := args[name]; a != "" {
				body = `{"command":"` + name + `","args":` + a + `}`
			}
			var others []string
			for s := range strings.SplitSeq(allScopes, ",") {
				if s != spec.scope {
					others = append(others, s)
				}
			}
			e.want(e.do("POST", "/api/v1/commands", body, bearer(e.token(strings.Join(others, ",")))), 403, "forbidden")
			if e.soloist.count() != 0 {
				t.Fatal("a refused command reached Soloist")
			}

			secret := e.token(spec.scope)
			w := e.do("POST", "/api/v1/commands", body, bearer(secret))
			e.want(w, 202, "")
			if !strings.Contains(w.Body.String(), `"confirmed":true`) {
				t.Fatalf("not confirmed: %s", w.Body)
			}
			if e.soloist.count() != 1 || e.soloist.sent[0].Name != name {
				t.Fatalf("sent = %+v", e.soloist.sent)
			}
			limited := false
			for range 20 {
				limited = limited || e.do("POST", "/api/v1/commands", body, bearer(secret)).Code == 429
			}
			if !limited || !e.audited("command", "ok") || !e.audited("command", "rate_limited") {
				t.Fatalf("limited=%v", limited)
			}
		})
	}
}

func TestCommandValidation(t *testing.T) {
	for body, want := range map[string]string{
		`{"command":"get_state"}`:                                                   "unknown_command",
		`{"command":"eval","args":{"x":1}}`:                                         "unknown_command",
		`{"command":"pause","args":{"type":"x"}}`:                                   "bad_request",
		`{"command":"seek","args":{"position_ms":-1}}`:                              "bad_request",
		`{"command":"seek"}`:                                                        "bad_request",
		`{"command":"set_volume","args":{"volume":101}}`:                            "bad_request",
		`{"command":"set_volume","args":{"volume":"50"}}`:                           "bad_request",
		`{"command":"set_shuffle"}`:                                                 "bad_request",
		`{"command":"add_to_queue","args":{"uri":"spotify:album:a"}}`:               "bad_request",
		`{"command":"play","args":{"uri":"file:///etc/passwd"}}`:                    "bad_request",
		`{"command":"play","args":{"uri":"spotify:track:a\",\"command\":\"pause"}}`: "bad_request",
		`{"command":"pause","extra":1}`:                                             "bad_request",
		`{"command":"pause"} {}`:                                                    "bad_request",
		`not json`:                                                                  "bad_request",
		`{"command":"` + strings.Repeat("x", maxBody) + `"}`:                        "too_large",
	} {
		e := newEnv(t)
		w := e.do("POST", "/api/v1/commands", body, bearer(e.token(allScopes)))
		if got := code(t, w); got != want {
			t.Errorf("%.60s: %d %s, want %s", body, w.Code, got, want)
		}
		if e.soloist.count() != 0 {
			t.Errorf("%.60s: reached Soloist", body)
		}
	}
	e := newEnv(t)
	e.want(e.do("POST", "/api/v1/commands", `{"command":"pause"}`, bearer(e.token("control")),
		header("Content-Type", "text/plain")), 415, "bad_content_type")
}

func TestVolumeLimits(t *testing.T) {
	e := newEnv(t) // at 50, ceiling 80
	e.soloist.reply = func(cmd upstream.Command) {
		_ = e.bus.Publish(t.Context(), bus.Event{Kind: bus.KindVolumeChanged, Volume: cmd.Args["volume"].(int)}) //nolint:errcheck // set by buildSetVolume
	}
	set := func(scopes, volume string) *httptest.ResponseRecorder {
		return e.do("POST", "/api/v1/commands", `{"command":"set_volume","args":{"volume":`+volume+`}}`, bearer(e.token(scopes)))
	}
	e.want(set("volume", "70"), 202, "")
	e.want(set("volume", "71"), 403, "volume_step")
	e.want(set("volume", "0"), 202, "") // turning down is never limited
	e.want(set("volume,admin", "10"), 202, "")
	e.want(set("volume,admin", "81"), 403, "volume_limit")
	if e.soloist.count() != 3 {
		t.Fatalf("%d commands sent, want 3", e.soloist.count())
	}
}

func TestCommandOutcomes(t *testing.T) {
	post := func(e *env, cmd string) *httptest.ResponseRecorder {
		return e.do("POST", "/api/v1/commands", `{"command":"`+cmd+`"}`, bearer(e.token("control")))
	}
	e := newEnv(t)
	e.soloist.reply = func(upstream.Command) {
		_ = e.bus.Publish(t.Context(), bus.Event{Kind: bus.KindError, Message: "no"})
	}
	e.want(post(e, "pause"), 502, "soloist_refused")

	// Already playing: the dispatch acknowledgement is all there will be.
	e.soloist.reply = func(cmd upstream.Command) {
		_ = e.bus.Publish(t.Context(), bus.Event{Kind: bus.KindCommandResult, Command: cmd.Name})
	}
	if w := post(e, "play"); !strings.Contains(w.Body.String(), `"confirmed_by":"command_result"`) {
		t.Fatalf("play while playing: %s", w.Body)
	}

	e.state.Apply(bus.Event{Kind: bus.KindUpstreamDown})
	sent := e.soloist.count()
	e.want(post(e, "pause"), 503, "soloist_unavailable")
	if e.soloist.count() != sent {
		t.Fatal("queued a command while disconnected")
	}
}

func (e *env) login(credential string, opts ...option) (*httptest.ResponseRecorder, *http.Cookie, string) {
	e.t.Helper()
	w := e.do("POST", "/api/v1/session", `{"credential":"`+credential+`"}`, opts...)
	var dto sessionDTO
	_ = json.Unmarshal(w.Body.Bytes(), &dto)
	for _, c := range w.Result().Cookies() {
		return w, c, dto.CSRFToken
	}
	return w, nil, ""
}

func TestSessionAndCSRF(t *testing.T) {
	e := newEnv(t)
	w, ck, csrf := e.login(e.token("read,control"))
	e.want(w, 201, "")
	if ck.Name != "__Host-shub_session" || !ck.Secure || !ck.HttpOnly || ck.SameSite != http.SameSiteStrictMode ||
		ck.Path != "/" || ck.Domain != "" {
		t.Fatalf("cookie flags: %+v", ck)
	}
	s := cookie(ck.Value)
	e.want(e.do("GET", "/api/v1/state", "", s), 200, "")

	pause := `{"command":"pause"}`
	e.want(e.do("POST", "/api/v1/commands", pause, s), 403, "bad_csrf")
	e.want(e.do("POST", "/api/v1/commands", pause, s, header(csrfHeader, "x"+csrf[1:]+"x")), 403, "bad_csrf")
	if e.soloist.count() != 0 {
		t.Fatal("CSRF failure reached Soloist")
	}
	e.soloist.reply = func(upstream.Command) {
		_ = e.bus.Publish(t.Context(), bus.Event{Kind: bus.KindPlaybackChanged, Playback: &bus.Playback{Status: "paused"}})
	}
	e.want(e.do("POST", "/api/v1/commands", pause, s, header(csrfHeader, csrf)), 202, "")

	// A reloaded page can ask for the same CSRF token again.
	if w := e.do("GET", "/api/v1/session", "", s); !strings.Contains(w.Body.String(), csrf) {
		t.Fatalf("session: %s", w.Body)
	}
	e.want(e.do("DELETE", "/api/v1/session", "", s, header(csrfHeader, csrf)), 204, "")
	e.want(e.do("GET", "/api/v1/state", "", s), 401, "unauthorized")
}

func TestPairingCodeWorksOnceAndExpires(t *testing.T) {
	e := newEnv(t)
	pair := func() string {
		c, _, err := e.auth.CreatePairingCode(t.Context(), "phone", "read")
		if err != nil {
			t.Fatal(err)
		}
		return c
	}
	c := pair()
	w, ck, _ := e.login(strings.ToLower(c))
	e.want(w, 201, "")
	e.want(e.do("GET", "/api/v1/state", "", cookie(ck.Value)), 200, "")
	w, _, _ = e.login(c)
	e.want(w, 401, "unauthorized")

	c = pair()
	e.clock.Advance(auth.PairingTTL)
	w, _, _ = e.login(c)
	e.want(w, 401, "unauthorized")
}

func TestLockoutAfterFailedLogins(t *testing.T) {
	e := newEnv(t)
	good := e.token("read")
	for range 5 {
		w, _, _ := e.login("AAAA-AAAA")
		e.want(w, 401, "unauthorized")
	}
	e.clock.Advance(30 * time.Second) // refills the rate limit, not the lockout
	w, _, _ := e.login(good)
	e.want(w, 429, "rate_limited")
	e.want(e.do("GET", "/api/v1/state", "", bearer(good)), 429, "rate_limited")
	e.want(e.do("GET", "/api/v1/state", "", bearer(good), from("192.168.1.9:1")), 200, "") // other clients are unaffected
	e.clock.Advance(31 * time.Second)
	e.want(e.do("GET", "/api/v1/state", "", bearer(good)), 200, "")
}

func TestLockoutAfterBadBearerTokens(t *testing.T) {
	e := newEnv(t)
	good := bearer(e.token("read"))
	for range 5 {
		e.want(e.do("GET", "/api/v1/state", "", bearer("shub_wrong")), 401, "unauthorized")
	}
	e.want(e.do("GET", "/api/v1/state", "", good), 429, "rate_limited")
}

func TestRevocationClosesOpenStreams(t *testing.T) {
	e := newEnv(t)
	e.srv.refresh = 20 * time.Millisecond
	secret := e.token("read")
	srv := httptest.NewServer(e.h) // recorders don't support write deadlines
	defer srv.Close()
	resp, err := get(t, srv.Client(), srv.URL+"/api/v1/events", secret)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	done := make(chan string, 1)
	go func() {
		b, _ := io.ReadAll(resp.Body)
		done <- string(b)
	}()
	time.Sleep(200 * time.Millisecond)
	select {
	case <-done:
		t.Fatal("stream ended before the token was revoked")
	default:
	}
	if err := e.store.RevokeToken(t.Context(), 1, e.clock.Now()); err != nil {
		t.Fatal(err)
	}
	select {
	case body := <-done:
		if strings.Count(body, "event: snapshot") < 2 {
			t.Fatalf("no refreshes before revocation: %q", body)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("stream outlived its token")
	}
}

func TestRevocationIsImmediate(t *testing.T) {
	e := newEnv(t)
	secret := e.token("read")
	_, ck, _ := e.login(secret)
	admin := e.token("admin")
	e.want(e.do("DELETE", "/api/v1/admin/tokens/1", "", bearer(admin)), 204, "")
	e.want(e.do("GET", "/api/v1/state", "", bearer(secret)), 401, "unauthorized")
	e.want(e.do("GET", "/api/v1/state", "", cookie(ck.Value)), 401, "unauthorized")
	e.want(e.do("DELETE", "/api/v1/admin/tokens/1", "", bearer(admin)), 404, "not_found")
}

func TestHostAndOriginChecks(t *testing.T) {
	e := newEnv(t)
	secret := bearer(e.token("read"))
	for _, host := range []string{"evil.example", "evil.example:8443", "localhost.evil.example", "", "169.254.1.1"} {
		e.want(e.do("GET", "/api/v1/state", "", secret, header("Host", host)), 421, "bad_host")
	}
	for _, host := range []string{"localhost:8443", "LOCALHOST", "127.0.0.1:8443", "hub.local"} {
		e.want(e.do("GET", "/api/v1/state", "", secret, header("Host", host)), 200, "")
	}
	for _, o := range []option{
		header("Origin", "https://evil.example"), header("Origin", "null"), header("Origin", "http://localhost"),
		header("Origin", "https://localhost:9999"), header("Sec-Fetch-Site", "cross-site"), header("Sec-Fetch-Site", "same-site"),
	} {
		e.want(e.do("GET", "/api/v1/state", "", secret, o), 403, "bad_origin")
		e.want(e.do("GET", "/api/v1/events", "", secret, o), 403, "bad_origin")
		e.want(e.do("POST", "/api/v1/session", `{"credential":"x"}`, o), 403, "bad_origin")
	}
	e.want(e.do("GET", "/api/v1/state", "", secret, header("Origin", "https://localhost"), header("Sec-Fetch-Site", "same-origin")), 200, "")
	if !e.audited("request", "bad_host") || !e.audited("state", "bad_origin") {
		t.Fatal("refusals not audited")
	}
}

func TestAdminNeedsThisMachine(t *testing.T) {
	e := newEnv(t)
	secret := bearer(e.token(allScopes))
	e.want(e.do("GET", "/api/v1/admin/tokens", "", secret), 200, "")
	for _, remote := range []string{"192.168.1.9:1", "[fd00::1]:1", "not-an-address"} {
		e.want(e.do("GET", "/api/v1/admin/tokens", "", secret, from(remote), header("X-Forwarded-For", "127.0.0.1")), 403, "forbidden")
		e.want(e.do("GET", "/api/v1/state", "", secret, from(remote)), 200, "")
	}
}

func TestSecurityHeaders(t *testing.T) {
	e := newEnv(t)
	for _, path := range []string{"/api/v1/state", "/api/v1/health", "/nope"} {
		h := e.do("GET", path, "", header("Host", "hub.local")).Header()
		for k, want := range map[string]string{
			"Content-Security-Policy": "frame-ancestors 'none'", "X-Content-Type-Options": "nosniff",
			"Strict-Transport-Security": "max-age", "Cache-Control": "no-store", "Referrer-Policy": "no-referrer",
		} {
			if !strings.Contains(h.Get(k), want) {
				t.Errorf("%s: %s = %q", path, k, h.Get(k))
			}
		}
		if strings.Contains(h.Get("Content-Security-Policy"), "unsafe") || h.Get("Access-Control-Allow-Origin") != "" {
			t.Errorf("%s: permissive headers: %v", path, h)
		}
	}
	if h := e.do("GET", "/api/v1/health", "").Header(); h.Get("Strict-Transport-Security") != "" {
		t.Error("HSTS on localhost")
	}
}

func TestSecretsNeverReachTheAuditLog(t *testing.T) {
	e := newEnv(t)
	admin := bearer(e.token("admin"))
	w := e.do("POST", "/api/v1/admin/tokens", `{"name":"guest","scopes":"read"}`, admin)
	e.want(w, 201, "")
	var created tokenDTO
	if err := json.Unmarshal(w.Body.Bytes(), &created); err != nil || created.Secret == "" {
		t.Fatalf("created = %+v, %v", created, err)
	}
	pw := e.do("POST", "/api/v1/admin/pairing-codes", `{"name":"guest","scopes":"read"}`, admin)
	e.want(pw, 201, "")
	var paired struct{ Code string }
	_ = json.Unmarshal(pw.Body.Bytes(), &paired)
	e.do("POST", "/api/v1/commands", `{"command":"`+created.Secret+`"}`, admin)

	list := e.do("GET", "/api/v1/admin/tokens", "", admin).Body.String()
	log := e.do("GET", "/api/v1/admin/audit", "", admin).Body.String()
	for _, secret := range []string{created.Secret, paired.Code} {
		if strings.Contains(list, secret) || strings.Contains(log, secret) {
			t.Fatal("a secret was returned or logged")
		}
	}
	if !strings.Contains(log, "admin.tokens.create") {
		t.Fatalf("audit = %s", log)
	}
}

func TestBadParameters(t *testing.T) {
	e := newEnv(t)
	secret := bearer(e.token(allScopes))
	for _, path := range []string{
		"/queue?limit=0", "/queue?limit=81", "/history?limit=x", "/history?before=-1", "/stats/top?by=genre",
		"/stats/summary?days=0", "/admin/audit?limit=501",
		"/search", "/search?q=%20", "/search?q=" + strings.Repeat("x", 201), "/search?q=x&limit=11",
		"/search?q=x&type=user", "/search?q=x&type=track,track", "/search?q=x&type=track,",
	} {
		e.want(e.do("GET", "/api/v1"+path, "", secret), 400, "bad_request")
	}
	for _, body := range []string{`{"name":"","scopes":"read"}`, `{"name":"x","scopes":"root"}`, `{"name":"x","scopes":"read","expires_in_days":-1}`} {
		e.want(e.do("POST", "/api/v1/admin/tokens", body, secret), 400, "bad_request")
	}
}

// TestOverTLS covers what httptest recorders can't: TLS, streaming, shutdown.
func TestOverTLS(t *testing.T) {
	e := newEnv(t)
	dir := t.TempDir()
	if _, err := auth.InitCerts(dir, []string{"localhost", "127.0.0.1"}, time.Now()); err != nil {
		t.Fatal(err)
	}
	p := auth.Certs(dir)
	cert, err := tls.LoadX509KeyPair(p.Server, p.ServerKey)
	if err != nil {
		t.Fatal(err)
	}
	pem, err := os.ReadFile(p.CA)
	if err != nil {
		t.Fatal(err)
	}
	roots := x509.NewCertPool()
	roots.AppendCertsFromPEM(pem)

	ln, err := (&net.ListenConfig{}).Listen(t.Context(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	ctx, stop := context.WithCancel(t.Context())
	defer stop()
	done := make(chan error, 1)
	go func() { done <- e.srv.serve(ctx, ln, cert, nil) }()
	url := "https://" + ln.Addr().String()
	client := &http.Client{Transport: &http.Transport{TLSClientConfig: &tls.Config{RootCAs: roots}, ForceAttemptHTTP2: true}}

	old := &http.Client{Transport: &http.Transport{TLSClientConfig: &tls.Config{RootCAs: roots, MaxVersion: tls.VersionTLS12}}} // #nosec G402 -- must be refused
	if resp, err := get(t, old, url+"/api/v1/health", ""); err == nil {
		_ = resp.Body.Close()
		t.Fatal("TLS 1.2 accepted")
	}
	if resp, err := get(t, http.DefaultClient, "http://"+ln.Addr().String()+"/api/v1/health", ""); err == nil {
		if resp.StatusCode == 200 {
			t.Fatal("plaintext accepted")
		}
		_ = resp.Body.Close()
	}

	secret := e.token("read")
	resp, err := get(t, client, url+"/api/v1/events", secret)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != 200 || resp.Header.Get("Content-Type") != "text/event-stream" {
		t.Fatalf("events: %d %v", resp.StatusCode, resp.Header)
	}
	lines := bufio.NewScanner(resp.Body)
	next := func() (string, string) {
		var name, data string
		for lines.Scan() {
			if v, ok := strings.CutPrefix(lines.Text(), "event: "); ok {
				name = v
			} else if v, ok := strings.CutPrefix(lines.Text(), "data: "); ok {
				data = v
			} else if lines.Text() == "" {
				return name, data
			}
		}
		return "", ""
	}
	if name, data := next(); name != "snapshot" || !strings.Contains(data, "Example Track") {
		t.Fatalf("first event %s %s", name, data)
	}
	_ = e.bus.Publish(ctx, bus.Event{Kind: bus.KindVolumeChanged, Volume: 33})
	if name, data := next(); name != "volume" || data != `{"volume":33}` {
		t.Fatalf("second event %s %s", name, data)
	}
	for range maxStreams - 1 {
		r, err := get(t, client, url+"/api/v1/events", secret)
		if err != nil || r.StatusCode != 200 {
			t.Fatalf("extra stream: %v %v", r, err)
		}
		defer func() { _ = r.Body.Close() }()
	}
	r, err := get(t, client, url+"/api/v1/events", secret)
	if err != nil || r.StatusCode != 429 {
		t.Fatalf("stream over the limit: %v %v", r, err)
	}
	_ = r.Body.Close()

	stop()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("serve: %v", err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("open streams blocked shutdown")
	}
	if name, _ := next(); name != "" {
		t.Fatalf("stream still open: %s", name)
	}
}

func get(t *testing.T, c *http.Client, url, secret string) (*http.Response, error) {
	t.Helper()
	req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, url, nil)
	if err != nil {
		t.Fatal(err)
	}
	if secret != "" {
		req.Header.Set("Authorization", "Bearer "+secret)
	}
	return c.Do(req)
}

func TestLongQueueIsFetched(t *testing.T) {
	e := newEnv(t)
	e.soloist.reply = func(cmd upstream.Command) {
		if cmd.Name == "get_queue" {
			_ = e.bus.Publish(t.Context(), bus.Event{Kind: bus.KindQueueChanged, Queue: &bus.Queue{Upcoming: make([]bus.QueueEntry, 40)}})
		}
	}
	w := e.do("GET", "/api/v1/queue?limit=25", "", bearer(e.token("read")))
	var q queueDTO
	if err := json.Unmarshal(w.Body.Bytes(), &q); err != nil || len(q.Upcoming) != 25 {
		t.Fatalf("upcoming = %d, %v", len(q.Upcoming), err)
	}
}

func TestInternalErrorsStayInternal(t *testing.T) {
	e := newEnv(t)
	var buf bytes.Buffer
	e.srv.cfg.Logger = slog.New(slog.NewTextHandler(&buf, nil))
	secret := e.token("read")
	e.do("GET", "/api/v1/state", "", bearer(secret))
	_ = e.store.Close()
	w := e.do("GET", "/api/v1/state", "", bearer(secret))
	e.want(w, 500, "internal")
	body, _ := io.ReadAll(w.Body)
	if strings.Contains(string(body), "sql") || strings.Contains(buf.String(), secret) {
		t.Fatalf("leak: body %s log %s", body, buf.String())
	}
	if buf.Len() == 0 {
		t.Fatal("internal error not logged")
	}
}
