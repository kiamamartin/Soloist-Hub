package upstream

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"soloist-hub/internal/bus"
	"soloist-hub/internal/clock"
	"soloist-hub/internal/upstream/fakesoloist"
)

func fixtureLines(t *testing.T, names ...string) [][]byte {
	t.Helper()
	var lines [][]byte
	for _, name := range names {
		data, err := os.ReadFile("fixtures/" + name) // test fixture path
		if err != nil {
			t.Fatal(err)
		}
		for _, l := range strings.Split(string(data), "\n") {
			if l = strings.TrimSpace(l); l != "" {
				lines = append(lines, []byte(l))
			}
		}
	}
	return lines
}

func testClient(t *testing.T, url string, b *bus.Bus) *Client {
	t.Helper()
	c, err := New(Config{
		URL: url, Bus: b, Clock: clock.NewFake(time.UnixMilli(1_700_000_000_000)),
		MinBackoff: time.Millisecond, MaxBackoff: 5 * time.Millisecond,
		RandFloat: func() float64 { return 0 },
	})
	if err != nil {
		t.Fatal(err)
	}
	return c
}

type collector struct {
	mu     sync.Mutex
	events []bus.Event
}

func (c *collector) drain(sub *bus.Subscription, ctx context.Context) {
	for {
		select {
		case <-ctx.Done():
			return
		case ev, ok := <-sub.C:
			if !ok {
				return
			}
			c.mu.Lock()
			c.events = append(c.events, ev)
			c.mu.Unlock()
		}
	}
}

func (c *collector) count(kind bus.Kind) int {
	c.mu.Lock()
	defer c.mu.Unlock()
	n := 0
	for _, e := range c.events {
		if e.Kind == kind {
			n++
		}
	}
	return n
}

func (c *collector) find(kind bus.Kind) *bus.Event {
	c.mu.Lock()
	defer c.mu.Unlock()
	for i := range c.events {
		if c.events[i].Kind == kind {
			return &c.events[i]
		}
	}
	return nil
}

func waitFor(t *testing.T, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if cond() {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("timeout waiting for %s", what)
}

func TestClientConnectsResyncsAndSends(t *testing.T) {
	srv := fakesoloist.New(fixtureLines(t, "session.jsonl", "queue.jsonl"))
	if err := srv.Start("127.0.0.1:0"); err != nil {
		t.Fatal(err)
	}
	defer srv.Close()

	b := bus.New()
	defer b.Close()
	sub := b.Subscribe(bus.SubscribeOptions{Buffer: 256})
	col := &collector{}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go col.drain(sub, ctx)

	client := testClient(t, srv.URL(), b)
	go func() { _ = client.Run(ctx) }()

	waitFor(t, "playback_state", func() bool { return col.count(bus.KindPlaybackState) >= 1 })
	waitFor(t, "auth_state", func() bool { return col.count(bus.KindAuthState) >= 1 })
	waitFor(t, "queue_changed", func() bool { return col.count(bus.KindQueueChanged) >= 1 })
	waitFor(t, "upstream_up", func() bool { return col.count(bus.KindUpstreamUp) >= 1 })

	pb := col.find(bus.KindPlaybackState).Playback
	if pb.Item == nil || pb.Item.Name != "Example Track" || pb.Item.DurationMS <= 0 {
		t.Fatalf("playback item = %+v", pb.Item)
	}
	if pb.Item.AlbumName != "Example Album" || pb.Item.AlbumURI == "" {
		t.Fatalf("album = %q (%q)", pb.Item.AlbumName, pb.Item.AlbumURI)
	}
	if len(pb.Available) == 0 || pb.Available[0] != "add_to_queue" {
		t.Fatalf("available actions = %v", pb.Available)
	}
	auth := col.find(bus.KindAuthState).Auth
	if auth.DeviceName != "scrubbed-device" {
		t.Fatalf("auth device = %q", auth.DeviceName)
	}
	q := col.find(bus.KindQueueChanged).Queue
	if len(q.Upcoming) == 0 || q.Upcoming[0].Item == nil {
		t.Fatalf("queue upcoming = %+v", q.Upcoming)
	}

	// Outbound command: fake echoes volume_changed + command_result.
	if err := client.Send(ctx, SetVolume(42)); err != nil {
		t.Fatalf("Send set_volume: %v", err)
	}
	waitFor(t, "volume_changed 42", func() bool {
		ev := col.find(bus.KindVolumeChanged)
		return ev != nil && ev.Volume == 42
	})
	waitFor(t, "command_result set_volume", func() bool {
		ev := col.find(bus.KindCommandResult)
		return ev != nil && ev.Command == "set_volume"
	})

	// Concurrent sends are serialised by the single writer.
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func(v int) {
			defer wg.Done()
			_ = client.Send(ctx, SetVolume(v))
		}(10 + i)
	}
	wg.Wait()

	m := client.Metrics()
	if m.Connections < 1 || m.Frames < 3 {
		t.Fatalf("metrics = %+v", m)
	}
}

