package main

import (
	"bufio"
	"context"
	"crypto/sha256"
	"crypto/tls"
	"encoding/hex"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"net/netip"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"soloist-hub/internal/auth"
	"soloist-hub/internal/clock"
	"soloist-hub/internal/config"
	"soloist-hub/internal/health"
)

const (
	levelOK   = "ok"
	levelWarn = "warn"
	levelFail = "FAIL"
)

// Highest acceptable `systemd-analyze security` exposure, 0 to 10. Soloist is
// closed source and gets the looser sandbox it is known to run in.
var maxExposure = map[string]float64{"soloist-hub.service": 2, "soloist.service": 8.5}

type finding struct{ level, check, detail string }

// doctor inspects this installation. It only reads.
type doctor struct {
	clock     clock.Clock
	ws        string // Soloist's address
	dbPath    string
	cfgPath   string
	bin       string // Soloist binary
	envFile   string // Soloist API key file
	procNet   string
	run       func(ctx context.Context, name string, args ...string) (string, error)
	readBuild func(ctx context.Context, bin string) (health.Build, error)
}

// runDoctor implements: doctor [--notify]
func runDoctor(w io.Writer, clk clock.Clock, args []string) error {
	home, err := os.UserHomeDir()
	if err != nil {
		return fmt.Errorf("doctor: %w", err)
	}
	d := doctor{
		clock: clk, envFile: filepath.Join(home, ".config", "soloist", "soloist.env"), procNet: "/proc/net",
		run: runTool, readBuild: health.ReadBuild,
	}
	fs := flag.NewFlagSet("doctor", flag.ContinueOnError)
	notify := fs.Bool("notify", false, "also send problems to the desktop, and to ntfy_url if set")
	fs.StringVar(&d.ws, "ws", "127.0.0.1:9090", "Soloist WebSocket address")
	fs.StringVar(&d.bin, "soloist-bin", defaultSoloistBin(), "Soloist binary")
	db, cfg := dbFlag(fs), configFlag(fs)
	if err := fs.Parse(args); err != nil {
		return err
	}
	d.dbPath, d.cfgPath = *db, *cfg
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()

	conf, findings := d.check(ctx)
	var problems []string
	failed := 0
	for _, f := range findings {
		_, _ = fmt.Fprintf(w, "%-4s  %-12s  %s\n", f.level, f.check, f.detail)
		if f.level != levelOK {
			problems = append(problems, f.check+": "+f.detail)
		}
		if f.level == levelFail {
			failed++
		}
	}
	if *notify {
		// The timer's job is to deliver: only failing to do so is an error.
		if len(problems) == 0 {
			return nil
		}
		return d.notify(ctx, conf.NtfyURL, strings.Join(problems, "\n"))
	}
	if failed > 0 {
		return fmt.Errorf("doctor: %d of %d checks failed", failed, len(findings))
	}
	return nil
}

func runTool(ctx context.Context, name string, args ...string) (string, error) {
	out, err := exec.CommandContext(ctx, name, args...).Output() // #nosec G204 -- constant names, fixed arguments
	return string(out), err
}

func (d doctor) check(ctx context.Context) (config.Config, []finding) {
	conf, err := config.Load(d.cfgPath)
	if err != nil {
		return config.Config{}, []finding{{levelFail, "config", err.Error()}}
	}
	out := []finding{d.build(ctx), d.hash()}
	for _, unit := range []string{"soloist.service", "soloist-hub.service"} {
		out = append(out, d.active(ctx, unit), d.sandbox(ctx, unit))
	}
	return conf, append(out, d.soloistPort(), d.gatewayPort(conf.Listen), d.certificate(), d.permissions(conf))
}

// build reports how long the installed Soloist still works.
func (d doctor) build(ctx context.Context) finding {
	const check = "soloist"
	b, err := d.readBuild(ctx, d.bin)
	var exit *exec.ExitError
	if errors.As(err, &exit) && exit.ExitCode() == 10 {
		return finding{levelFail, check, "the build has expired; install a new one"}
	}
	if err != nil {
		return finding{levelFail, check, "can't read the version of " + d.bin}
	}
	now := d.clock.Now()
	days := int(b.ExpiresAt().Sub(now).Hours() / 24)
	detail := fmt.Sprintf("%s expires on %s, in %d days", b.Version, b.ExpiresAt().Local().Format("2006-01-02"), days)
	switch b.Level(now) {
	case "ok":
		return finding{levelOK, check, detail}
	case "warning":
		return finding{levelWarn, check, detail + "; install a new one"}
	case "expired":
		return finding{levelFail, check, b.Version + " has expired; install a new one"}
	default:
		return finding{levelFail, check, detail + "; install a new one"}
	}
}

