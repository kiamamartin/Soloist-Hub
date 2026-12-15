package webapi

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"soloist-hub/internal/clock"
	"soloist-hub/internal/webapi/fakespotify"
)

type vault struct {
	mu   sync.Mutex
	data []byte
}

func (v *vault) LoadSpotifyLogin(context.Context) ([]byte, error) {
	v.mu.Lock()
	defer v.mu.Unlock()
	return v.data, nil
}

func (v *vault) SaveSpotifyLogin(_ context.Context, data []byte) error {
	v.mu.Lock()
	defer v.mu.Unlock()
	v.data = data
	return nil
}

type env struct {
	t       *testing.T
	c       *Client
	cfg     Config
	spotify *fakespotify.Server
	clock   *clock.Fake
	vault   *vault
}

func newEnv(t *testing.T) *env {
	t.Helper()
	e := &env{t: t, spotify: fakespotify.New(t), clock: clock.NewFake(time.UnixMilli(1_700_000_000_000)), vault: &vault{}}
	e.cfg = Config{
		ClientID: "client", RedirectURI: "https://127.0.0.1:8443/oauth/callback", Vault: e.vault, Clock: e.clock,
		KeyFile: filepath.Join(t.TempDir(), "webapi.key"), AccountsURL: e.spotify.URL, APIURL: e.spotify.URL,
	}
	e.restart()
	return e
}

func (e *env) restart() {
	e.t.Helper()
	c, err := New(e.t.Context(), e.cfg)
	if err != nil {
		e.t.Fatal(err)
	}
	e.c = c
}

func (e *env) connect() {
	e.t.Helper()
	u, err := e.c.StartLogin()
	if err != nil {
		e.t.Fatal(err)
	}
	back := e.spotify.Approve(u)
	if err := e.c.FinishLogin(e.t.Context(), back.Get("state"), back.Get("code")); err != nil {
		e.t.Fatal(err)
	}
}

func (e *env) search(q string) (Results, error) {
	return e.c.Search(e.t.Context(), q, []string{"track", "album", "playlist"}, 5)
}

func (e *env) mustSearch(q string) Results {
	e.t.Helper()
	r, err := e.search(q)
	if err != nil {
		e.t.Fatal(err)
	}
	return r
}

func TestLoginURL(t *testing.T) {
	e := newEnv(t)
	raw, err := e.c.StartLogin()
	if err != nil {
		t.Fatal(err)
	}
	u, _ := url.Parse(raw)
	q := u.Query()
	if u.Path != "/authorize" || q.Get("code_challenge_method") != "S256" || len(q.Get("code_challenge")) != 43 ||
		len(q.Get("state")) != 43 || q.Get("redirect_uri") != e.cfg.RedirectURI || q.Has("scope") {
		t.Fatalf("url = %s", raw)
	}
	if strings.Contains(raw, e.c.pending.verifier) {
		t.Fatal("the verifier left the hub")
	}
}

func TestStateWorksOnceAndExpires(t *testing.T) {
	e := newEnv(t)
	finish := func(state, code string) error { return e.c.FinishLogin(t.Context(), state, code) }
	if err := finish("", "code"); !errors.Is(err, ErrBadState) {
		t.Fatalf("no login started: %v", err)
	}
	u, _ := e.c.StartLogin()
	back := e.spotify.Approve(u)
	state, code := back.Get("state"), back.Get("code")
	if err := finish("wrong", code); !errors.Is(err, ErrBadState) {
		t.Fatalf("wrong state: %v", err)
	}
	if err := finish(state, code); err != nil { // a wrong guess doesn't end the login
		t.Fatal(err)
	}
	if err := finish(state, code); !errors.Is(err, ErrBadState) {
		t.Fatalf("second use: %v", err)
	}

	u, _ = e.c.StartLogin()
	back = e.spotify.Approve(u)
	e.clock.Advance(pendingTTL)
	if err := finish(back.Get("state"), back.Get("code")); !errors.Is(err, ErrBadState) {
		t.Fatalf("expired: %v", err)
	}

	u, _ = e.c.StartLogin()
	if err := finish(e.spotify.Approve(u).Get("state"), ""); !errors.Is(err, ErrDenied) {
		t.Fatalf("declined: %v", err)
	}
	if !e.c.Status().Connected {
		t.Fatal("a declined login ended the working one")
	}
}

