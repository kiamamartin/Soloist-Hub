package logger

import (
	"context"
	"errors"
	"log/slog"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"soloist-hub/internal/bus"
	"soloist-hub/internal/clock"
	"soloist-hub/internal/store"
)

// memStore is an in-memory Store. Tests read it only while Run is idle or
// stopped (synctest.Wait), so it needs no lock.
type memStore struct {
	plays []store.Play
	open  []byte
	fail  atomic.Bool
}

func (m *memStore) RecordPlay(_ context.Context, p store.Play) error {
	if m.fail.Load() {
		return errors.New("disk full")
	}
	m.plays = append(m.plays, p)
	return nil
}
func (m *memStore) SaveOpenPlay(_ context.Context, data []byte) error { m.open = data; return nil }
func (m *memStore) LoadOpenPlay(context.Context) ([]byte, error)      { return m.open, nil }

// hub runs a Logger against m; stop cancels it and waits for Run to return.
func hub(t *testing.T, m *memStore, clk clock.Clock) (send func(bus.Event), stop func()) {
	t.Helper()
	b := bus.New()
	l := New(b, m, clk, slog.New(slog.DiscardHandler))
	ctx, cancel := context.WithCancel(t.Context())
	go func() { _ = l.Run(ctx) }()
	send = func(ev bus.Event) {
		t.Helper()
		ev.At = clk.Now()
		if ev.Playback != nil {
			ev.Playback.Position.TimestampMS = ev.At.UnixMilli()
		}
		if err := b.Publish(ctx, ev); err != nil {
			t.Fatal(err)
		}
		synctest.Wait()
	}
	return send, func() { cancel(); synctest.Wait() }
}

func TestRestartResumesSamePlay(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		m := &memStore{}
		send, stop := hub(t, m, clock.Real{})
		send(playing("a", 0))
		time.Sleep(20 * time.Second)
		stop()
		if len(m.plays) != 0 || m.open == nil {
			t.Fatalf("after stop: plays=%v open=%s", m.plays, m.open)
		}

		time.Sleep(5 * time.Second)
		send, stop = hub(t, m, clock.Real{})
		send(playing("a", 25))
		time.Sleep(15 * time.Second)
		send(playing("b", 0))
		stop()
		if len(m.plays) != 1 || m.plays[0].ListenedMS != 40_000 || !m.plays[0].Counted {
			t.Fatalf("plays = %+v, want one of 40 s", m.plays)
		}
	})
}

func TestFailedSaveIsRetried(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		m := &memStore{}
		m.fail.Store(true)
		send, stop := hub(t, m, clock.Real{})
		send(playing("a", 0))
		time.Sleep(40 * time.Second)
		send(playing("b", 0))
		m.fail.Store(false)
		time.Sleep(checkpointEvery)
		synctest.Wait()
		if len(m.plays) != 1 || m.plays[0].Track.URI != "a" {
			t.Fatalf("plays = %+v", m.plays)
		}
		stop()
	})
}

// skewClock adds an offset to simulate wall time passing during sleep.
type skewClock struct{ skew time.Duration }

func (c *skewClock) Now() time.Time { return time.Now().Add(c.skew) }

func TestSystemSleepIsNotListening(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		m, clk := &memStore{}, &skewClock{}
		send, stop := hub(t, m, clk)
		send(playing("a", 0))
		time.Sleep(10 * time.Second)
		send(playing("a", 10))
		clk.skew = 8 * time.Hour
		send(paused("a", 10))
		send(playing("b", 0))
		stop()
		if len(m.plays) != 1 || m.plays[0].ListenedMS != 10_000 {
			t.Fatalf("plays = %+v, want one of 10 s", m.plays)
		}
	})
}

func TestCorruptOpenPlayIsIgnored(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		m := &memStore{open: []byte("{not json")}
		send, stop := hub(t, m, clock.Real{})
		send(playing("a", 0))
		time.Sleep(31 * time.Second)
		send(playing("b", 0))
		stop()
		if len(m.plays) != 1 {
			t.Fatalf("plays = %+v", m.plays)
		}
	})
}
