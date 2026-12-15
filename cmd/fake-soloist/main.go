// Command fake-soloist serves a fake Soloist WebSocket (fixtures replayed
// on connect) for local work without Spotify: make fake-soloist, then point
// soloist-hub at it with `watch --ws 127.0.0.1:19090`.
package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"syscall"

	"soloist-hub/internal/upstream/fakesoloist"
)

func main() {
	addr := flag.String("addr", "127.0.0.1:19090", "listen address (loopback)")
	fixtures := flag.String("fixtures", "internal/upstream/fixtures", "directory of *.jsonl fixtures")
	flag.Parse()

	srv, err := fakesoloist.FromDir(*fixtures)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	if err := srv.Start(*addr); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	defer srv.Close()
	fmt.Printf("fake Soloist listening on %s (fixtures: %s)\n", srv.URL(), *fixtures)

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	<-ctx.Done()
}