func TestLoginSurvivesRestartsAndIsEncrypted(t *testing.T) {
	e := newEnv(t)
	if _, err := e.search("x"); !errors.Is(err, ErrNotConnected) {
		t.Fatalf("before connecting: %v", err)
	}
	e.connect()
	if s := e.c.Status(); !s.Connected || !s.ReconnectBy.Equal(e.clock.Now().Add(180*24*time.Hour)) {
		t.Fatalf("status = %+v", s)
	}
	if strings.Contains(string(e.vault.data), "refresh-") {
		t.Fatal("refresh token stored in the clear")
	}
	if fi, err := os.Stat(e.cfg.KeyFile); err != nil || fi.Mode().Perm() != 0o600 {
		t.Fatalf("key file: %v %v", fi, err)
	}

	// Each restart refreshes, and so replaces the stored refresh token.
	for range 3 {
		e.restart()
		e.mustSearch("x")
	}
	if n := e.spotify.Refreshes(); n != 3 {
		t.Fatalf("%d refreshes", n)
	}

	e.cfg.ClientID = "other"
	e.restart()
	if e.c.Status().Connected {
		t.Fatal("kept a login that belongs to another app")
	}
	e.cfg.ClientID = "client"
	if err := os.WriteFile(e.cfg.KeyFile, make([]byte, keySize), 0o600); err != nil {
		t.Fatal(err)
	}
	if c, err := New(t.Context(), e.cfg); err == nil || c.Status().Connected {
		t.Fatalf("wrong key: %v", err)
	}
}

