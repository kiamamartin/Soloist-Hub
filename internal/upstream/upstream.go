package upstream

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"math/rand/v2" // nosemgrep: math-random-used -- reconnect jitter, not a secret
	"net"
	"net/url"
	"strings"
	"sync/atomic"
	"time"

	"github.com/coder/websocket"

	"soloist-hub/internal/bus"
	"soloist-hub/internal/clock"
	"soloist-hub/internal/logx"
)

const (
	defaultURL        = "ws://127.0.0.1:9090"
	defaultReadLimit  = 1 << 20 // 1 MiB frame cap (architecture §3.1)
	defaultQueueLimit = 80
	defaultMinBackoff = 250 * time.Millisecond
	defaultMaxBackoff = 30 * time.Second
	sendBuffer        = 64
)

// Config configures a Client. URL defaults to the fixed Soloist loopback
// address and must name a loopback host: this client must never be pointed
// beyond loopback (AGENTS.md hard rule 1).
type Config struct {
	URL        string
	Bus        *bus.Bus
	Clock      clock.Clock
	Logger     *slog.Logger
	ReadLimit  int64
	QueueLimit int

	MinBackoff time.Duration
	MaxBackoff time.Duration

	// RandFloat returns [0,1) for reconnect jitter; nil uses math/rand/v2.
	RandFloat func() float64
}

// Metrics is a point-in-time copy of client counters.
type Metrics struct {
	Frames        uint64
	UnknownEvents uint64
	DecodeErrors  uint64
	Connections   uint64
}

type sendRequest struct {
	ctx  context.Context
	data []byte
	resp chan error
}

// Client is the single hub-side connection to Soloist. Run it in its own
// goroutine; Send is safe for concurrent callers and outbound commands are
// serialised through one writer goroutine per connection.
type Client struct {
	url        string
	bus        *bus.Bus
	clock      clock.Clock
	log        *slog.Logger
	readLimit  int64
	queueLimit int
	minBackoff time.Duration
	maxBackoff time.Duration
	randFloat  func() float64

	sendCh chan sendRequest

	frames        atomic.Uint64
	unknownEvents atomic.Uint64
	decodeErrors  atomic.Uint64
	connections   atomic.Uint64
}

// New validates cfg and returns a Client. URL may be "ws://127.0.0.1:9090"
// or bare "127.0.0.1:9090"; the host must be loopback.
func New(cfg Config) (*Client, error) {
	raw := cfg.URL
	if raw == "" {
		raw = defaultURL
	}
	if !strings.Contains(raw, "://") {
		raw = "ws://" + raw
	}
	u, err := url.Parse(raw)
	if err != nil {
		return nil, fmt.Errorf("upstream: parse URL: %w", err)
	}
	if u.Scheme != "ws" && u.Scheme != "wss" {
		return nil, fmt.Errorf("upstream: URL scheme %q is not ws/wss", u.Scheme)
	}
	host := u.Hostname()
	if !isLoopbackHost(host) {
		return nil, fmt.Errorf("upstream: URL host %q is not loopback; Soloist must stay on 127.0.0.1", host)
	}
	if cfg.ReadLimit <= 0 {
		cfg.ReadLimit = defaultReadLimit
	}
	ql := cfg.QueueLimit
	if ql <= 0 {
		ql = defaultQueueLimit
	}
	if ql > defaultQueueLimit {
		ql = defaultQueueLimit
	}
	if cfg.MinBackoff <= 0 {
		cfg.MinBackoff = defaultMinBackoff
	}
	if cfg.MaxBackoff <= 0 {
		cfg.MaxBackoff = defaultMaxBackoff
	}
	if cfg.Clock == nil {
		cfg.Clock = clock.Real{}
	}
	if cfg.Logger == nil {
		cfg.Logger = slog.Default()
	}
	if cfg.RandFloat == nil {
		cfg.RandFloat = rand.Float64
	}
	return &Client{
		url:        u.String(),
		bus:        cfg.Bus,
		clock:      cfg.Clock,
		log:        cfg.Logger,
		readLimit:  cfg.ReadLimit,
		queueLimit: ql,
		minBackoff: cfg.MinBackoff,
		maxBackoff: cfg.MaxBackoff,
		randFloat:  cfg.RandFloat,
		sendCh:     make(chan sendRequest, sendBuffer),
	}, nil
}