func TestClientReconnectsAfterKillRestart10x(t *testing.T) {
	srv := fakesoloist.New(fixtureLines(t, "session.jsonl", "queue.jsonl"))
	if err := srv.Start("127.0.0.1:0"); err != nil {
		t.Fatal(err)
	}
	defer srv.Close()

	b := bus.New()
	defer b.Close()
	sub := b.Subscribe(bus.SubscribeOptions{Buffer: 1024})
	col := &collector{}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go col.drain(sub, ctx)

	client := testClient(t, srv.URL(), b)
	go func() { _ = client.Run(ctx) }()

	waitFor(t, "initial playback", func() bool { return col.count(bus.KindPlaybackState) >= 1 })
	for i := 0; i < 10; i++ {
		srv.Kill()
		upsBefore := col.count(bus.KindUpstreamUp)
		if err := srv.Restart(); err != nil {
			t.Fatalf("restart %d: %v", i, err)
		}
		waitFor(t, fmt.Sprintf("reconnect %d", i), func() bool {
			return col.count(bus.KindUpstreamUp) > upsBefore
		})
	}
	waitFor(t, "down events", func() bool { return col.count(bus.KindUpstreamDown) >= 5 })
	if got := srv.Connections(); got < 11 {
		t.Fatalf("fake connections = %d, want >= 11", got)
	}
}

// retryLog is a slog.Handler recording the retry_in of each reconnect.
type retryLog struct {
	mu    sync.Mutex
	waits []time.Duration
}

func (h *retryLog) Enabled(context.Context, slog.Level) bool { return true }
func (h *retryLog) WithAttrs([]slog.Attr) slog.Handler       { return h }
func (h *retryLog) WithGroup(string) slog.Handler            { return h }

func (h *retryLog) Handle(_ context.Context, r slog.Record) error {
	r.Attrs(func(a slog.Attr) bool {
		if a.Key == "retry_in" {
			h.mu.Lock()
			h.waits = append(h.waits, a.Value.Duration())
			h.mu.Unlock()
		}
		return true
	})
	return nil
}

func (h *retryLog) snapshot() []time.Duration {
	h.mu.Lock()
	defer h.mu.Unlock()
	return append([]time.Duration(nil), h.waits...)
}