func TestAccessTokenIsRenewed(t *testing.T) {
	e := newEnv(t)
	e.connect()
	e.mustSearch("a")
	e.mustSearch("b")
	if n := e.spotify.Refreshes(); n != 0 {
		t.Fatalf("%d refreshes of a fresh token", n)
	}
	e.clock.Advance(time.Hour) // expired by the clock
	e.mustSearch("a")
	e.spotify.ExpireAccess() // expired early
	e.mustSearch("b")
	if n := e.spotify.Refreshes(); n != 2 {
		t.Fatalf("%d refreshes, want 2", n)
	}
	if want := e.clock.Now().Add(180*24*time.Hour - time.Hour); !e.c.Status().ReconnectBy.Equal(want) {
		t.Fatal("refreshing seemed to extend the login")
	}

	// Concurrent searches share one refresh: the old token works only once.
	e.clock.Advance(time.Hour)
	var wg sync.WaitGroup
	for i := range 8 {
		wg.Go(func() {
			if _, err := e.search(strings.Repeat("c", i+1)); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	if n := e.spotify.Refreshes(); n != 3 {
		t.Fatalf("%d refreshes, want 3", n)
	}
}

func TestRevokedLoginIsForgotten(t *testing.T) {
	e := newEnv(t)
	e.connect()
	e.spotify.Revoke()
	if _, err := e.search("x"); !errors.Is(err, ErrNotConnected) {
		t.Fatal(err)
	}
	if e.c.Status().Connected || e.vault.data != nil {
		t.Fatal("kept a dead login")
	}
}

func TestOutageKeepsTheLogin(t *testing.T) {
	e := newEnv(t)
	e.connect()
	e.clock.Advance(time.Hour)
	status := http.StatusServiceUnavailable
	e.spotify.Token = func(w http.ResponseWriter, _ *http.Request) bool {
		if status == 0 {
			return false
		}
		w.WriteHeader(status)
		_, _ = w.Write([]byte(`{"error":"invalid_client"}`))
		return true
	}
	for _, status = range []int{503, 400, 302} {
		if _, err := e.search("x"); !errors.Is(err, ErrUnavailable) {
			t.Fatalf("%d: %v", status, err)
		}
	}
	status = 0
	e.mustSearch("x")
}

func TestRetryAfterIsRespected(t *testing.T) {
	e := newEnv(t)
	e.connect()
	e.spotify.Override = func(w http.ResponseWriter, _ *http.Request) bool {
		w.Header().Set("Retry-After", "30")
		w.WriteHeader(http.StatusTooManyRequests)
		return true
	}
	var busy *BusyError
	for range 3 {
		if _, err := e.search("x"); !errors.As(err, &busy) || busy.After != 30*time.Second {
			t.Fatalf("%v", err)
		}
	}
	if n := len(e.spotify.Searches()); n != 1 {
		t.Fatalf("asked %d times during the pause", n)
	}
	e.spotify.Override = nil
	e.clock.Advance(30 * time.Second)
	e.mustSearch("x")
}

func TestSearchResultsAndCache(t *testing.T) {
	e := newEnv(t)
	e.connect()
	r := e.mustSearch("ansel & co")
	if r.Best == nil || r.Best.URI != "spotify:album:best" || r.Best.Covers[1].Size != "small" || r.Pick() != r.Best {
		t.Fatalf("best = %+v", r.Best)
	}
	if len(r.Items) != 2 { // the null playlist is skipped
		t.Fatalf("items = %+v", r.Items)
	}
	tr, pl := r.Items[0], r.Items[1]
	if tr.AlbumName != "X" || tr.Covers[0].Size != "default" || !tr.Explicit || tr.Creators[0].Name != "Ansel Roe" ||
		pl.Creators[0].Name != "Juno" || pl.EntityType != "playlist" {
		t.Fatalf("items = %+v", r.Items)
	}

	q := e.spotify.Searches()[0]
	if q.Get("q") != "ansel & co" || q.Get("type") != "track,album,playlist" || q.Get("limit") != "5" || q.Get("best_match") != "true" {
		t.Fatalf("query = %v", q)
	}
	e.mustSearch("ansel & co")
	if n := len(e.spotify.Searches()); n != 1 {
		t.Fatal("not cached")
	}
	e.clock.Advance(cacheTTL)
	e.mustSearch("ansel & co")
	if n := len(e.spotify.Searches()); n != 2 {
		t.Fatal("cached for too long")
	}

	if err := e.c.Disconnect(t.Context()); err != nil || e.vault.data != nil {
		t.Fatalf("disconnect: %v", err)
	}
	if _, err := e.search("ansel & co"); !errors.Is(err, ErrNotConnected) {
		t.Fatalf("cache outlived the login: %v", err)
	}
}

func TestBadResponses(t *testing.T) {
	e := newEnv(t)
	e.connect()
	for i, body := range []string{"", "<html>", `{"tracks":[]}`, strings.Repeat(" ", maxResponse+1)} {
		e.spotify.Override = func(w http.ResponseWriter, _ *http.Request) bool {
			_, _ = w.Write([]byte(body))
			return true
		}
		if _, err := e.search(strings.Repeat("x", i+1)); !errors.Is(err, ErrUnavailable) {
			t.Errorf("case %d: %v", i, err)
		}
	}
}

// Errors end up in the log, so they must not say what was searched for.
func TestErrorsDontLeak(t *testing.T) {
	e := newEnv(t)
	e.connect()
	e.c.cfg.APIURL = "http://127.0.0.1:1"
	if _, err := e.search("private-query"); !errors.Is(err, ErrUnavailable) ||
		strings.Contains(err.Error(), "private-query") || strings.Contains(err.Error(), "access-") {
		t.Fatalf("%v", err)
	}
	e.c.cfg.AccountsURL = "http://127.0.0.1:1"
	e.clock.Advance(time.Hour)
	if _, err := e.search("x"); err == nil || strings.Contains(err.Error(), "refresh-") {
		t.Fatalf("%v", err)
	}
}

func TestNotConfigured(t *testing.T) {
	c, err := New(t.Context(), Config{})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := c.StartLogin(); !errors.Is(err, ErrNotConfigured) {
		t.Fatal(err)
	}
	if _, err := c.Search(t.Context(), "x", Types, 1); !errors.Is(err, ErrNotConfigured) {
		t.Fatal(err)
	}
	if err := c.FinishLogin(t.Context(), "", ""); !errors.Is(err, ErrBadState) {
		t.Fatal(err)
	}
}
