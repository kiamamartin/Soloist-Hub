package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"syscall"

	"soloist-hub/internal/bus"
	"soloist-hub/internal/clock"
	"soloist-hub/internal/logger"
	"soloist-hub/internal/store"
	"soloist-hub/internal/upstream"
)

// runServe runs the hub in the foreground. Until the gateway lands (M3) it
// only records listening history and opens no listening socket.
func runServe(args []string) error {
	fs := flag.NewFlagSet("serve", flag.ContinueOnError)
	wsAddr := fs.String("ws", "127.0.0.1:9090", "Soloist WebSocket address (loopback only)")
	dbPath := dbFlag(fs)
	if err := fs.Parse(args); err != nil {
		return err
	}
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	log := slog.New(slog.NewJSONHandler(os.Stderr, nil))

	st, err := store.Open(ctx, *dbPath)
	if err != nil {
		return err
	}
	defer func() { _ = st.Close() }()
	unlock, err := lockFile(*dbPath + ".lock")
	if err != nil {
		return err
	}
	defer unlock()

	b := bus.New()
	defer b.Close()
	client, err := upstream.New(upstream.Config{URL: *wsAddr, Bus: b, Clock: clock.Real{}, Logger: log})
	if err != nil {
		return err
	}
	history := logger.New(b, st, clock.Real{}, log)
	done := make(chan struct{})
	go func() {
		defer close(done)
		_ = history.Run(ctx)
	}()
	log.Info("recording listening history")
	err = client.Run(ctx)
	stop()
	<-done // the final checkpoint needs the store open
	if errors.Is(err, context.Canceled) {
		return nil
	}
	return err
}

// lockFile stops a second hub from logging every play twice. The kernel
// releases the lock when the process exits, however it exits.
func lockFile(path string) (unlock func(), err error) {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0o600) // #nosec G304 -- operator-chosen path
	if err != nil {
		return nil, fmt.Errorf("serve: open lock: %w", err)
	}
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil { // #nosec G115 -- fds are small
		_ = f.Close()
		return nil, fmt.Errorf("serve: another soloist-hub is already using this database: %w", err)
	}
	return func() { _ = f.Close() }, nil
}