// Each outage, including the first, must publish exactly one UpstreamDown
// however many dials fail, and must start again from the minimum backoff.
func TestClientOutageDownOnceAndBackoffReset(t *testing.T) {
	const minBackoff = 10 * time.Millisecond
	srv := fakesoloist.New(fixtureLines(t, "session.jsonl"))
	if err := srv.Start("127.0.0.1:0"); err != nil {
		t.Fatal(err)
	}
	defer srv.Close()

	b := bus.New()
	defer b.Close()
	sub := b.Subscribe(bus.SubscribeOptions{Buffer: 256})
	col := &collector{}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go col.drain(sub, ctx)

	retries := &retryLog{}
	client, err := New(Config{
		URL: srv.URL(), Bus: b, Logger: slog.New(retries),
		MinBackoff: minBackoff, MaxBackoff: time.Minute,
		RandFloat: func() float64 { return 0 },
	})
	if err != nil {
		t.Fatal(err)
	}
	go func() { _ = client.Run(ctx) }()
	waitFor(t, "initial playback", func() bool { return col.count(bus.KindPlaybackState) >= 1 })

	for outage := 1; outage <= 3; outage++ {
		before := len(retries.snapshot())
		srv.Kill()
		// One drop plus at least two failed dials.
		waitFor(t, "failed redials", func() bool { return len(retries.snapshot()) >= before+3 })
		waits := retries.snapshot()[before:]
		for i, want := range []time.Duration{minBackoff, 2 * minBackoff, 4 * minBackoff} {
			if waits[i] != want {
				t.Fatalf("outage %d: waits = %v, want doubling from %v", outage, waits, minBackoff)
			}
		}
		waitFor(t, "upstream_down", func() bool { return col.count(bus.KindUpstreamDown) >= outage })

		playbacks := col.count(bus.KindPlaybackState)
		if err := srv.Restart(); err != nil {
			t.Fatal(err)
		}
		waitFor(t, "playback after restart", func() bool { return col.count(bus.KindPlaybackState) > playbacks })
		if got := col.count(bus.KindUpstreamDown); got != outage {
			t.Fatalf("after outage %d: UpstreamDown count = %d, want %d", outage, got, outage)
		}
	}
}

func TestClientUnknownAndMalformedFrames(t *testing.T) {
	lines := fixtureLines(t, "session.jsonl")
	lines = append(lines,
		[]byte(`{"type":"some_future_event","x":1}`),
		[]byte(`{"type":"playback_state","status":123}`), // malformed for known type
		[]byte(`{not json`),
	)
	srv := fakesoloist.New(lines)
	if err := srv.Start("127.0.0.1:0"); err != nil {
		t.Fatal(err)
	}
	defer srv.Close()

	b := bus.New()
	defer b.Close()
	sub := b.Subscribe(bus.SubscribeOptions{Buffer: 256})
	col := &collector{}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go col.drain(sub, ctx)

	client := testClient(t, srv.URL(), b)
	go func() { _ = client.Run(ctx) }()

	waitFor(t, "unknown counted", func() bool { return client.Metrics().UnknownEvents >= 1 })
	waitFor(t, "decode errors counted", func() bool { return client.Metrics().DecodeErrors >= 1 })
	// Still functional after the garbage.
	waitFor(t, "playback delivered", func() bool { return col.count(bus.KindPlaybackState) >= 1 })
}

