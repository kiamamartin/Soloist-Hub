package bus

import (
	"context"
	"errors"
	"testing"
	"time"
)

func recv(t *testing.T, sub *Subscription) Event {
	t.Helper()
	select {
	case ev := <-sub.C:
		return ev
	case <-time.After(2 * time.Second):
		t.Fatal("timeout waiting for event")
		return Event{}
	}
}

func TestPublishSubscribe(t *testing.T) {
	b := New()
	sub := b.Subscribe(SubscribeOptions{Buffer: 8})
	defer b.Unsubscribe(sub)
	if err := b.Publish(context.Background(), Event{Kind: KindVolumeChanged, Volume: 42}); err != nil {
		t.Fatal(err)
	}
	ev := recv(t, sub)
	if ev.Kind != KindVolumeChanged || ev.Volume != 42 {
		t.Fatalf("got %+v", ev)
	}
}

func TestDropWhenFullCounts(t *testing.T) {
	b := New()
	sub := b.Subscribe(SubscribeOptions{Buffer: 1, OnFull: Drop})
	// Fill the buffer, then overflow twice without reading.
	for i := 0; i < 3; i++ {
		if err := b.Publish(context.Background(), Event{Kind: KindVolumeChanged, Volume: i}); err != nil {
			t.Fatal(err)
		}
	}
	if got := sub.Dropped(); got != 2 {
		t.Fatalf("Dropped() = %d, want 2", got)
	}
	if got := b.DroppedTotal(); got != 2 {
		t.Fatalf("DroppedTotal() = %d, want 2", got)
	}
	ev := recv(t, sub)
	if ev.Volume != 0 {
		t.Fatalf("first buffered event volume = %d, want 0", ev.Volume)
	}
}

func TestBlockWaitsForSpaceOrContext(t *testing.T) {
	b := New()
	sub := b.Subscribe(SubscribeOptions{Buffer: 1, OnFull: Block})
	ctx := context.Background()
	if err := b.Publish(ctx, Event{Kind: KindVolumeChanged, Volume: 1}); err != nil {
		t.Fatal(err)
	}
	// Buffer full: a cancelled context must fail, not block forever.
	cancelled, cancel := context.WithCancel(ctx)
	cancel()
	if err := b.Publish(cancelled, Event{Kind: KindVolumeChanged, Volume: 2}); !errors.Is(err, context.Canceled) {
		t.Fatalf("Publish with cancelled ctx = %v, want context.Canceled", err)
	}
	// After draining, publish succeeds.
	_ = recv(t, sub)
	if err := b.Publish(ctx, Event{Kind: KindVolumeChanged, Volume: 2}); err != nil {
		t.Fatal(err)
	}
	if ev := recv(t, sub); ev.Volume != 2 {
		t.Fatalf("volume = %d, want 2", ev.Volume)
	}
}

func TestUnsubscribeStopsDelivery(t *testing.T) {
	b := New()
	sub := b.Subscribe(SubscribeOptions{Buffer: 4})
	b.Unsubscribe(sub)
	if err := b.Publish(context.Background(), Event{Kind: KindVolumeChanged, Volume: 9}); err != nil {
		t.Fatal(err)
	}
	select {
	case ev := <-sub.C:
		t.Fatalf("unsubscribed subscriber received %+v", ev)
	case <-time.After(100 * time.Millisecond):
	}
}

func TestClose(t *testing.T) {
	b := New()
	_ = b.Subscribe(SubscribeOptions{Buffer: 1})
	b.Close()
	b.Close() // idempotent
	if err := b.Publish(context.Background(), Event{Kind: KindVolumeChanged}); !errors.Is(err, ErrClosed) {
		t.Fatalf("Publish after Close = %v, want ErrClosed", err)
	}
	// Subscribe after close yields a sub that receives nothing.
	sub := b.Subscribe(SubscribeOptions{Buffer: 1})
	select {
	case ev, ok := <-sub.C:
		if ok {
			t.Fatalf("closed-bus subscriber received %+v", ev)
		}
	default:
	}
}
