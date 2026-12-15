// Command soloist-hub is the only intended client of the local Soloist daemon.
//
// Subcommands land per milestone: stats/history/data (M2),
// serve/token/pair/cert (M3), doctor (M6). See docs/milestones.md.
package main

import (
	"fmt"
	"os"
)

var version = "0.0.0-dev"

func main() {
	if err := run(os.Args[1:]); err != nil {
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
  soloist-hub watch [--ws 127.0.0.1:9090]

Subcommands serve, token, pair, cert, doctor, stats, history and data
arrive in later milestones; see docs/milestones.md.
`)
}