func TestDecodeDerivedEvents(t *testing.T) {
	frame := func(uri, ctxURI, repeat string, shuffle bool) []byte {
		return []byte(fmt.Sprintf(`{"type":"playback_state","status":"playing",`+
			`"item":{"uri":%q,"entity_type":"track","decorations":{"identity":{"name":"T"},"playback":{"duration_ms":1000}}},`+
			`"context":{"uri":%q,"entity_type":"playlist","decorations":{"identity":{"name":"C"}}},`+
			`"position":{"position_ms":0,"timestamp_ms":1700000000000,"speed":1},"volume":10,"is_active":true,`+
			`"options":{"shuffle":%v,"repeat":%q,"playback_speed":1}}`, uri, ctxURI, shuffle, repeat))
	}
	prev := &connState{}
	_, evs, err := decodeFrame(frame("spotify:track:a", "spotify:playlist:1", "off", false), prev, 1_700_000_000_000)
	if err != nil || len(evs) != 1 {
		t.Fatalf("first frame: events=%v err=%v", evs, err)
	}
	_, evs, err = decodeFrame(frame("spotify:track:b", "spotify:playlist:2", "track", true), prev, 1_700_000_001_000)
	if err != nil {
		t.Fatal(err)
	}
	kinds := map[bus.Kind]bool{}
	for _, e := range evs {
		kinds[e.Kind] = true
	}
	for _, want := range []bus.Kind{bus.KindTrackChanged, bus.KindContextChanged, bus.KindOptionsChanged, bus.KindPlaybackState} {
		if !kinds[want] {
			t.Fatalf("missing derived kind %s in %v", want, evs)
		}
	}

	// Auth device-change derivation.
	frame2 := func(active bool, name string) []byte {
		return []byte(fmt.Sprintf(`{"type":"auth_state","logged_in":true,"is_active":%v,"device_name":%q}`, active, name))
	}
	prev2 := &connState{}
	_, evs, _ = decodeFrame(frame2(false, "dev"), prev2, 0)
	if len(evs) != 1 {
		t.Fatalf("first auth events = %v", evs)
	}
	_, evs, _ = decodeFrame(frame2(true, "dev"), prev2, 0)
	if len(evs) != 2 || evs[1].Kind != bus.KindDeviceChanged {
		t.Fatalf("auth change events = %v", evs)
	}
}

func TestDecodeGranularEvents(t *testing.T) {
	const t0 = 1_700_000_000_000
	cur := &connState{}
	step := func(atMS int64, frame string) []bus.Event {
		t.Helper()
		_, evs, err := decodeFrame([]byte(frame), cur, atMS)
		if err != nil {
			t.Fatalf("%s: %v", frame, err)
		}
		return evs
	}
	item := func(uri string) string {
		return `{"uri":"` + uri + `","decorations":{"playback":{"duration_ms":200000}}}`
	}
	step(t0, `{"type":"auth_state","logged_in":true,"is_active":true,"device_name":"dev"}`)
	first := step(t0, `{"type":"playback_state","status":"playing","item":`+item("a")+
		`,"position":{"position_ms":0,"timestamp_ms":1700000000000,"speed":1},"is_active":true,"options":{"playback_speed":1}}`)[0].Playback

	tests := []struct {
		name  string
		at    int64
		frame string
		kind  bus.Kind
		check func(pb *bus.Playback) bool
	}{
		{
			"pause freezes the position", t0 + 10_000, `{"type":"playback_changed","status":"paused"}`, bus.KindPlaybackChanged,
			func(pb *bus.Playback) bool {
				return pb.Status == "paused" && pb.Position == bus.Position{PositionMS: 10_000, TimestampMS: t0 + 10_000}
			},
		},
		{
			"resume restarts from there", t0 + 60_000, `{"type":"playback_changed","status":"playing"}`, bus.KindPlaybackChanged,
			func(pb *bus.Playback) bool {
				return pb.Position == bus.Position{PositionMS: 10_000, TimestampMS: t0 + 60_000, Speed: 1}
			},
		},
		{
			"seek", t0 + 61_000, `{"type":"position_sync","position":{"position_ms":90000,"timestamp_ms":1700000061000,"speed":1}}`, bus.KindPositionSync,
			func(pb *bus.Playback) bool { return pb.Position.PositionMS == 90_000 && pb.Item.URI == "a" },
		},
		{
			"track change drops the old anchor", t0 + 70_000, `{"type":"track_changed","item":` + item("b") + `}`, bus.KindTrackChanged,
			func(pb *bus.Playback) bool {
				return pb.Item.URI == "b" && pb.Position == bus.Position{TimestampMS: t0 + 70_000, Speed: 1}
			},
		},
		{
			"context", t0 + 70_000, `{"type":"context_changed","context":{"uri":"ctx"}}`, bus.KindContextChanged,
			func(pb *bus.Playback) bool { return pb.Context.URI == "ctx" },
		},
		{
			"options", t0 + 70_000, `{"type":"options_changed","options":{"shuffle":true,"repeat":"track"}}`, bus.KindOptionsChanged,
			func(pb *bus.Playback) bool { return pb.Options.Shuffle && pb.Options.Repeat == "track" },
		},
		{
			"device", t0 + 71_000, `{"type":"device_changed","is_active":false,"device_name":"dev"}`, bus.KindDeviceChanged,
			func(pb *bus.Playback) bool { return !pb.IsActive && cur.auth.LoggedIn },
		},
	}
	for _, tt := range tests {
		evs := step(tt.at, tt.frame)
		if len(evs) != 1 || evs[0].Kind != tt.kind || evs[0].Playback == nil || !tt.check(evs[0].Playback) {
			t.Fatalf("%s: events = %+v, playback = %+v", tt.name, evs, cur.playback)
		}
	}
	if first.Status != "playing" || first.Item.URI != "a" || first.Position.PositionMS != 0 {
		t.Fatalf("published playback was mutated: %+v", first)
	}
	// A snapshot agreeing with the granular events derives no extra changes.
	evs := step(t0+72_000, `{"type":"playback_state","status":"playing","item":`+item("b")+
		`,"context":{"uri":"ctx"},"options":{"shuffle":true,"repeat":"track"}}`)
	if len(evs) != 1 {
		t.Fatalf("redundant snapshot events = %+v", evs)
	}
}

