// Package fakesoloist is a test server built from recorded Soloist event
// fixtures.
//
// The fake mimics the real daemon's wire behaviour on loopback: it sends
// the fixture greeting frames on connect, then applies commands to an
// in-memory copy of the fixtures' player and answers with the granular
// events Soloist would send, followed by command_result.
package fakesoloist

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/coder/websocket"
)

// Server is a fake Soloist daemon. The zero value is not usable.
type Server struct {
	greeting [][]byte
	player   *player

	mu       sync.Mutex
	httpSrv  *http.Server
	ln       net.Listener
	addr     string
	conns    map[*websocket.Conn]struct{}
	connDone map[*websocket.Conn]chan struct{}
	count    atomic.Int64
}

// New builds a Server that replays lines (raw JSON frames) on connect.
func New(lines [][]byte) *Server {
	playback := []byte(`{"type":"playback_state","status":"paused","position":{"position_ms":0,"timestamp_ms":1700000000000,"speed":0},"volume":50,"is_active":false,"options":{"shuffle":false,"repeat":"off","playback_speed":1}}`)
	var queue, auth []byte
	s := &Server{
		conns:    make(map[*websocket.Conn]struct{}),
		connDone: make(map[*websocket.Conn]chan struct{}),
	}
	for _, line := range lines {
		line = append([]byte(nil), line...)
		s.greeting = append(s.greeting, line)
		var head struct {
			Type string `json:"type"`
		}
		if err := json.Unmarshal(line, &head); err != nil {
			continue
		}
		switch head.Type {
		case "playback_state":
			playback = line
		case "queue_changed":
			queue = line
		case "auth_state":
			auth = line
		}
	}
	// The real daemon always leads with auth_state; mirror that even when
	// fixtures are loaded in file order.
	var authFirst, rest [][]byte
	for _, line := range s.greeting {
		var head struct {
			Type string `json:"type"`
		}
		_ = json.Unmarshal(line, &head)
		if head.Type == "auth_state" {
			authFirst = append(authFirst, line)
		} else {
			rest = append(rest, line)
		}
	}
	s.greeting = append(authFirst, rest...)

	s.player = newPlayer(playback, queue, auth)
	return s
}

// FromDir loads every *.jsonl fixture under dir (lexical file order, lines
// in file order) and builds a Server from them.
func FromDir(dir string) (*Server, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, fmt.Errorf("fakesoloist: read fixtures: %w", err)
	}
	var files []string
	for _, e := range entries {
		if !e.IsDir() && strings.HasSuffix(e.Name(), ".jsonl") {
			files = append(files, filepath.Join(dir, e.Name()))
		}
	}
	sort.Strings(files)
	if len(files) == 0 {
		return nil, fmt.Errorf("fakesoloist: no *.jsonl fixtures in %s", dir)
	}
	var lines [][]byte
	for _, f := range files {
		data, err := os.ReadFile(f) // #nosec G304 -- fixtures dir is operator-chosen (test/dev server)
		if err != nil {
			return nil, fmt.Errorf("fakesoloist: read %s: %w", f, err)
		}
		for _, l := range strings.Split(string(data), "\n") {
			if l = strings.TrimSpace(l); l != "" {
				lines = append(lines, []byte(l))
			}
		}
	}
	return New(lines), nil
}

// Start begins listening on addr (e.g. "127.0.0.1:0" for a free port).
func (s *Server) Start(addr string) error {
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		return fmt.Errorf("fakesoloist: listen %s: %w", addr, err)
	}
	s.mu.Lock()
	s.ln = ln
	s.addr = ln.Addr().String()
	s.httpSrv = &http.Server{Handler: http.HandlerFunc(s.handle), ReadHeaderTimeout: 5 * time.Second}
	srv := s.httpSrv
	s.mu.Unlock()
	go func() { _ = srv.Serve(ln) }()
	return nil
}

// Addr returns the actual listen address (valid after Start).
func (s *Server) Addr() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.addr
}

// URL returns the ws:// URL for this server.
func (s *Server) URL() string { return "ws://" + s.Addr() }

// Connections reports how many clients have connected in total.
func (s *Server) Connections() int64 { return s.count.Load() }

// Kill abruptly drops live connections and stops listening, simulating a
// crashed daemon. Restart brings it back on the same address.
func (s *Server) Kill() {
	s.mu.Lock()
	srv, ln := s.httpSrv, s.ln
	s.httpSrv, s.ln = nil, nil
	s.mu.Unlock()
	// Stop listening first so a fast client can't reconnect mid-kill.
	if ln != nil {
		_ = ln.Close()
	}
	if srv != nil {
		_ = srv.Close()
	}
	s.mu.Lock()
	conns := make([]*websocket.Conn, 0, len(s.conns))
	for c := range s.conns {
		conns = append(conns, c)
	}
	s.mu.Unlock()
	for _, c := range conns {
		_ = c.CloseNow()
	}
}

// Restart starts listening again on the address last used by Start.
func (s *Server) Restart() error {
	if s.Addr() == "" {
		return fmt.Errorf("fakesoloist: Restart before Start")
	}
	return s.Start(s.Addr())
}

// Close shuts the server down permanently.
func (s *Server) Close() {
	s.Kill()
	s.mu.Lock()
	conns := make([]*websocket.Conn, 0, len(s.conns))
	for c := range s.conns {
		conns = append(conns, c)
	}
	s.mu.Unlock()
	for _, c := range conns {
		_ = c.CloseNow()
	}
}

func (s *Server) handle(w http.ResponseWriter, r *http.Request) {
	ws, err := websocket.Accept(w, r, &websocket.AcceptOptions{InsecureSkipVerify: true})
	if err != nil {
		return
	}
	s.count.Add(1)
	done := make(chan struct{})
	s.mu.Lock()
	s.conns[ws] = struct{}{}
	s.connDone[ws] = done
	s.mu.Unlock()
	defer func() {
		s.mu.Lock()
		delete(s.conns, ws)
		delete(s.connDone, ws)
		s.mu.Unlock()
		close(done)
		_ = ws.CloseNow()
	}()

	ctx := r.Context()
	for _, line := range s.greeting {
		if err := ws.Write(ctx, websocket.MessageText, line); err != nil {
			return
		}
	}
	for {
		_, data, err := ws.Read(ctx)
		if err != nil {
			return
		}
		s.onCommand(ctx, ws, data)
	}
}

func (s *Server) onCommand(ctx context.Context, ws *websocket.Conn, data []byte) {
	write := func(frame []byte) { _ = ws.Write(ctx, websocket.MessageText, frame) }
	var cmd command
	if err := json.Unmarshal(data, &cmd); err != nil || cmd.Type != "command" || cmd.Command == "" {
		write([]byte(`{"type":"error","message":"invalid JSON or missing required fields"}`))
		return
	}
	for _, frame := range s.player.apply(cmd, time.Now()) {
		write(frame)
	}
	if cmd.Command != "get_state" && cmd.Command != "get_queue" {
		write(resultFrame(cmd.Command))
	}
}

func resultFrame(command string) []byte {
	b, _ := json.Marshal(map[string]string{"type": "command_result", "command": command})
	return b
}
