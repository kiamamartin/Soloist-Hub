// Package logger is the listening-history sessioniser turning the event
// stream into plays/skips persisted via store. See docs/architecture.md §3.4.
package logger

import (
	"context"
	"encoding/json"
	"log/slog"
	"time"

	"soloist-hub/internal/bus"
	"soloist-hub/internal/clock"
	"soloist-hub/internal/logx"
	"soloist-hub/internal/store"
)

const (
	busBuffer       = 1024
	checkpointEvery = 30 * time.Second
	// Checkpoints run every 30 s, so a longer silence means the machine
	// slept; that time must not count as listening.
	sleepGap = 3 * checkpointEvery
	// saveTimeout bounds the final checkpoint during shutdown.
	saveTimeout = 5 * time.Second
)

// Store is what the logger needs from internal/store.
type Store interface {
	RecordPlay(ctx context.Context, p store.Play) error
	SaveOpenPlay(ctx context.Context, data []byte) error
	LoadOpenPlay(ctx context.Context) ([]byte, error)
}

// Logger records plays. Its Run goroutine owns all of its state.
type Logger struct {
	store Store
	clock clock.Clock
	log   *slog.Logger
	sub   *bus.Subscription

	ses        sessioniser
	pending    []store.Play // finished plays not saved yet
	lastActive time.Time
}

// New subscribes to b at once, so events published before Run are kept. The
// subscription blocks rather than drops: history must not have holes.
func New(b *bus.Bus, st Store, clk clock.Clock, log *slog.Logger) *Logger {
	return &Logger{
		store: st, clock: clk, log: log,
		sub: b.Subscribe(bus.SubscribeOptions{Buffer: busBuffer, OnFull: bus.Block}),
	}
}

// Run records plays until ctx is cancelled, then saves the play in progress.
func (l *Logger) Run(ctx context.Context) error {
	l.resume(ctx)
	l.lastActive = l.now()
	ticker := time.NewTicker(checkpointEvery)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			l.detectSleep()
			final, cancel := context.WithTimeout(context.WithoutCancel(ctx), saveTimeout)
			defer cancel()
			l.checkpoint(final)
			return ctx.Err()
		case ev := <-l.sub.C:
			l.detectSleep()
			if p, ok := l.ses.apply(ev); ok {
				l.pending = append(l.pending, p)
			}
			if ev.Playback != nil || ev.Kind == bus.KindUpstreamDown {
				l.checkpoint(ctx)
			}
		case <-ticker.C:
			l.detectSleep()
			if len(l.pending) > 0 || (l.ses.open != nil && l.ses.open.Speed > 0 && !l.ses.open.Lost) {
				l.checkpoint(ctx)
			}
		}
	}
}

// now strips the monotonic reading, which stands still during system sleep.
func (l *Logger) now() time.Time { return l.clock.Now().Round(0) }

func (l *Logger) detectSleep() {
	now := l.now()
	if now.Sub(l.lastActive) > sleepGap {
		l.ses.interrupt(l.lastActive)
	}
	l.lastActive = now
}

// resume loads the play a previous run left open. The next playback state
// either continues or finishes it.
func (l *Logger) resume(ctx context.Context) {
	data, err := l.store.LoadOpenPlay(ctx)
	if err != nil {
		l.log.Error("logger: load open play", "err", logx.RedactValue(err))
		return
	}
	if data == nil {
		return
	}
	var o openPlay
	if err := json.Unmarshal(data, &o); err != nil {
		l.log.Error("logger: decode open play", "err", logx.RedactValue(err))
		return
	}
	o.Lost = true
	l.ses.open = &o
}

// checkpoint saves finished plays, then the open one. A failed play stays
// pending and is retried; the store ignores duplicates.
func (l *Logger) checkpoint(ctx context.Context) {
	for len(l.pending) > 0 {
		if err := l.store.RecordPlay(ctx, l.pending[0]); err != nil {
			l.log.Error("logger: save play; will retry", "err", logx.RedactValue(err))
			break
		}
		l.pending = l.pending[1:]
	}
	var data []byte
	if o := l.ses.open; o != nil {
		o.advance(l.now())
		var err error
		if data, err = json.Marshal(o); err != nil {
			l.log.Error("logger: encode open play", "err", logx.RedactValue(err))
			return
		}
	}
	if err := l.store.SaveOpenPlay(ctx, data); err != nil {
		l.log.Error("logger: save open play", "err", logx.RedactValue(err))
	}
}