func TestDecodeExplicit(t *testing.T) {
	for ratings, want := range map[string]bool{`[]`: false, `["explicit"]`: true} {
		frame := `{"type":"playback_state","status":"playing","item":{"uri":"spotify:track:a",` +
			`"decorations":{"playback":{"duration_ms":1000,"content_ratings":` + ratings + `}}}}`
		_, evs, err := decodeFrame([]byte(frame), &connState{}, 0)
		if err != nil || len(evs) != 1 {
			t.Fatalf("events=%v err=%v", evs, err)
		}
		if got := evs[0].Playback.Item.Explicit; got != want {
			t.Fatalf("ratings %s: Explicit = %v, want %v", ratings, got, want)
		}
	}
}

func TestNewRejectsNonLoopback(t *testing.T) {
	for _, u := range []string{
		"ws://192.168.1.10:9090",
		"ws://example.com:9090",
		"http://127.0.0.1:9090",
		"ws://[::1%25en0]:9090", // zone-scoped literal is not a plain loopback IP
	} {
		if _, err := New(Config{URL: u}); err == nil {
			t.Fatalf("New(%q) succeeded, want error", u)
		}
	}
	for _, u := range []string{"", "127.0.0.1:9090", "ws://127.0.0.1:9090", "ws://localhost:9090", "ws://[::1]:9090"} {
		if _, err := New(Config{URL: u}); err != nil {
			t.Fatalf("New(%q): %v", u, err)
		}
	}
}

func TestEncodeCommandValidation(t *testing.T) {
	bad := []Command{
		{Name: ""},
		{Name: "set volume"},
		Seek(-1),
		SetVolume(101),
		SetVolume(-1),
		AddToQueue(""),
		{Name: "play", Args: map[string]any{"type": "x"}},
	}
	for _, cmd := range bad {
		if _, err := encodeCommand(cmd); err == nil {
			t.Fatalf("encodeCommand(%+v) succeeded", cmd)
		}
	}
	good, err := encodeCommand(SetShuffle(true))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(good), `"command":"set_shuffle"`) || !strings.Contains(string(good), `"enabled":true`) {
		t.Fatalf("frame = %s", good)
	}
	if _, err := encodeCommand(GetQueue(0)); err != nil {
		t.Fatalf("GetQueue(0): %v", err)
	}
}

func TestSendCancelledContext(t *testing.T) {
	b := bus.New()
	defer b.Close()
	c := testClient(t, "ws://127.0.0.1:1", b) // nothing listening; Run never started
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	err := c.Send(ctx, Pause())
	if err == nil {
		t.Fatal("Send with cancelled ctx succeeded")
	}
}