func isLoopbackHost(host string) bool {
	if strings.EqualFold(host, "localhost") {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

// Metrics returns the current counters.
func (c *Client) Metrics() Metrics {
	return Metrics{
		Frames:        c.frames.Load(),
		UnknownEvents: c.unknownEvents.Load(),
		DecodeErrors:  c.decodeErrors.Load(),
		Connections:   c.connections.Load(),
	}
}

// Send queues cmd for the serial writer. It returns once the frame is
// written to Soloist (dispatched, not applied — confirm via bus events),
// when ctx ends, or when encoding/writing fails. A command queued while
// disconnected dispatches on the next connection if ctx is still live.
func (c *Client) Send(ctx context.Context, cmd Command) error {
	data, err := encodeCommand(cmd)
	if err != nil {
		return err
	}
	req := sendRequest{ctx: ctx, data: data, resp: make(chan error, 1)}
	select {
	case c.sendCh <- req:
	case <-ctx.Done():
		return ctx.Err()
	}
	select {
	case err := <-req.resp:
		return err
	case <-ctx.Done():
		return ctx.Err()
	}
}

// Run connects (with reconnect/backoff) and publishes bus events until ctx
// is cancelled. Every (re)connect resyncs via get_state + get_queue;
// cached state is never trusted across a reconnect.
func (c *Client) Run(ctx context.Context) error {
	backoff := c.minBackoff
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		connected, err := c.session(ctx)
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if connected {
			// One down per up; failed dials neither repeat it nor reset backoff.
			backoff = c.minBackoff
			c.publish(ctx, bus.Event{Kind: bus.KindUpstreamDown, At: c.clock.Now()})
		}
		c.log.Warn("upstream disconnected; reconnecting", "err", logx.RedactValue(err), "retry_in", backoff)
		wait := backoff + time.Duration(c.randFloat()*float64(backoff)/2)
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(wait):
		}
		backoff *= 2
		if backoff > c.maxBackoff {
			backoff = c.maxBackoff
		}
	}
}

// session runs one connection until it fails. connected reports whether the
// dial succeeded, i.e. whether KindUpstreamUp was published.
func (c *Client) session(ctx context.Context) (connected bool, err error) {
	conn, _, err := websocket.Dial(ctx, c.url, &websocket.DialOptions{
		OnPingReceived: func(ctx context.Context, _ []byte) bool { return true },
	})
	if err != nil {
		return false, fmt.Errorf("upstream: dial %s: %w", c.url, err)
	}
	defer func() { _ = conn.CloseNow() }()
	conn.SetReadLimit(c.readLimit)
	c.connections.Add(1)

	sessCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	go c.writer(sessCtx, conn)

	c.publish(sessCtx, bus.Event{Kind: bus.KindUpstreamUp, At: c.clock.Now()})
	go c.resync(sessCtx)

	cur := &connState{}
	for {
		typ, data, err := conn.Read(sessCtx)
		if err != nil {
			return true, fmt.Errorf("upstream: read: %w", err)
		}
		if typ != websocket.MessageText {
			continue
		}
		c.frames.Add(1)
		kind, events, derr := decodeFrame(data, cur, c.clock.Now().UnixMilli())
		if derr != nil {
			c.decodeErrors.Add(1)
			c.log.Warn("upstream: frame decode failed, skipping", "type", kind, "err", logx.RedactValue(derr))
			continue
		}
		if len(events) == 0 {
			if kind != "" {
				c.unknownEvents.Add(1)
				c.log.Debug("upstream: unknown event type", "type", logx.Redact(kind))
			}
			continue
		}
		for _, ev := range events {
			c.publish(sessCtx, ev)
		}
	}
}

// resync asks Soloist for a full state + queue snapshot after (re)connect.
func (c *Client) resync(ctx context.Context) {
	_ = c.Send(ctx, GetState())
	_ = c.Send(ctx, GetQueue(c.queueLimit))
}

// writer is the single outbound goroutine for one connection.
func (c *Client) writer(ctx context.Context, conn *websocket.Conn) {
	for {
		select {
		case <-ctx.Done():
			return
		case req := <-c.sendCh:
			if err := req.ctx.Err(); err != nil {
				req.resp <- err
				continue
			}
			err := conn.Write(req.ctx, websocket.MessageText, req.data)
			req.resp <- err
		}
	}
}

func (c *Client) publish(ctx context.Context, ev bus.Event) {
	if c.bus == nil {
		return
	}
	if err := c.bus.Publish(ctx, ev); err != nil && ctx.Err() == nil {
		c.log.Warn("upstream: publish failed", "kind", string(ev.Kind), "err", logx.RedactValue(err))
	}
}

func unixMilli(ms int64) time.Time { return time.UnixMilli(ms).UTC() }

// encodeCommand renders cmd as Soloist's command envelope:
// {"type":"command","command":"<name>", ...flat args}.
func encodeCommand(cmd Command) ([]byte, error) {
	if cmd.Name == "" || strings.ContainsAny(cmd.Name, " \t\r\n") {
		return nil, fmt.Errorf("upstream: invalid command name %q", cmd.Name)
	}
	if err := validateCommand(cmd); err != nil {
		return nil, err
	}
	frame := map[string]any{"type": "command", "command": cmd.Name}
	for k, v := range cmd.Args {
		if k == "type" || k == "command" {
			return nil, fmt.Errorf("upstream: command arg %q is reserved", k)
		}
		frame[k] = v
	}
	data, err := json.Marshal(frame)
	if err != nil {
		return nil, fmt.Errorf("upstream: encode command %s: %w", cmd.Name, err)
	}
	return data, nil
}

func validateCommand(cmd Command) error {
	switch cmd.Name {
	case "seek":
		if v, ok := cmd.Args["position_ms"].(int64); ok && v < 0 {
			return fmt.Errorf("upstream: seek position_ms must be >= 0")
		}
	case "set_volume":
		if v, ok := cmd.Args["volume"].(int); ok && (v < 0 || v > 100) {
			return fmt.Errorf("upstream: set_volume volume must be 0..100")
		}
	case "add_to_queue":
		uri, _ := cmd.Args["uri"].(string)
		if uri == "" {
			return fmt.Errorf("upstream: add_to_queue requires a track uri")
		}
	}
	return nil
}
