package main

import (
	"context"
	"crypto/sha256"
	"crypto/tls"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"text/tabwriter"
	"time"

	"soloist-hub/internal/audit"
	"soloist-hub/internal/auth"
	"soloist-hub/internal/clock"
	"soloist-hub/internal/config"
	"soloist-hub/internal/store"
)

func configFlag(fs *flag.FlagSet) *string {
	return fs.String("config", config.Path(), "config file")
}

func tlsDir(dbPath string) string { return filepath.Join(filepath.Dir(dbPath), "tls") }

// auditCLI records an admin action taken on the host itself.
func auditCLI(ctx context.Context, st *store.Store, clk clock.Clock, action, target, args string) {
	audit.New(st, clk, slog.Default()).Write(ctx, store.AuditEntry{
		Actor: "cli", ActorKind: "cli", Action: action, Target: target, ArgsJSON: args, Result: "ok",
	}, 0)
}

// runToken implements: token create | list | revoke
func runToken(w io.Writer, clk clock.Clock, args []string) error {
	const usage = "usage: soloist-hub token create --name NAME [--scopes read,control] [--days N] | token list | token revoke ID"
	if len(args) == 0 {
		return errors.New(usage)
	}
	fs := flag.NewFlagSet("token "+args[0], flag.ContinueOnError)
	db := dbFlag(fs)
	switch args[0] {
	case "create":
		name := fs.String("name", "", "what the token is for, such as phone")
		scopes := fs.String("scopes", auth.ScopeRead, "comma-separated scopes")
		days := fs.Int("days", 0, "days until it expires; 0 = never")
		if err := fs.Parse(args[1:]); err != nil {
			return err
		}
		return withStore(*db, func(ctx context.Context, st *store.Store) error {
			t, secret, err := auth.New(st, clk).CreateToken(ctx, *name, *scopes, time.Duration(*days)*24*time.Hour)
			if err != nil {
				return err
			}
			auditCLI(ctx, st, clk, "admin.tokens.create", strconv.FormatInt(t.ID, 10), fmt.Sprintf(`{"scopes":%q}`, t.Scopes))
			_, err = fmt.Fprintf(w, "Token %d (%s), scopes: %s\n\n  %s\n\nCopy it now; it is not shown again.\n", t.ID, t.Name, t.Scopes, secret)
			return err
		})
	case "list":
		if err := fs.Parse(args[1:]); err != nil {
			return err
		}
		return withStore(*db, func(ctx context.Context, st *store.Store) error {
			tokens, err := st.Tokens(ctx)
			if err != nil {
				return err
			}
			tw := tabwriter.NewWriter(w, 0, 0, 2, ' ', 0)
			_, _ = fmt.Fprintln(tw, "ID\tNAME\tSCOPES\tLAST USED\tSTATUS")
			for _, t := range tokens {
				used := "never"
				if !t.LastUsedAt.IsZero() {
					used = t.LastUsedAt.Local().Format("2006-01-02 15:04")
				}
				_, _ = fmt.Fprintf(tw, "%d\t%s\t%s\t%s\t%s\n", t.ID, t.Name, t.Scopes, used, tokenStatus(t, clk.Now()))
			}
			return tw.Flush()
		})
	case "revoke":
		if err := fs.Parse(args[1:]); err != nil {
			return err
		}
		id, err := strconv.ParseInt(fs.Arg(0), 10, 64)
		if err != nil || fs.NArg() != 1 {
			return errors.New("usage: soloist-hub token revoke [--db PATH] ID")
		}
		return withStore(*db, func(ctx context.Context, st *store.Store) error {
			if err := st.RevokeToken(ctx, id, clk.Now()); errors.Is(err, store.ErrNotFound) {
				return fmt.Errorf("no active token with ID %d", id)
			} else if err != nil {
				return err
			}
			auditCLI(ctx, st, clk, "admin.tokens.revoke", fs.Arg(0), "")
			_, err := fmt.Fprintf(w, "Token %d revoked; its sessions are closed.\n", id)
			return err
		})
	default:
		return errors.New(usage)
	}
}

func tokenStatus(t store.Token, now time.Time) string {
	switch {
	case !t.RevokedAt.IsZero():
		return "revoked"
	case t.ExpiresAt.IsZero():
		return "active"
	case !t.ExpiresAt.After(now):
		return "expired"
	default:
		return "active until " + t.ExpiresAt.Local().Format("2006-01-02")
	}
}

// runPair implements: pair --name NAME [--scopes read]
func runPair(w io.Writer, clk clock.Clock, args []string) error {
	fs := flag.NewFlagSet("pair", flag.ContinueOnError)
	name := fs.String("name", "", "the device being paired")
	scopes := fs.String("scopes", auth.ScopeRead, "comma-separated scopes")
	db := dbFlag(fs)
	if err := fs.Parse(args); err != nil {
		return err
	}
	return withStore(*db, func(ctx context.Context, st *store.Store) error {
		code, expires, err := auth.New(st, clk).CreatePairingCode(ctx, *name, *scopes)
		if err != nil {
			return err
		}
		auditCLI(ctx, st, clk, "admin.pairing.create", *name, fmt.Sprintf(`{"scopes":%q}`, *scopes))
		_, err = fmt.Fprintf(w, "Pairing code: %s\nWorks once, until %s.\n", code, expires.Local().Format("15:04:05"))
		return err
	})
}

