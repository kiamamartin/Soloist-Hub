package auth

import (
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"soloist-hub/internal/clock"
	"soloist-hub/internal/store"
)

func newService(t *testing.T) (*Service, *clock.Fake) {
	t.Helper()
	st, err := store.Open(t.Context(), filepath.Join(t.TempDir(), "hub.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	clk := clock.NewFake(time.UnixMilli(1_700_000_000_000))
	return New(st, clk), clk
}

func TestParseScopes(t *testing.T) {
	got, err := ParseScopes("volume, read,read control")
	if err != nil || strings.Join(got, " ") != "control read volume" {
		t.Fatalf("got %v, %v", got, err)
	}
	for _, bad := range []string{"", ",", "Read", "root", "read;admin"} {
		if _, err := ParseScopes(bad); err == nil {
			t.Errorf("ParseScopes(%q) succeeded", bad)
		}
	}
}

func TestTokenExpiry(t *testing.T) {
	s, clk := newService(t)
	tok, secret, err := s.CreateToken(t.Context(), "phone", "read", time.Hour)
	if err != nil || !strings.HasPrefix(secret, "shub_") || len(secret) != 48 {
		t.Fatalf("%+v, secret length %d, %v", tok, len(secret), err)
	}
	if id, err := s.Bearer(t.Context(), secret); err != nil || !id.Has(ScopeRead) || id.Has(ScopeControl) {
		t.Fatalf("id = %+v, %v", id, err)
	}
	clk.Advance(time.Hour)
	if _, err := s.Bearer(t.Context(), secret); !errors.Is(err, ErrInvalid) {
		t.Fatalf("expired token: %v", err)
	}
}

func TestSessionIdleAndAbsoluteExpiry(t *testing.T) {
	s, clk := newService(t)
	_, token, err := s.CreateToken(t.Context(), "phone", "read", 0)
	if err != nil {
		t.Fatal(err)
	}
	login := func() string {
		secret, _, err := s.Login(t.Context(), token, strings.Repeat("u", 999), "127.0.0.1")
		if err != nil {
			t.Fatal(err)
		}
		return secret
	}
	idle := login()
	clk.Advance(SessionIdle)
	if _, err := s.Session(t.Context(), idle); !errors.Is(err, ErrInvalid) {
		t.Fatalf("idle session: %v", err)
	}

	used := login()
	for left := SessionMax; left > time.Hour; left -= time.Hour {
		clk.Advance(time.Hour)
		if _, err := s.Session(t.Context(), used); err != nil {
			t.Fatalf("with %v left: %v", left, err)
		}
	}
	clk.Advance(time.Hour)
	if _, err := s.Session(t.Context(), used); !errors.Is(err, ErrInvalid) {
		t.Fatalf("session outlived its maximum: %v", err)
	}
}

func TestCSRFIsBoundToTheSession(t *testing.T) {
	if !CheckCSRF("a", CSRFToken("a")) || CheckCSRF("b", CSRFToken("a")) || CheckCSRF("a", "") {
		t.Fatal("CSRF check is wrong")
	}
}

func TestPairingAlphabet(t *testing.T) {
	if len(codeAlphabet) != 32 || strings.ContainsAny(codeAlphabet, "01IO") {
		t.Fatalf("alphabet %q", codeAlphabet)
	}
}
