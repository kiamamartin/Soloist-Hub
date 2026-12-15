// Command soloist-hub is the only intended client of the local Soloist daemon.
//
// See docs/architecture.md.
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
	case "token":
		return runToken(os.Stdout, clock.Real{}, args[1:])
	case "pair":
		return runPair(os.Stdout, clock.Real{}, args[1:])
	case "cert":
		return runCert(os.Stdout, clock.Real{}, args[1:])
	case "doctor":
		return runDoctor(os.Stdout, clock.Real{}, args[1:])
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
  soloist-hub serve [--ws 127.0.0.1:9090]        record history, run the HTTPS gateway
  soloist-hub doctor [--notify]                  check this installation
  soloist-hub cert init                          create the gateway's TLS certificate
  soloist-hub cert issue --name N [--out F.p12]  client certificate, for admin from another device
  soloist-hub cert list | cert revoke ID
  soloist-hub token create --name N [--scopes read] [--days 0]
  soloist-hub token list | token revoke ID
  soloist-hub pair --name N [--scopes read]      one-time login code
  soloist-hub history [--limit 20]               recent plays
  soloist-hub stats top [--days 30] [--by track|artist] [--limit 10]
  soloist-hub data export [--format csv|json]    all plays, to stdout
  soloist-hub data purge --yes                   delete all history

Scopes: read, control, volume, search, admin (comma separated).
Every command except watch accepts --db PATH
(default ~/.local/share/soloist-hub/hub.db); serve, doctor and cert init accept
--config PATH (default ~/.config/soloist-hub/config.toml).
`)
}
