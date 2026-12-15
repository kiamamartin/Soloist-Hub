// Package config loads and validates the hub's TOML configuration. A missing
// file means defaults. See docs/architecture.md §5.
package config

import (
	"errors"
	"fmt"
	"io/fs"
	"net"
	"net/netip"
	"net/url"
	"os"
	"regexp"
	"strings"

	"github.com/BurntSushi/toml"
)

// Config is the hub configuration.
type Config struct {
	// Listen is the gateway address; loopback unless LAN access is wanted.
	Listen string `toml:"listen"`
	// AllowedHosts are the extra names or IPs clients use to reach the hub.
	// Requests for any other Host are refused (DNS rebinding).
	AllowedHosts []string `toml:"allowed_hosts"`
	// MaxVolume caps set_volume for every client, whatever its scopes.
	MaxVolume int `toml:"max_volume"`
	// SpotifyClientID enables search. It identifies an app in Spotify's
	// developer dashboard and is not a secret.
	SpotifyClientID string `toml:"spotify_client_id"`
	// NtfyURL is an ntfy topic for `doctor --notify`. Anyone who knows it can
	// read the alerts, so it is never printed.
	NtfyURL string `toml:"ntfy_url"`
}

var clientID = regexp.MustCompile(`^[0-9A-Za-z]{32}$`)

var dnsName = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]*[a-z0-9])?(\.[a-z0-9]([a-z0-9-]*[a-z0-9])?)*$`)

// Load reads path. Unknown keys are errors, so a typo can't silently leave a
// security setting at its default.
func Load(path string) (Config, error) {
	c := Config{Listen: "127.0.0.1:8443", MaxVolume: 80}
	meta, err := toml.DecodeFile(path, &c)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return Config{}, fmt.Errorf("config: %w", err)
	}
	if extra := meta.Undecoded(); len(extra) > 0 {
		return Config{}, fmt.Errorf("config: unknown key %q in %s", extra[0], path)
	}
	if c.MaxVolume < 0 || c.MaxVolume > 100 {
		return Config{}, errors.New("config: max_volume must be 0..100")
	}
	if c.SpotifyClientID != "" && !clientID.MatchString(c.SpotifyClientID) {
		return Config{}, errors.New("config: spotify_client_id must be 32 letters and digits")
	}
	if c.NtfyURL != "" {
		if u, err := url.Parse(c.NtfyURL); err != nil || u.Scheme != "https" || u.Host == "" || len(u.Path) < 2 {
			return Config{}, errors.New("config: ntfy_url must look like https://ntfy.sh/your-topic")
		}
	}
	if _, err := netip.ParseAddrPort(c.Listen); err != nil {
		return Config{}, fmt.Errorf("config: listen must be IP:PORT: %w", err)
	}
	for i, h := range c.AllowedHosts {
		h = strings.ToLower(h)
		if _, err := netip.ParseAddr(h); err != nil && !dnsName.MatchString(h) {
			return Config{}, fmt.Errorf("config: allowed_hosts: %q is not a host name or IP (leave out the port)", h)
		}
		c.AllowedHosts[i] = h
	}
	return c, nil
}

// Hosts lists every name and IP the gateway answers to.
func (c Config) Hosts() []string {
	hosts := []string{"localhost", "127.0.0.1", "::1"}
	if host, _, err := net.SplitHostPort(c.Listen); err == nil {
		if ip, err := netip.ParseAddr(host); err == nil && !ip.IsUnspecified() && !ip.IsLoopback() {
			hosts = append(hosts, ip.String())
		}
	}
	return append(hosts, c.AllowedHosts...)
}

// RedirectURI is where Spotify sends the browser after a login. It must be
// registered in the Spotify app. Spotify refuses "localhost", so it is the IP.
func (c Config) RedirectURI() string {
	_, port, _ := net.SplitHostPort(c.Listen) // checked by Load
	return "https://127.0.0.1:" + port + "/oauth/callback"
}

// Path returns the default config file location.
func Path() string {
	dir, err := os.UserConfigDir()
	if err != nil {
		return "config.toml"
	}
	return dir + "/soloist-hub/config.toml"
}
