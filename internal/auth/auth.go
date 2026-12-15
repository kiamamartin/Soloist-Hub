// Package auth handles API tokens, dashboard sessions, pairing codes and the
// gateway's TLS certificates. See docs/security.md §4.
package auth

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode"

	"soloist-hub/internal/clock"
	"soloist-hub/internal/store"
)

// Scopes a token can hold. None implies another.
const (
	ScopeRead    = "read"
	ScopeControl = "control"
	ScopeVolume  = "volume"
	ScopeSearch  = "search"
	ScopeAdmin   = "admin"
)

var allScopes = []string{ScopeRead, ScopeControl, ScopeVolume, ScopeSearch, ScopeAdmin}

const (
	// SessionIdle ends a session nobody has used for this long.
	SessionIdle = 12 * time.Hour
	// SessionMax ends every session after this long.
	SessionMax = 7 * 24 * time.Hour
	// PairingTTL is how long a pairing code can be redeemed.
	PairingTTL = 5 * time.Minute

	tokenPrefix  = "shub_"
	maxNameLen   = 64
	maxUserAgent = 200
	codeLen      = 8
	// 32 symbols without the easily confused 0/O and 1/I.
	codeAlphabet = "23456789ABCDEFGHJKLMNPQRSTUVWXYZ"
)

// ErrInvalid means a credential is wrong, expired or revoked. It never says
// which.
var ErrInvalid = errors.New("auth: invalid credential")

// Identity is an authenticated caller.
type Identity struct {
	TokenID   int64
	SessionID int64 // 0 for bearer tokens
	Name      string
	Scopes    []string
}

// Has reports whether the identity holds scope.
func (id Identity) Has(scope string) bool { return slices.Contains(id.Scopes, scope) }

// Service issues and checks credentials.
type Service struct {
	store *store.Store
	clock clock.Clock
}

// New returns a Service.
func New(st *store.Store, clk clock.Clock) *Service { return &Service{store: st, clock: clk} }

// ParseScopes validates a comma- or space-separated list.
func ParseScopes(s string) ([]string, error) {
	fields := strings.FieldsFunc(s, func(r rune) bool { return r == ',' || r == ' ' })
	if len(fields) == 0 {
		return nil, errors.New("auth: at least one scope is required")
	}
	for _, f := range fields {
		if !slices.Contains(allScopes, f) {
			return nil, fmt.Errorf("auth: unknown scope %q (want %s)", f, strings.Join(allScopes, ", "))
		}
	}
	slices.Sort(fields)
	return slices.Compact(fields), nil
}

// CheckName reports whether name can label a token.
func CheckName(name string) error {
	if strings.TrimSpace(name) == "" || len(name) > maxNameLen || strings.ContainsFunc(name, unicode.IsControl) {
		return fmt.Errorf("auth: name must be 1 to %d printable characters", maxNameLen)
	}
	return nil
}

func randomSecret() string {
	b := make([]byte, 32)
	_, _ = rand.Read(b) // never fails (crypto/rand)
	return base64.RawURLEncoding.EncodeToString(b)
}

func hash(secret string) []byte {
	h := sha256.Sum256([]byte(secret))
	return h[:]
}

// CreateToken returns a new token and its secret, which is shown only once.
// A ttl of 0 means it never expires.
func (s *Service) CreateToken(ctx context.Context, name, scopes string, ttl time.Duration) (store.Token, string, error) {
	if err := CheckName(name); err != nil {
		return store.Token{}, "", err
	}
	list, err := ParseScopes(scopes)
	if err != nil {
		return store.Token{}, "", err
	}
	if ttl < 0 {
		return store.Token{}, "", errors.New("auth: expiry must not be negative")
	}
	t := store.Token{Name: name, Scopes: strings.Join(list, " "), CreatedAt: s.clock.Now()}
	if ttl > 0 {
		t.ExpiresAt = t.CreatedAt.Add(ttl)
	}
	secret := tokenPrefix + randomSecret()
	t, err = s.store.CreateToken(ctx, t, hash(secret))
	return t, secret, err
}

