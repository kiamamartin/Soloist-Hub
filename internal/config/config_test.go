package config

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func load(t *testing.T, text string) (Config, error) {
	t.Helper()
	p := filepath.Join(t.TempDir(), "config.toml")
	if err := os.WriteFile(p, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
	return Load(p)
}

func TestDefaultsAreLoopbackOnly(t *testing.T) {
	c, err := Load(filepath.Join(t.TempDir(), "missing.toml"))
	if err != nil || c.Listen != "127.0.0.1:8443" || c.MaxVolume != 80 {
		t.Fatalf("%+v, %v", c, err)
	}
	if got := c.Hosts(); !slices.Equal(got, []string{"localhost", "127.0.0.1", "::1"}) {
		t.Fatalf("hosts = %v", got)
	}
}

func TestHosts(t *testing.T) {
	c, err := load(t, "listen = \"192.168.1.20:8443\"\nallowed_hosts = [\"Hub.Local\"]\nmax_volume = 60\n")
	if err != nil || c.MaxVolume != 60 {
		t.Fatalf("%+v, %v", c, err)
	}
	if got := c.Hosts(); !slices.Equal(got[3:], []string{"192.168.1.20", "hub.local"}) {
		t.Fatalf("hosts = %v", got)
	}
}

func TestSpotify(t *testing.T) {
	c, err := load(t, "listen = \"0.0.0.0:9443\"\nspotify_client_id = \"0123456789abcdef0123456789abcdef\"\n")
	if err != nil || c.SpotifyClientID == "" || c.RedirectURI() != "https://127.0.0.1:9443/oauth/callback" {
		t.Fatalf("%+v %s, %v", c, c.RedirectURI(), err)
	}
}

func TestBadConfigIsRefused(t *testing.T) {
	for _, text := range []string{
		"max_volme = 50", "max_volume = 101", "listen = \"8443\"", "listen = \"hub.local:8443\"",
		"allowed_hosts = [\"hub.local:8443\"]", "allowed_hosts = [\"*\"]", "allowed_hosts = [\"\"]", "not toml",
		"spotify_client_id = \"short\"",
		"ntfy_url = \"http://ntfy.sh/topic\"",
		"ntfy_url = \"https://ntfy.sh/\"",
	} {
		if c, err := load(t, text); err == nil {
			t.Errorf("%q accepted: %+v", text, c)
		}
	}
}
