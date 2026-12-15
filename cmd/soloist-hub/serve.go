package main

import (
	"context"
	"crypto/tls"
	"errors"
	"flag"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"os/signal"
	"path/filepath"
	"sync"
	"syscall"
	"time"

	"soloist-hub/internal/api"
	"soloist-hub/internal/audit"
	"soloist-hub/internal/auth"
	"soloist-hub/internal/bus"
	"soloist-hub/internal/clock"
	"soloist-hub/internal/config"
	"soloist-hub/internal/health"
	"soloist-hub/internal/logger"
	"soloist-hub/internal/logx"
	"soloist-hub/internal/state"
	"soloist-hub/internal/store"
	"soloist-hub/internal/upstream"
	"soloist-hub/internal/webapi"
	"soloist-hub/web"
)

// pruneEvery is how often old audit entries and dead sessions are deleted and
// the installed Soloist build is looked up again.
const pruneEvery = 6 * time.Hour

// runServe runs the hub in the foreground: the listening logger, and the
// HTTPS gateway once `cert init` has been run.
func runServe(args []string) error {
	flags := flag.NewFlagSet("serve", flag.ContinueOnError)
	wsAddr := flags.String("ws", "127.0.0.1:9090", "Soloist WebSocket address (loopback only)")
	dbPath, cfgPath := dbFlag(flags), configFlag(flags)
	soloistBin := flags.String("soloist-bin", defaultSoloistBin(), "Soloist binary, to read its build date")
	if err := flags.Parse(args); err != nil {
		return err
	}
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	log := slog.New(slog.NewJSONHandler(os.Stderr, nil))

	cfg, err := config.Load(*cfgPath)
	if err != nil {
		return err
	}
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
	live := state.New(clock.Real{})
	live.Attach(b)
	history := logger.New(b, st, clock.Real{}, log)

	var wg sync.WaitGroup
	defer wg.Wait() // the logger's final checkpoint needs the store open
	defer stop()
	wg.Go(func() { _ = history.Run(ctx) })
	wg.Go(func() { _ = live.Run(ctx) })
	wg.Go(func() { _ = client.Run(ctx) })
	log.Info("recording listening history")

	paths := auth.Certs(tlsDir(*dbPath))
	cert, err := tls.LoadX509KeyPair(paths.Server, paths.ServerKey)
	if errors.Is(err, os.ErrNotExist) {
		log.Warn("gateway disabled: no TLS certificate; run `soloist-hub cert init` and restart")
		<-ctx.Done()
		return nil
	}
	if err != nil {
		return fmt.Errorf("serve: load TLS certificate: %w", err)
	}
	clientCAs, err := auth.ClientCAs(tlsDir(*dbPath))
	if err != nil {
		return fmt.Errorf("serve: %w", err)
	}
	if time.Until(cert.Leaf.NotAfter) < auth.CertWarning {
		log.Warn("TLS certificate expires soon; run `soloist-hub cert init` and restart", "expires", cert.Leaf.NotAfter)
	}
	dashboard, err := fs.Sub(web.Dist, "dist")
	if err != nil {
		return fmt.Errorf("serve: dashboard: %w", err)
	}
	spotify, err := webapi.New(ctx, webapi.Config{
		ClientID: cfg.SpotifyClientID, RedirectURI: cfg.RedirectURI(), Vault: st, Clock: clock.Real{},
		KeyFile: filepath.Join(filepath.Dir(*dbPath), "webapi.key"),
	})
	if err != nil {
		log.Warn("search needs to be connected to Spotify again", "err", logx.RedactValue(err))
	}
	gateway := api.New(api.Config{
		Hosts: cfg.Hosts(), MaxVolume: cfg.MaxVolume, Version: version,
		Store: st, State: live, Bus: b, Soloist: client, Clock: clock.Real{}, Logger: log, Dashboard: dashboard, Spotify: spotify,
	})
	wg.Go(func() { housekeeping(ctx, st, gateway, *soloistBin, log) })
	log.Info("gateway listening", "addr", cfg.Listen)
	return gateway.Run(ctx, cfg.Listen, cert, clientCAs)
}

func housekeeping(ctx context.Context, st *store.Store, gateway *api.Server, soloistBin string, log *slog.Logger) {
	ticker := time.NewTicker(pruneEvery)
	defer ticker.Stop()
	for {
		now := time.Now()
		if err := st.Prune(ctx, now, now.Add(-audit.Retention)); err != nil && ctx.Err() == nil {
			log.Error("prune failed", "err", logx.RedactValue(err))
		}
		if build, err := health.ReadBuild(ctx, soloistBin); err == nil {
			gateway.SetBuild(build)
			if level := build.Level(now); level != "ok" {
				log.Warn("Soloist build needs replacing", "level", level, "expires", build.ExpiresAt())
			}
		} else if ctx.Err() == nil {
			log.Warn("can't read the Soloist build date", "err", logx.RedactValue(err))
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

func defaultSoloistBin() string {
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".local", "bin", "soloist")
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
