// Command soloist-hub is the only intended client of the local Soloist daemon.
//
// Further subcommands land per milestone: token/pair/cert (M3), doctor (M6).
// See docs/milestones.md.
package main

import (
	"errors"
	"flag"
	"fmt"
	"os"

	"soloist-hub/internal/clock"
)

var version = "0.0.0-dev"

func main() {
	if err := run(os.Args[1:]); err != nil && !errors.Is(err, flag.ErrHelp) {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run(args []string) error {
	if len(args) == 0 {
		usage()
		return nil
	}
	switch args[0] {
	case "--version", "-version", "version":
		fmt.Println("soloist-hub", version)
		return nil
	case "--help", "-h", "help":
		usage()
		return nil
	case "watch":
		return runWatch(args[1:])
	case "serve":
		return runServe(args[1:])
	case "history":
		return runHistory(os.Stdout, args[1:])
	case "stats":
		return runStats(os.Stdout, clock.Real{}, args[1:])
	case "data":
		return runData(os.Stdout, args[1:])
	default:
		usage()
		return fmt.Errorf("unknown command %q", args[0])
	}
}

func usage() {
	fmt.Print(`soloist-hub — control room for a local Spotify Soloist daemon

Usage:
  soloist-hub --version
  soloist-hub --help
  soloist-hub watch [--ws 127.0.0.1:9090]        live view of playback
  soloist-hub serve [--ws 127.0.0.1:9090]        record listening history
  soloist-hub history [--limit 20]               recent plays
  soloist-hub stats top [--days 30] [--by track|artist] [--limit 10]
  soloist-hub data export [--format csv|json]    all plays, to stdout
  soloist-hub data purge --yes                   delete all history

serve, history, stats and data accept --db PATH
(default ~/.local/share/soloist-hub/hub.db).
`)
}