// hash compares the binary with the log that scripts/verify-soloist.sh keeps.
func (d doctor) hash() finding {
	const check = "binary hash"
	f, err := os.Open(d.bin)
	if err != nil {
		return finding{levelFail, check, "can't read " + d.bin}
	}
	defer func() { _ = f.Close() }()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return finding{levelFail, check, "can't read " + d.bin}
	}
	log, err := os.ReadFile(filepath.Join(filepath.Dir(d.dbPath), "soloist-hashes.log"))
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return finding{levelFail, check, "can't read soloist-hashes.log"}
	}
	for line := range strings.Lines(string(log)) {
		if sum, _, _ := strings.Cut(line, " "); sum == hex.EncodeToString(h.Sum(nil)) {
			return finding{levelOK, check, "matches soloist-hashes.log"}
		}
	}
	return finding{
		levelWarn, check,
		"not in soloist-hashes.log; if you installed this build yourself, run scripts/verify-soloist.sh " + d.bin,
	}
}

func (d doctor) active(ctx context.Context, unit string) finding {
	out, _ := d.run(ctx, "systemctl", "--user", "is-active", unit) // fails when inactive
	switch state := strings.TrimSpace(out); state {
	case "active":
		return finding{levelOK, "service", unit + " is running"}
	case "":
		return finding{levelWarn, "service", "can't ask systemd about " + unit}
	default:
		return finding{levelFail, "service", unit + " is " + state}
	}
}

var exposure = regexp.MustCompile(`Overall exposure level for \S+: (\d+(?:\.\d+)?)`)

func (d doctor) sandbox(ctx context.Context, unit string) finding {
	const check = "sandbox"
	out, _ := d.run(ctx, "systemd-analyze", "--user", "security", "--no-pager", unit)
	m := exposure.FindStringSubmatch(out)
	if m == nil {
		return finding{levelWarn, check, "can't score " + unit}
	}
	score, _ := strconv.ParseFloat(m[1], 64) // matched as a number
	detail := fmt.Sprintf("%s exposure %s of 10, limit %g", unit, m[1], maxExposure[unit])
	if score > maxExposure[unit] {
		return finding{levelWarn, check, detail + "; compare the unit with deploy/systemd"}
	}
	return finding{levelOK, check, detail}
}

// soloistPort fails if the unauthenticated WebSocket is reachable from outside.
func (d doctor) soloistPort() finding {
	const check = "soloist port"
	want, err := netip.ParseAddrPort(d.ws)
	if err != nil {
		return finding{levelFail, check, "--ws must be IP:PORT"}
	}
	addrs, err := d.listeners(want.Port())
	if err != nil {
		return finding{levelWarn, check, "can't read open ports"}
	}
	for _, a := range addrs {
		if !a.IsLoopback() {
			return finding{levelFail, check, fmt.Sprintf("port %d is open to the network and has no login; start Soloist with -w 127.0.0.1:%d", want.Port(), want.Port())}
		}
	}
	if len(addrs) == 0 {
		return finding{levelWarn, check, fmt.Sprintf("nothing listens on port %d", want.Port())}
	}
	return finding{levelOK, check, fmt.Sprintf("%d is open on this machine only", want.Port())}
}

func (d doctor) gatewayPort(listen string) finding {
	const check = "gateway port"
	want, err := netip.ParseAddrPort(listen)
	if err != nil {
		return finding{levelFail, check, "listen must be IP:PORT"} // config.Load checked it
	}
	addrs, err := d.listeners(want.Port())
	if err != nil {
		return finding{levelWarn, check, "can't read open ports"}
	}
	if len(addrs) == 0 {
		return finding{levelWarn, check, fmt.Sprintf("nothing listens on port %d", want.Port())}
	}
	open := slices.ContainsFunc(addrs, func(a netip.Addr) bool { return !a.IsLoopback() })
	switch {
	case open && want.Addr().IsLoopback():
		return finding{levelFail, check, fmt.Sprintf("%d is open to the network, but config.toml says this machine only; restart the hub", want.Port())}
	case open:
		return finding{levelOK, check, fmt.Sprintf("%d is open to the network, as configured", want.Port())}
	default:
		return finding{levelOK, check, fmt.Sprintf("%d is open on this machine only", want.Port())}
	}
}

