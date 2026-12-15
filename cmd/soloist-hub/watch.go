package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"soloist-hub/internal/bus"
	"soloist-hub/internal/clock"
	"soloist-hub/internal/state"
	"soloist-hub/internal/upstream"
)

// runWatch is a fancier `soloist ctl trace`: a live terminal view of the
// mirrored Soloist state (position interpolated between snapshots).
func runWatch(args []string) error {
	fs := flag.NewFlagSet("watch", flag.ContinueOnError)
	wsAddr := fs.String("ws", "127.0.0.1:9090", "Soloist WebSocket address (loopback only)")
	if err := fs.Parse(args); err != nil {
		return err
	}

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	b := bus.New()
	defer b.Close()
	store := state.New(clock.Real{})
	client, err := upstream.New(upstream.Config{URL: *wsAddr, Bus: b, Clock: clock.Real{}})
	if err != nil {
		return err
	}

	store.Attach(b)
	go func() { _ = store.Run(ctx) }()
	go func() { _ = client.Run(ctx) }()

	clear := isTerminal(os.Stdout)
	ticker := time.NewTicker(500 * time.Millisecond)
	defer ticker.Stop()
	for {
		renderWatch(os.Stdout, store.Snapshot(), clear)
		select {
		case <-ctx.Done():
			return nil
		case <-ticker.C:
		}
	}
}

func isTerminal(f *os.File) bool {
	fi, err := f.Stat()
	return err == nil && fi.Mode()&os.ModeCharDevice != 0
}

// renderWatch draws one snapshot. clear requests an ANSI home+clear first
// (terminal only; pipes get plain appended blocks).
func renderWatch(w io.Writer, snap state.Snapshot, clear bool) {
	var b strings.Builder
	if clear {
		b.WriteString("\033[H\033[2J")
	}
	conn := "reconnecting…"
	if snap.Connected {
		conn = "connected"
	}
	fmt.Fprintf(&b, "soloist-hub watch — %s\n", conn)
	if snap.Playback == nil || snap.Playback.Item == nil {
		b.WriteString("\nNothing playing. Start something from any Spotify app.\n")
		_, _ = fmt.Fprint(w, b.String())
		return
	}
	pb := snap.Playback
	icon := "❚❚"
	if snap.Playing {
		icon = "▶"
	}
	artists := make([]string, 0, len(pb.Item.Creators))
	for _, c := range pb.Item.Creators {
		artists = append(artists, c.Name)
	}
	fmt.Fprintf(&b, "\n%s %s — %s\n", icon, pb.Item.Name, strings.Join(artists, ", "))
	if pb.Item.AlbumName != "" {
		fmt.Fprintf(&b, "%s\n", pb.Item.AlbumName)
	}
	fmt.Fprintf(&b, "%s / %s   volume %d   shuffle %s   repeat %s\n",
		fmtDuration(snap.PositionMS), fmtDuration(pb.Item.DurationMS), pb.Volume,
		onOff(pb.Options.Shuffle), emptyDash(pb.Options.Repeat))
	if pb.Context != nil && pb.Context.Name != "" {
		fmt.Fprintf(&b, "context: %s\n", pb.Context.Name)
	}
	if len(snap.Queue.Upcoming) > 0 {
		b.WriteString("\nUp next:\n")
		for i, e := range snap.Queue.Upcoming {
			if i >= 5 {
				break
			}
			name := "(unknown item)"
			if e.Item != nil {
				creators := make([]string, 0, len(e.Item.Creators))
				for _, c := range e.Item.Creators {
					creators = append(creators, c.Name)
				}
				name = e.Item.Name
				if len(creators) > 0 {
					name += " — " + strings.Join(creators, ", ")
				}
			}
			fmt.Fprintf(&b, " %d. %s\n", i+1, name)
		}
	}
	_, _ = fmt.Fprint(w, b.String())
}

func fmtDuration(ms int64) string {
	if ms < 0 {
		ms = 0
	}
	s := ms / 1000
	return fmt.Sprintf("%02d:%02d", s/60, s%60)
}

func onOff(b bool) string {
	if b {
		return "on"
	}
	return "off"
}

func emptyDash(s string) string {
	if s == "" {
		return "off"
	}
	return s
}
