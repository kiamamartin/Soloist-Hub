// Package webapi is the Spotify Web API client: one login (Authorization Code
// with PKCE) and search. Soloist can't search, so the hub does it here.
// See docs/architecture.md §3.7.
package webapi

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"soloist-hub/internal/clock"
)

const (
	pendingTTL = 10 * time.Minute
	// loginLifetime is how long Spotify honours a login; refreshing doesn't
	// extend it, so the person has to connect again.
	loginLifetime  = 180 * 24 * time.Hour
	requestTimeout = 5 * time.Second
	maxResponse    = 2 << 20
	maxRetryAfter  = 24 * time.Hour
)

var (
	// ErrNotConfigured means the hub has no Spotify client ID.
	ErrNotConfigured = errors.New("webapi: no client ID")
	// ErrNotConnected means nobody has logged in, or the login has ended.
	ErrNotConnected = errors.New("webapi: not connected")
	// ErrBadState means a callback doesn't belong to a login started here.
	ErrBadState = errors.New("webapi: unknown or expired login")
	// ErrDenied means the person declined, or Spotify refused the login.
	ErrDenied = errors.New("webapi: login refused")
	// ErrUnavailable means Spotify didn't give a usable answer.
	ErrUnavailable = errors.New("webapi: Spotify unavailable")
)

// BusyError means Spotify asked for a pause.
type BusyError struct{ After time.Duration }

func (e *BusyError) Error() string { return "webapi: rate limited by Spotify" }

// Vault stores the encrypted login.
type Vault interface {
	LoadSpotifyLogin(ctx context.Context) ([]byte, error)
	SaveSpotifyLogin(ctx context.Context, data []byte) error
}

// Config wires a Client.
type Config struct {
	ClientID    string // empty disables the client
	RedirectURI string
	KeyFile     string // encrypts the stored login; created when first needed
	Vault       Vault
	Clock       clock.Clock

	AccountsURL, APIURL string // tests only; empty means Spotify
}

// login is what is stored, encrypted.
type login struct {
	ClientID     string    `json:"client_id"`
	RefreshToken string    `json:"refresh_token"`
	ConnectedAt  time.Time `json:"connected_at"`
}

type pending struct {
	state, verifier string
	expires         time.Time
}

// Client talks to Spotify on behalf of the one connected account. Safe for
// concurrent use.
type Client struct {
	cfg  Config
	http *http.Client

	// tokens serialises everything that changes the login, because Spotify
	// replaces the refresh token when it is used. Taken before mu.
	tokens sync.Mutex

	mu            sync.Mutex
	pending       *pending
	login         *login
	access        string
	accessExpires time.Time
	blockedUntil  time.Time
	cache         map[string]cached
}

// New returns a Client with the stored login, if there is one. With an error
// the Client still works, but somebody has to connect it again.
func New(ctx context.Context, cfg Config) (*Client, error) {
	if cfg.AccountsURL == "" {
		cfg.AccountsURL = "https://accounts.spotify.com"
	}
	if cfg.APIURL == "" {
		cfg.APIURL = "https://api.spotify.com"
	}
	c := &Client{cfg: cfg, cache: make(map[string]cached), http: &http.Client{
		Timeout: requestTimeout,
		// The credentials are for these hosts only.
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}}
	if cfg.ClientID == "" {
		return c, nil
	}
	sealed, err := cfg.Vault.LoadSpotifyLogin(ctx)
	if err != nil || sealed == nil {
		return c, err
	}
	plain, err := open(cfg.KeyFile, sealed)
	if err != nil {
		return c, err
	}
	var l login
	if err := json.Unmarshal(plain, &l); err != nil {
		return c, errors.New("webapi: stored login is damaged")
	}
	if l.ClientID == cfg.ClientID { // a login belongs to the app that made it
		c.login = &l
	}
	return c, nil
}

// Status is what the dashboard shows.
type Status struct {
	Configured  bool
	Connected   bool
	ReconnectBy time.Time // zero unless connected
}

