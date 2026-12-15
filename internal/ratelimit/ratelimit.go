// Package ratelimit provides keyed token buckets and the lockout applied to
// failed logins. See docs/security.md §4.
package ratelimit

import (
	"sync"
	"time"

	"soloist-hub/internal/clock"
)

// maxKeys bounds memory; past it, idle entries are dropped first.
const maxKeys = 4096

type bucket struct {
	tokens float64
	at     time.Time
}

// Limiter is a set of token buckets sharing one rate. Safe for concurrent use.
type Limiter struct {
	clock clock.Clock
	every time.Duration // time to earn one token
	burst int

	mu      sync.Mutex
	buckets map[string]bucket
}

// New allows perMinute events a minute per key, with bursts up to burst.
func New(clk clock.Clock, perMinute, burst int) *Limiter {
	return &Limiter{
		clock: clk, every: time.Minute / time.Duration(perMinute), burst: burst,
		buckets: make(map[string]bucket),
	}
}

// Allow spends one token for key. When there is none it reports how long until
// there is.
func (l *Limiter) Allow(key string) (ok bool, retryAfter time.Duration) {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.clock.Now()
	b, seen := l.buckets[key]
	if !seen {
		if len(l.buckets) >= maxKeys {
			l.dropFull(now)
		}
		if len(l.buckets) >= maxKeys {
			return false, time.Minute
		}
		b = bucket{tokens: float64(l.burst), at: now}
	}
	b.tokens = min(float64(l.burst), b.tokens+float64(now.Sub(b.at))/float64(l.every))
	b.at = now
	if ok = b.tokens >= 1; ok {
		b.tokens--
	} else {
		retryAfter = time.Duration((1 - b.tokens) * float64(l.every))
	}
	l.buckets[key] = b
	return ok, retryAfter
}

// dropFull forgets buckets that have refilled; they behave like new ones.
func (l *Limiter) dropFull(now time.Time) {
	full := l.every * time.Duration(l.burst)
	for k, b := range l.buckets {
		if now.Sub(b.at) >= full {
			delete(l.buckets, k)
		}
	}
}

const (
	lockoutFailures = 5
	lockoutWindow   = time.Minute
	lockoutMax      = time.Hour
	lockoutForget   = 2 * lockoutMax
)

type failures struct {
	count   int
	strikes int
	first   time.Time // start of the current window
	last    time.Time
	until   time.Time
}

// Lockout blocks a key after 5 failures in a minute, for 1 minute at first and
// twice as long each time after that, up to an hour.
type Lockout struct {
	clock clock.Clock
	mu    sync.Mutex
	keys  map[string]failures
}

// NewLockout returns an empty Lockout.
func NewLockout(clk clock.Clock) *Lockout {
	return &Lockout{clock: clk, keys: make(map[string]failures)}
}

// Blocked returns how long key stays blocked, or 0.
func (l *Lockout) Blocked(key string) time.Duration {
	l.mu.Lock()
	defer l.mu.Unlock()
	return max(0, l.keys[key].until.Sub(l.clock.Now()))
}

// Fail records a failed attempt.
func (l *Lockout) Fail(key string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.clock.Now()
	if len(l.keys) >= maxKeys {
		for k, f := range l.keys {
			if now.Sub(f.last) > lockoutWindow && now.After(f.until) {
				delete(l.keys, k)
			}
		}
	}
	f := l.keys[key]
	if now.Sub(f.last) > lockoutForget {
		f = failures{}
	}
	if now.Sub(f.first) > lockoutWindow {
		f.first, f.count = now, 0
	}
	f.count++
	f.last = now
	if f.count >= lockoutFailures {
		f.until = now.Add(min(lockoutMax, time.Minute<<min(f.strikes, 10)))
		f.strikes++
		f.count = 0
	}
	l.keys[key] = f
}