// listeners returns the addresses that accept TCP connections on port.
func (d doctor) listeners(port uint16) ([]netip.Addr, error) {
	var out []netip.Addr
	for _, name := range []string{"tcp", "tcp6"} {
		f, err := os.Open(filepath.Join(d.procNet, name)) // #nosec G304 -- /proc/net
		if errors.Is(err, os.ErrNotExist) && name == "tcp6" {
			continue // IPv6 is off
		}
		if err != nil {
			return nil, err
		}
		lines := bufio.NewScanner(f)
		for lines.Scan() {
			// sl local_address rem_address st …; state 0A is LISTEN
			fields := strings.Fields(lines.Text())
			if len(fields) < 4 || fields[3] != "0A" {
				continue
			}
			if a, p, ok := parseProcAddr(fields[1]); ok && p == port {
				out = append(out, a)
			}
		}
		if err := errors.Join(lines.Err(), f.Close()); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// parseProcAddr reads the kernel's HEXADDR:HEXPORT, where the address is made
// of little-endian 32-bit words.
func parseProcAddr(s string) (netip.Addr, uint16, bool) {
	host, port, _ := strings.Cut(s, ":")
	p, err := strconv.ParseUint(port, 16, 16)
	raw, err2 := hex.DecodeString(host)
	if err != nil || err2 != nil || len(raw)%4 != 0 {
		return netip.Addr{}, 0, false
	}
	for word := range slices.Chunk(raw, 4) {
		slices.Reverse(word)
	}
	a, ok := netip.AddrFromSlice(raw)
	return a.Unmap(), uint16(p), ok
}

func (d doctor) certificate() finding {
	const check = "certificate"
	p := auth.Certs(tlsDir(d.dbPath))
	cert, err := tls.LoadX509KeyPair(p.Server, p.ServerKey)
	if errors.Is(err, os.ErrNotExist) {
		return finding{levelWarn, check, "none yet, so the gateway is off; run soloist-hub cert init"}
	}
	if err != nil {
		return finding{levelFail, check, "can't load the gateway's certificate"}
	}
	left := cert.Leaf.NotAfter.Sub(d.clock.Now())
	detail := "valid until " + cert.Leaf.NotAfter.Local().Format("2006-01-02")
	switch {
	case left <= 0:
		return finding{levelFail, check, "expired; run soloist-hub cert init and restart"}
	case left < auth.CertWarning:
		return finding{levelWarn, check, detail + "; run soloist-hub cert init and restart"}
	}
	return finding{levelOK, check, detail}
}

// permissions checks that nobody else can read the files holding secrets.
func (d doctor) permissions(conf config.Config) finding {
	dir, certs := filepath.Dir(d.dbPath), auth.Certs(tlsDir(d.dbPath))
	files := []string{d.dbPath, certs.CAKey, certs.ServerKey, filepath.Join(dir, "webapi.key"), d.envFile}
	if conf.NtfyURL != "" {
		files = append(files, d.cfgPath)
	}
	var open []string
	for _, f := range files {
		if fi, err := os.Stat(f); err == nil && fi.Mode().Perm()&0o077 != 0 {
			open = append(open, f)
		}
	}
	if len(open) > 0 {
		return finding{levelFail, "permissions", "other users can read secrets; run chmod 600 " + strings.Join(open, " ")}
	}
	return finding{levelOK, "permissions", "secret files are private"}
}

// notify shows the problems on the desktop and posts them to ntfy. One
// working channel is enough: a headless machine has no desktop.
func (d doctor) notify(ctx context.Context, ntfyURL, text string) error {
	const title = "soloist-hub needs attention"
	_, err := d.run(ctx, "notify-send", "--app-name=soloist-hub", "--urgency=critical", "--", title, text)
	if err != nil {
		err = fmt.Errorf("doctor: notify-send: %w", err)
	}
	if ntfyURL == "" {
		return err
	}
	if ntfyErr := postNtfy(ctx, http.DefaultTransport, ntfyURL, title, text); ntfyErr != nil {
		return errors.Join(err, ntfyErr)
	}
	return nil
}

// postNtfy never mentions the URL in errors, because it works like a password.
func postNtfy(ctx context.Context, rt http.RoundTripper, topic, title, text string) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, topic, strings.NewReader(text))
	if err != nil {
		return errors.New("doctor: ntfy_url is not usable")
	}
	req.Header.Set("Title", title)
	client := &http.Client{
		Transport: rt, Timeout: 10 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	resp, err := client.Do(req)
	if err != nil {
		var ue *url.Error
		if errors.As(err, &ue) {
			err = ue.Err
		}
		return fmt.Errorf("doctor: ntfy: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("doctor: ntfy answered %d", resp.StatusCode)
	}
	return nil
}