// Status never waits for the network.
func (c *Client) Status() Status {
	c.mu.Lock()
	defer c.mu.Unlock()
	s := Status{Configured: c.cfg.ClientID != "", Connected: c.login != nil}
	if c.login != nil {
		s.ReconnectBy = c.login.ConnectedAt.Add(loginLifetime)
	}
	return s
}

// StartLogin returns the Spotify page to send the browser to. It replaces an
// unfinished login. No scopes are requested: search needs none.
func (c *Client) StartLogin() (string, error) {
	if c.cfg.ClientID == "" {
		return "", ErrNotConfigured
	}
	p := &pending{state: secret(), verifier: secret(), expires: c.cfg.Clock.Now().Add(pendingTTL)}
	c.mu.Lock()
	c.pending = p
	c.mu.Unlock()
	challenge := sha256.Sum256([]byte(p.verifier))
	return c.cfg.AccountsURL + "/authorize?" + url.Values{
		"client_id":             {c.cfg.ClientID},
		"response_type":         {"code"},
		"redirect_uri":          {c.cfg.RedirectURI},
		"state":                 {p.state},
		"code_challenge_method": {"S256"},
		"code_challenge":        {base64.RawURLEncoding.EncodeToString(challenge[:])},
	}.Encode(), nil
}

func secret() string {
	b := make([]byte, 32)
	_, _ = rand.Read(b) // never fails
	return base64.RawURLEncoding.EncodeToString(b)
}

// FinishLogin handles the redirect back from Spotify. Each state works once.
func (c *Client) FinishLogin(ctx context.Context, state, code string) error {
	c.mu.Lock()
	p := c.pending
	if p == nil || subtle.ConstantTimeCompare([]byte(p.state), []byte(state)) != 1 {
		c.mu.Unlock()
		return ErrBadState
	}
	c.pending = nil
	c.mu.Unlock()
	if !c.cfg.Clock.Now().Before(p.expires) {
		return ErrBadState
	}
	if code == "" {
		return ErrDenied
	}

	c.tokens.Lock()
	defer c.tokens.Unlock()
	resp, err := c.requestToken(ctx, url.Values{
		"grant_type": {"authorization_code"}, "code": {code},
		"redirect_uri": {c.cfg.RedirectURI}, "code_verifier": {p.verifier},
	})
	if errors.Is(err, errInvalidGrant) || (err == nil && resp.RefreshToken == "") {
		return ErrDenied
	}
	if err != nil {
		return err
	}
	return c.keep(ctx, resp, c.cfg.Clock.Now())
}

// Disconnect forgets the login. Removing the app's access is up to the person,
// on spotify.com: the Web API offers no way to revoke a token.
func (c *Client) Disconnect(ctx context.Context) error {
	c.tokens.Lock()
	defer c.tokens.Unlock()
	return c.forget(ctx)
}

func (c *Client) forget(ctx context.Context) error {
	c.mu.Lock()
	c.login, c.access, c.pending = nil, "", nil
	clear(c.cache)
	c.mu.Unlock()
	return c.cfg.Vault.SaveSpotifyLogin(context.WithoutCancel(ctx), nil)
}