// CreatePairingCode returns a short single-use code for a new session.
func (s *Service) CreatePairingCode(ctx context.Context, name, scopes string) (string, time.Time, error) {
	if err := CheckName(name); err != nil {
		return "", time.Time{}, err
	}
	list, err := ParseScopes(scopes)
	if err != nil {
		return "", time.Time{}, err
	}
	b := make([]byte, codeLen)
	_, _ = rand.Read(b)
	for i := range b {
		b[i] = codeAlphabet[int(b[i])%len(codeAlphabet)] // 256 % 32 == 0: no bias
	}
	code, expires := string(b), s.clock.Now().Add(PairingTTL)
	if err := s.store.CreatePairingCode(ctx, hash(code), name, strings.Join(list, " "), expires); err != nil {
		return "", time.Time{}, err
	}
	return code[:codeLen/2] + "-" + code[codeLen/2:], expires, nil
}

func invalid(err error) error {
	if errors.Is(err, store.ErrNotFound) {
		return ErrInvalid
	}
	return err
}

func tokenIdentity(t store.Token) Identity {
	return Identity{TokenID: t.ID, Name: t.Name, Scopes: strings.Fields(t.Scopes)}
}

// Bearer authenticates an API token. The lookup is by hash of a 256-bit
// secret, so its timing reveals nothing useful.
func (s *Service) Bearer(ctx context.Context, secret string) (Identity, error) {
	if !strings.HasPrefix(secret, tokenPrefix) {
		return Identity{}, ErrInvalid
	}
	now := s.clock.Now()
	t, err := s.store.TokenByHash(ctx, hash(secret), now)
	if err != nil {
		return Identity{}, invalid(err)
	}
	return tokenIdentity(t), s.store.TouchToken(ctx, t.ID, now)
}

// Session authenticates a session cookie.
func (s *Service) Session(ctx context.Context, secret string) (Identity, error) {
	now := s.clock.Now()
	se, err := s.store.SessionByHash(ctx, hash(secret), now, SessionIdle)
	if err != nil {
		return Identity{}, invalid(err)
	}
	id := tokenIdentity(se.Token)
	id.SessionID = se.ID
	return id, errors.Join(s.store.TouchSession(ctx, se.ID, now), s.store.TouchToken(ctx, se.Token.ID, now))
}

// Login exchanges an API token or a pairing code for a session and returns
// the session secret.
func (s *Service) Login(ctx context.Context, credential, userAgent, ip string) (string, Identity, error) {
	now := s.clock.Now()
	var t store.Token
	var err error
	if strings.HasPrefix(credential, tokenPrefix) {
		t, err = s.store.TokenByHash(ctx, hash(credential), now)
	} else {
		code := strings.ToUpper(strings.NewReplacer("-", "", " ", "").Replace(credential))
		// The paired token's own secret is discarded: it exists so the
		// session has scopes and can be revoked like any other.
		t, err = s.store.RedeemPairingCode(ctx, hash(code), hash(randomSecret()), now, now.Add(SessionMax))
	}
	if err != nil {
		return "", Identity{}, invalid(err)
	}
	secret := randomSecret()
	id := tokenIdentity(t)
	id.SessionID, err = s.store.CreateSession(ctx, store.Session{
		Token: t, CreatedAt: now, LastSeenAt: now, ExpiresAt: now.Add(SessionMax),
		UserAgent: userAgent[:min(len(userAgent), maxUserAgent)], IP: ip,
	}, hash(secret))
	return secret, id, err
}

// CSRFToken derives the session's CSRF token. Deriving it lets a reloaded page
// ask for it again without the server storing it.
func CSRFToken(sessionSecret string) string {
	m := hmac.New(sha256.New, []byte(sessionSecret))
	m.Write([]byte("csrf"))
	return base64.RawURLEncoding.EncodeToString(m.Sum(nil))
}

// CheckCSRF compares in constant time.
func CheckCSRF(sessionSecret, got string) bool {
	return hmac.Equal([]byte(CSRFToken(sessionSecret)), []byte(got))
}
