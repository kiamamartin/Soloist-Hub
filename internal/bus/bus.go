// Package bus is the in-process typed pub/sub between upstream, state,
// logger and the API's SSE stream. Implemented in M1; see
// docs/architecture.md §3.2.
package bus

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"time"
)

// Kind identifies what an Event describes.
type Kind string

const (
	// KindUpstreamUp is published after a (re)connect and resync.
	KindUpstreamUp Kind = "upstream_up"
	// KindUpstreamDown is published when the Soloist connection drops.
	KindUpstreamDown Kind = "upstream_down"
	// KindAuthState carries the latest auth_state frame.
	KindAuthState Kind = "auth_state"
	// KindPlaybackState carries a full playback_state snapshot.
	KindPlaybackState Kind = "playback_state"
	// KindTrackChanged is published when the current item changes. This and
	// the other playback kinds below carry the full patched Playback.
	KindTrackChanged Kind = "track_changed"
	// KindDeviceChanged is published when the device name or active state changes.
	KindDeviceChanged Kind = "device_changed"
	// KindContextChanged is published when the playback context changes.
	KindContextChanged Kind = "context_changed"
	// KindOptionsChanged is published when playback options change.
	KindOptionsChanged Kind = "options_changed"
	// KindPlaybackChanged is published when the status changes (pause, …).
	KindPlaybackChanged Kind = "playback_changed"
	// KindPositionSync is published when the position anchor changes.
	KindPositionSync Kind = "position_sync"
	// KindQueueChanged carries a queue_changed frame.
	KindQueueChanged Kind = "queue_changed"
	// KindVolumeChanged carries a volume_changed frame.
	KindVolumeChanged Kind = "volume_changed"
	// KindCommandResult means a command was dispatched by Soloist, not
	// necessarily applied — confirm effects via state events.
	KindCommandResult Kind = "command_result"
	// KindError carries a Soloist error frame's message (free text).
	KindError Kind = "error"
)

// AuthState mirrors a Soloist auth_state frame.
type AuthState struct {
	LoggedIn   bool
	IsActive   bool
	DeviceName string
}

// Cover is one cover-art rendition.
type Cover struct {
	URL  string
	Size string
}

// Creator is one track creator (artist etc.).
type Creator struct {
	URI  string
	Name string
}

// Track is the flattened, hub-side view of a Soloist item.
type Track struct {
	URI        string
	EntityType string
	Name       string
	AlbumURI   string
	AlbumName  string
	Covers     []Cover
	Creators   []Creator
	DurationMS int64
	Explicit   bool
}

// Position is a Soloist position anchor: position_ms at timestamp_ms,
// advancing at speed (0 when paused, usually 1 while playing).
type Position struct {
	PositionMS  int64
	TimestampMS int64
	Speed       float64
}

// Options mirrors playback_state options.
type Options struct {
	Shuffle        bool
	Repeat         string
	PlaybackSpeed  float64
	ContextEnhance string
}

// Playback is the hub-side view of a playback_state frame.
type Playback struct {
	Status    string // "playing", "paused", …
	Item      *Track
	Context   *Track // context the item is playing from, may be nil
	Position  Position
	Volume    int
	IsActive  bool
	Options   Options
	Available []string // available_actions keys
}

// QueueEntry is one previous/upcoming queue item.
type QueueEntry struct {
	UID    string
	Source string // "context", "queue", "autoplay", …
	Item   *Track
}

// Queue mirrors a queue_changed frame.
type Queue struct {
	Previous []QueueEntry
	Upcoming []QueueEntry
}

// Event is a single typed bus message. Only the field(s) matching Kind are
// set. At is when the hub observed the event (its own clock).
type Event struct {
	Kind     Kind
	At       time.Time
	Auth     *AuthState
	Playback *Playback
	Queue    *Queue
	Volume   int
	Command  string
	Message  string
}

// OnFull decides what Publish does with a full subscriber buffer.
type OnFull int

const (
	// Drop discards the event for that subscriber and counts a drop.
	Drop OnFull = iota
	// Block makes Publish wait for space (used by the logger in M2, which
	// must never be dropped; it uses a large buffer and blocks as a last
	// resort).
	Block
)

// SubscribeOptions configures a Subscription.
type SubscribeOptions struct {
	Buffer int
	OnFull OnFull
}

// ErrClosed is returned by Publish on a closed Bus.
var ErrClosed = errors.New("bus: closed")

// Subscription is one subscriber's bounded event stream.
type Subscription struct {
	C       <-chan Event
	ch      chan Event
	done    chan struct{}
	onFull  OnFull
	once    sync.Once
	dropped atomic.Uint64
}

// signalDone idempotently stops future Publish sends to this subscriber.
// The data channel itself is never closed while publishers may hold a
// reference to it; consumers select on their own context alongside C.
func (s *Subscription) signalDone() {
	s.once.Do(func() { close(s.done) })
}

// Dropped reports how many events were dropped for this subscriber.
func (s *Subscription) Dropped() uint64 { return s.dropped.Load() }

// Bus is a typed pub/sub hub. Safe for concurrent use; the zero value is
// not usable — construct with New.
type Bus struct {
	mu     sync.RWMutex
	subs   map[*Subscription]struct{}
	closed bool
}

// New returns an open Bus.
func New() *Bus { return &Bus{subs: make(map[*Subscription]struct{})} }

// Subscribe registers a subscriber with the given buffer policy.
func (b *Bus) Subscribe(opts SubscribeOptions) *Subscription {
	if opts.Buffer < 1 {
		opts.Buffer = 1
	}
	ch := make(chan Event, opts.Buffer)
	sub := &Subscription{C: ch, ch: ch, done: make(chan struct{}), onFull: opts.OnFull}
	b.mu.Lock()
	if !b.closed {
		b.subs[sub] = struct{}{}
	} else {
		sub.signalDone()
		close(ch)
	}
	b.mu.Unlock()
	return sub
}

// Unsubscribe removes a subscriber and stops delivery to it.
func (b *Bus) Unsubscribe(sub *Subscription) {
	b.mu.Lock()
	if _, ok := b.subs[sub]; ok {
		delete(b.subs, sub)
		sub.signalDone()
	}
	b.mu.Unlock()
}

// Publish delivers ev to every subscriber. Drop subscribers lose ev (and
// count a drop) when full; Block subscribers receive it, waiting if needed
// or until ctx is done.
func (b *Bus) Publish(ctx context.Context, ev Event) error {
	b.mu.RLock()
	if b.closed {
		b.mu.RUnlock()
		return ErrClosed
	}
	subs := make([]*Subscription, 0, len(b.subs))
	for s := range b.subs {
		subs = append(subs, s)
	}
	b.mu.RUnlock()

	for _, s := range subs {
		if s.onFull == Block {
			select {
			case s.ch <- ev:
			case <-s.done:
			case <-ctx.Done():
				return ctx.Err()
			}
			continue
		}
		select {
		case s.ch <- ev:
		case <-s.done:
		default:
			s.dropped.Add(1)
		}
	}
	return nil
}

// DroppedTotal sums drops across all current subscribers.
func (b *Bus) DroppedTotal() uint64 {
	b.mu.RLock()
	defer b.mu.RUnlock()
	var total uint64
	for s := range b.subs {
		total += s.dropped.Load()
	}
	return total
}

// Close stops delivery to all subscribers. Later Publish calls fail.
func (b *Bus) Close() {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.closed {
		return
	}
	b.closed = true
	for s := range b.subs {
		s.signalDone()
	}
	b.subs = make(map[*Subscription]struct{})
}