// keep stores new tokens. The login is only used once it is on disk, or a
// restart would come back with a refresh token Spotify no longer accepts.
func (c *Client) keep(ctx context.Context, resp tokenResponse, connectedAt time.Time) error {
	l := &login{ClientID: c.cfg.ClientID, RefreshToken: resp.RefreshToken, ConnectedAt: connectedAt}
	plain, err := json.Marshal(l) // #nosec G117 -- encrypted on the next line
	if err != nil {
		return fmt.Errorf("webapi: encode login: %w", err)
	}
	sealed, err := seal(c.cfg.KeyFile, plain)
	if err != nil {
		return err
	}
	if err := c.cfg.Vault.SaveSpotifyLogin(context.WithoutCancel(ctx), sealed); err != nil {
		return err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.login, c.access = l, resp.AccessToken
	c.accessExpires = c.cfg.Clock.Now().Add(time.Duration(resp.ExpiresIn) * time.Second)
	return nil
}

// accessToken returns a token that isn't stale, refreshing it if needed.
func (c *Client) accessToken(ctx context.Context, stale string) (string, error) {
	c.tokens.Lock()
	defer c.tokens.Unlock()
	c.mu.Lock()
	l, access, expires := c.login, c.access, c.accessExpires
	c.mu.Unlock()
	if l == nil {
		return "", ErrNotConnected
	}
	if access != "" && access != stale && c.cfg.Clock.Now().Add(time.Minute).Before(expires) {
		return access, nil
	}
	resp, err := c.requestToken(ctx, url.Values{"grant_type": {"refresh_token"}, "refresh_token": {l.RefreshToken}})
	if errors.Is(err, errInvalidGrant) {
		return "", errors.Join(ErrNotConnected, c.forget(ctx))
	}
	if err != nil {
		return "", err
	}
	if resp.RefreshToken == "" {
		resp.RefreshToken = l.RefreshToken
	}
	if err := c.keep(ctx, resp, l.ConnectedAt); err != nil {
		return "", err
	}
	return resp.AccessToken, nil
}

type tokenResponse struct {
	AccessToken  string `json:"access_token"`
	RefreshToken string `json:"refresh_token"`
	ExpiresIn    int    `json:"expires_in"`
}

var errInvalidGrant = errors.New("webapi: invalid grant")

func (c *Client) requestToken(ctx context.Context, form url.Values) (tokenResponse, error) {
	form.Set("client_id", c.cfg.ClientID)
	// A refresh that is abandoned halfway could lose the replacement token.
	req, err := http.NewRequestWithContext(context.WithoutCancel(ctx), http.MethodPost,
		c.cfg.AccountsURL+"/api/token", strings.NewReader(form.Encode()))
	if err != nil {
		return tokenResponse{}, ErrUnavailable
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	status, body, err := c.do(req)
	if err != nil {
		return tokenResponse{}, err
	}
	if status != http.StatusOK {
		var e struct {
			Error string `json:"error"`
		}
		_ = json.Unmarshal(body, &e)
		if status == http.StatusBadRequest && e.Error == "invalid_grant" {
			return tokenResponse{}, errInvalidGrant
		}
		return tokenResponse{}, fmt.Errorf("%w: token endpoint answered %d %.40q", ErrUnavailable, status, e.Error)
	}
	var out tokenResponse
	if err := json.Unmarshal(body, &out); err != nil || out.AccessToken == "" {
		return tokenResponse{}, fmt.Errorf("%w: unreadable token response", ErrUnavailable)
	}
	return out, nil
}

// do sends req unless Spotify asked for a pause. Errors never contain the URL
// or body, which hold credentials and what people search for.
func (c *Client) do(req *http.Request) (status int, body []byte, err error) {
	now := c.cfg.Clock.Now()
	c.mu.Lock()
	wait := c.blockedUntil.Sub(now)
	c.mu.Unlock()
	if wait > 0 {
		return 0, nil, &BusyError{After: wait}
	}
	resp, err := c.http.Do(req)
	if err != nil {
		var u *url.Error
		if errors.As(err, &u) {
			err = u.Err
		}
		return 0, nil, fmt.Errorf("%w: %w", ErrUnavailable, err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode == http.StatusTooManyRequests {
		seconds, _ := strconv.Atoi(resp.Header.Get("Retry-After"))
		wait := min(time.Duration(max(seconds, 1))*time.Second, maxRetryAfter)
		c.mu.Lock()
		c.blockedUntil = now.Add(wait)
		c.mu.Unlock()
		return 0, nil, &BusyError{After: wait}
	}
	body, err = io.ReadAll(io.LimitReader(resp.Body, maxResponse+1))
	if err != nil || len(body) > maxResponse {
		return 0, nil, fmt.Errorf("%w: unreadable response", ErrUnavailable)
	}
	return resp.StatusCode, body, nil
}
