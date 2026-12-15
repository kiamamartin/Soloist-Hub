package fakesoloist

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
)

func startFake(t *testing.T) *Server {
	t.Helper()
	srv, err := FromDir("../../upstream/fixtures")
	if err != nil {
		t.Fatal(err)
	}
	if err := srv.Start("127.0.0.1:0"); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(srv.Close)
	return srv
}

func readFrame(t *testing.T, conn *websocket.Conn) map[string]any {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	_, data, err := conn.Read(ctx)
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	var m map[string]any
	if err := json.Unmarshal(data, &m); err != nil {
		t.Fatalf("unmarshal %s: %v", data, err)
	}
	return m
}

func TestGreetingAuthFirstAndCommands(t *testing.T) {
	srv := startFake(t)
	ctx := context.Background()
	conn, _, err := websocket.Dial(ctx, srv.URL(), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = conn.CloseNow() }()

	// Read via a goroutine-fed channel: coder/websocket closes the conn if
	// a Read context times out, so timeouts must not cancel reads.
	frames := make(chan []byte, 64)
	go func() {
		for {
			_, data, rerr := conn.Read(ctx)
			if rerr != nil {
				close(frames)
				return
			}
			frames <- data
		}
	}()
	next := func() map[string]any {
		t.Helper()
		select {
		case data, ok := <-frames:
			if !ok {
				t.Fatal("connection closed while waiting for frame")
			}
			var m map[string]any
			if err := json.Unmarshal(data, &m); err != nil {
				t.Fatalf("unmarshal %s: %v", data, err)
			}
			return m
		case <-time.After(3 * time.Second):
			t.Fatal("timeout waiting for frame")
			return nil
		}
	}

	first := next()
	if first["type"] != "auth_state" {
		t.Fatalf("first greeting frame type = %v, want auth_state", first["type"])
	}
	// Drain the rest of the greeting until the fake goes quiet, asserting
	// a playback_state was among the frames.
	sawPlayback := false
drain:
	for {
		select {
		case data := <-frames:
			var m map[string]any
			_ = json.Unmarshal(data, &m)
			if m["type"] == "playback_state" {
				sawPlayback = true
			}
		case <-time.After(300 * time.Millisecond):
			break drain
		}
	}
	if !sawPlayback {
		t.Fatal("no playback_state in greeting")
	}
	if srv.Connections() != 1 {
		t.Fatalf("Connections() = %d, want 1", srv.Connections())
	}

	send := func(payload string) {
		t.Helper()
		cctx, cancel := context.WithTimeout(ctx, 3*time.Second)
		defer cancel()
		if err := conn.Write(cctx, websocket.MessageText, []byte(payload)); err != nil {
			t.Fatalf("write %s: %v", payload, err)
		}
	}

	send(`{"type":"command","command":"get_state"}`)
	if got := next(); got["type"] != "playback_state" {
		t.Fatalf("get_state reply type = %v", got["type"])
	}

	send(`{"type":"command","command":"set_volume","volume":33}`)
	if got := next(); got["type"] != "volume_changed" || got["volume"] != float64(33) {
		t.Fatalf("set_volume reply = %v", got)
	}
	if got := next(); got["type"] != "command_result" || got["command"] != "set_volume" {
		t.Fatalf("set_volume ack = %v", got)
	}

	send(`{"nope":true}`)
	if got := next(); got["type"] != "error" {
		t.Fatalf("malformed reply type = %v, want error", got["type"])
	}
}

func TestKillRestartSameAddr(t *testing.T) {
	srv := startFake(t)
	addr := srv.Addr()
	srv.Kill()
	if err := srv.Restart(); err != nil {
		t.Fatal(err)
	}
	if srv.Addr() != addr {
		t.Fatalf("addr after Restart = %s, want %s", srv.Addr(), addr)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	conn, _, err := websocket.Dial(ctx, srv.URL(), nil)
	if err != nil {
		t.Fatalf("dial after restart: %v", err)
	}
	defer func() { _ = conn.CloseNow() }()
	if got := readFrame(t, conn); got["type"] != "auth_state" {
		t.Fatalf("greeting after restart type = %v", got["type"])
	}
}

func TestRestartBeforeStart(t *testing.T) {
	if err := New(nil).Restart(); err == nil {
		t.Fatal("Restart before Start succeeded")
	}
}

func TestFromDirMissing(t *testing.T) {
	if _, err := FromDir("../../upstream/fixtures/does-not-exist"); err == nil {
		t.Fatal("FromDir on missing dir succeeded")
	}
	if _, err := FromDir(t.TempDir()); err == nil {
		t.Fatal("FromDir on empty dir succeeded (want error)")
	}
}

func TestNewSynthesisesPlayback(t *testing.T) {
	srv := New(nil)
	if err := srv.Start("127.0.0.1:0"); err != nil {
		t.Fatal(err)
	}
	defer srv.Close()
	if !strings.Contains(string(srv.playback), "playback_state") {
		t.Fatalf("synthesised playback = %s", srv.playback)
	}
}
