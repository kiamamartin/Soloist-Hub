// Package audit writes the append-only audit log. Entries never contain
// credentials. See docs/security.md §8.
package audit

import (
	"context"
	"log/slog"
	"sync"
	"time"

	"soloist-hub/internal/clock"
	"soloist-hub/internal/logx"
	"soloist-hub/internal/store"
)

// Retention is how long entries are kept.
const Retention = 90 * 24 * time.Hour

const maxSeen = 4096

// Log writes audit entries. Safe for concurrent use.
type Log struct {
	store *store.Store
	clock clock.Clock
	log   *slog.Logger

	mu   sync.Mutex
	seen map[store.AuditEntry]time.Time
}

// New returns a Log.
func New(st *store.Store, clk clock.Clock, log *slog.Logger) *Log {
	return &Log{store: st, clock: clk, log: log, seen: make(map[store.AuditEntry]time.Time)}
}

// Write records e. With every > 0, an identical entry is written at most once
// per that period, so polling or a flood of refusals can't fill the disk.
func (l *Log) Write(ctx context.Context, e store.AuditEntry, every time.Duration) {
	now := l.clock.Now()
	if every > 0 && l.repeated(e, now, every) {
		return
	}
	e.At = now
	e.Target, e.ArgsJSON = logx.Redact(e.Target), logx.Redact(e.ArgsJSON)
	// The action already happened: record it even if the client has gone.
	if err := l.store.AppendAudit(context.WithoutCancel(ctx), e); err != nil {
		l.log.Error("audit: write failed", "action", e.Action, "result", e.Result, "err", logx.RedactValue(err))
	}
}

func (l *Log) repeated(e store.AuditEntry, now time.Time, every time.Duration) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	if until, ok := l.seen[e]; ok && now.Before(until) {
		return true
	}
	if len(l.seen) >= maxSeen {
		for k, until := range l.seen {
			if !now.Before(until) {
				delete(l.seen, k)
			}
		}
	}
	if len(l.seen) >= maxSeen {
		return true
	}
	l.seen[e] = now.Add(every)
	return false
}
