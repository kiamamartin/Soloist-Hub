package api

import (
	"encoding/json"
	"fmt"
	"net/http"
	"time"

	"soloist-hub/internal/auth"
	"soloist-hub/internal/bus"
)

const (
	maxStreams = 4 // per token
	// refreshEvery resends the snapshot. It doubles as the heartbeat and
	// repairs any client that missed a change.
	refreshEvery = 20 * time.Second
)

func (s *Server) snapshot() snapshotDTO {
	return toSnapshotDTO(s.cfg.State.Snapshot(), s.cfg.Clock.Now())
}

// sseEvent maps a bus event to an SSE event name and payload.
func sseEvent(ev bus.Event) (name string, data any, ok bool) {
	switch ev.Kind {
	case bus.KindUpstreamUp, bus.KindUpstreamDown:
		return "connection", map[string]bool{"connected": ev.Kind == bus.KindUpstreamUp}, true
	case bus.KindAuthState, bus.KindDeviceChanged:
		return "device", toDeviceDTO(ev.Auth), true
	case bus.KindVolumeChanged:
		return "volume", map[string]int{"volume": ev.Volume}, true
	case bus.KindQueueChanged:
		if ev.Queue != nil {
			return "queue", toQueueDTO(*ev.Queue, broadcastQueue), true
		}
	}
	if ev.Playback != nil {
		return "playback", toPlaybackDTO(ev.Playback), true
	}
	return "", nil, false
}

// getEvents streams a snapshot followed by changes. A client that can't keep
// up is disconnected; it reconnects and gets a fresh snapshot.
func (s *Server) getEvents(c *call) (any, error) {
	if !s.openStream(c.id.TokenID) {
		return nil, tooMany(refreshEvery)
	}
	defer s.closeStream(c.id.TokenID)
	s.record(route{action: "events"}, c, nil) // now, not when it ends
	c.written = true

	rc := http.NewResponseController(c.w)
	_ = rc.SetReadDeadline(time.Time{}) // outlive the server's ReadTimeout
	c.w.Header().Set("Content-Type", "text/event-stream")
	send := func(name string, data any) error {
		b, err := json.Marshal(data)
		if err != nil {
			return err
		}
		// Deadlines are real time, not the injected clock.
		if err := rc.SetWriteDeadline(time.Now().Add(writeTimeout)); err != nil {
			return err
		}
		if _, err := fmt.Fprintf(c.w, "event: %s\ndata: %s\n\n", name, b); err != nil {
			return err
		}
		return rc.Flush()
	}

	sub := s.cfg.Bus.Subscribe(bus.SubscribeOptions{Buffer: 64}) // before the snapshot: no gap
	defer s.cfg.Bus.Unsubscribe(sub)
	if err := send("snapshot", s.snapshot()); err != nil {
		return nil, nil
	}
	refresh := time.NewTicker(s.refresh)
	defer refresh.Stop()
	for {
		select {
		case <-c.r.Context().Done():
			return nil, nil
		case <-refresh.C:
			// A revoked or expired credential loses its open streams too.
			id, err := s.identify(c)
			if err != nil || !id.Has(auth.ScopeRead) {
				return nil, nil
			}
			if err := send("snapshot", s.snapshot()); err != nil {
				return nil, nil
			}
		case ev := <-sub.C:
			if sub.Dropped() > 0 {
				return nil, nil
			}
			if name, data, ok := sseEvent(ev); ok {
				if err := send(name, data); err != nil {
					return nil, nil
				}
			}
		}
	}
}

func (s *Server) openStream(token int64) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.streams[token] >= maxStreams {
		return false
	}
	s.streams[token]++
	return true
}

func (s *Server) closeStream(token int64) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.streams[token]--; s.streams[token] == 0 {
		delete(s.streams, token)
	}
}