// runCert implements: cert init | issue | list | revoke
func runCert(w io.Writer, clk clock.Clock, args []string) error {
	if len(args) > 0 {
		switch args[0] {
		case "init":
			return runCertInit(w, clk, args)
		case "issue":
			return runCertIssue(w, clk, args)
		case "list":
			return runCertList(w, clk, args)
		case "revoke":
			return runCertRevoke(w, clk, args)
		}
	}
	return errors.New("usage: soloist-hub cert init | cert issue --name NAME [--out FILE.p12] | cert list | cert revoke ID")
}

// runCertIssue makes a client certificate, which admin needs when used from
// another device.
func runCertIssue(w io.Writer, clk clock.Clock, args []string) error {
	fs := flag.NewFlagSet("cert issue", flag.ContinueOnError)
	name := fs.String("name", "", "the device it is for, such as phone")
	out := fs.String("out", "soloist-hub-client.p12", "file to create")
	db := dbFlag(fs)
	if err := fs.Parse(args[1:]); err != nil {
		return err
	}
	return withStore(*db, func(ctx context.Context, st *store.Store) error {
		cert, password, err := auth.IssueClient(ctx, tlsDir(*db), *name, *out, clk.Now())
		if err != nil {
			return err
		}
		id, err := st.AddClientCert(ctx, cert)
		if err != nil {
			return errors.Join(err, os.Remove(*out))
		}
		auditCLI(ctx, st, clk, "admin.cert.issue", strconv.FormatInt(id, 10), "")
		_, err = fmt.Fprintf(w, "Client certificate %d (%s), valid until %s.\nFile:     %s\nPassword: %s\n\nThe password is not shown again. Install the file on the device, then delete it here.\n",
			id, cert.Name, cert.NotAfter.Local().Format("2006-01-02"), *out, password)
		return err
	})
}

func runCertList(w io.Writer, clk clock.Clock, args []string) error {
	fs := flag.NewFlagSet("cert list", flag.ContinueOnError)
	db := dbFlag(fs)
	if err := fs.Parse(args[1:]); err != nil {
		return err
	}
	return withStore(*db, func(ctx context.Context, st *store.Store) error {
		certs, err := st.ClientCerts(ctx)
		if err != nil {
			return err
		}
		tw := tabwriter.NewWriter(w, 0, 0, 2, ' ', 0)
		_, _ = fmt.Fprintln(tw, "ID\tNAME\tSTATUS")
		for _, c := range certs {
			// Certificates expire and get revoked just like tokens.
			_, _ = fmt.Fprintf(tw, "%d\t%s\t%s\n", c.ID, c.Name, tokenStatus(store.Token{ExpiresAt: c.NotAfter, RevokedAt: c.RevokedAt}, clk.Now()))
		}
		return tw.Flush()
	})
}

func runCertRevoke(w io.Writer, clk clock.Clock, args []string) error {
	fs := flag.NewFlagSet("cert revoke", flag.ContinueOnError)
	db := dbFlag(fs)
	if err := fs.Parse(args[1:]); err != nil {
		return err
	}
	id, err := strconv.ParseInt(fs.Arg(0), 10, 64)
	if err != nil || fs.NArg() != 1 {
		return errors.New("usage: soloist-hub cert revoke [--db PATH] ID")
	}
	return withStore(*db, func(ctx context.Context, st *store.Store) error {
		if err := st.RevokeClientCert(ctx, id, clk.Now()); errors.Is(err, store.ErrNotFound) {
			return fmt.Errorf("no active certificate with ID %d", id)
		} else if err != nil {
			return err
		}
		auditCLI(ctx, st, clk, "admin.cert.revoke", fs.Arg(0), "")
		_, err := fmt.Fprintf(w, "Certificate %d revoked.\n", id)
		return err
	})
}

// runCertInit creates or renews the gateway's own certificate.
func runCertInit(w io.Writer, clk clock.Clock, args []string) error {
	fs := flag.NewFlagSet("cert init", flag.ContinueOnError)
	db, cfgPath := dbFlag(fs), configFlag(fs)
	if err := fs.Parse(args[1:]); err != nil {
		return err
	}
	cfg, err := config.Load(*cfgPath)
	if err != nil {
		return err
	}
	dir := tlsDir(*db)
	newCA, err := auth.InitCerts(dir, cfg.Hosts(), clk.Now())
	if err != nil {
		return err
	}
	p := auth.Certs(dir)
	ca, err := tls.LoadX509KeyPair(p.CA, p.CAKey)
	if err != nil {
		return fmt.Errorf("cert init: %w", err)
	}
	if err := withStore(*db, func(ctx context.Context, st *store.Store) error {
		auditCLI(ctx, st, clk, "admin.cert.init", strings.Join(cfg.Hosts(), " "), fmt.Sprintf(`{"new_ca":%t}`, newCA))
		return nil
	}); err != nil {
		return err
	}
	if newCA {
		_, _ = fmt.Fprintln(w, "Created a private CA.")
	}
	_, err = fmt.Fprintf(w, "Server certificate issued for: %s\nCA certificate: %s\nCA SHA-256: %X\nInstall the CA certificate (never a .key file) on devices that should trust the hub.\nRestart the hub to use the new certificate.\n",
		strings.Join(cfg.Hosts(), ", "), p.CA, sha256.Sum256(ca.Certificate[0]))
	return err
}
