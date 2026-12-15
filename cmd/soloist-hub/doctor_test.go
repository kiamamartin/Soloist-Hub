package main

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"soloist-hub/internal/auth"
	"soloist-hub/internal/clock"
	"soloist-hub/internal/config"
	"soloist-hub/internal/health"
)

const procHeader = "  sl  local_address rem_address   st\n"

// healthy returns a doctor for an installation with nothing wrong.
func healthy(t *testing.T) doctor {
	t.Helper()
	dir, now := t.TempDir(), time.Now()
	write := func(name, data string) string {
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, []byte(data), 0o600); err != nil {
			t.Fatal(err)
		}
		return path
	}
	db := write("hub.db", "")
	if _, err := auth.InitCerts(tlsDir(db), []string{"localhost"}, now); err != nil {
		t.Fatal(err)
	}
	write("soloist-hashes.log", fmt.Sprintf("%x  soloist\n", sha256.Sum256([]byte("binary"))))
	// 127.0.0.1:9090 and ::1:8443 listen; the third line is a connection.
	write("tcp", procHeader+"   0: 0100007F:2382 00000000:0000 0A\n   1: 0900A8C0:2382 0100007F:D916 01\n")
	write("tcp6", procHeader+"   0: 00000000000000000000000001000000:20FB 00000000000000000000000000000000:0000 0A\n")
	return doctor{
		clock: clock.NewFake(now), ws: "127.0.0.1:9090", dbPath: db, cfgPath: filepath.Join(dir, "config.toml"),
		bin: write("soloist", "binary"), envFile: write("soloist.env", "x"), procNet: dir,
		readBuild: func(context.Context, string) (health.Build, error) {
			return health.Build{Version: "1.0", BuiltAt: now.Add(-24 * time.Hour)}, nil
		},
		run: func(_ context.Context, name string, args ...string) (string, error) {
			if name == "systemctl" {
				return "active\n", nil
			}
			return "→ Overall exposure level for " + args[len(args)-1] + ": 1.6 OK", nil
		},
	}
}

func TestDoctor(t *testing.T) {
	built := func(age time.Duration) func(*testing.T, *doctor) {
		return func(_ *testing.T, d *doctor) {
			d.readBuild = func(context.Context, string) (health.Build, error) {
				return health.Build{Version: "1.0", BuiltAt: d.clock.Now().Add(-age)}, nil
			}
		}
	}
	file := func(name, data string) func(*testing.T, *doctor) {
		return func(t *testing.T, d *doctor) {
			if err := os.WriteFile(filepath.Join(filepath.Dir(d.dbPath), name), []byte(data), 0o600); err != nil {
				t.Fatal(err)
			}
		}
	}
	tool := func(out string, err error) func(*testing.T, *doctor) {
		return func(_ *testing.T, d *doctor) {
			d.run = func(context.Context, string, ...string) (string, error) { return out, err }
		}
	}
	const day = 24 * time.Hour
	for name, tc := range map[string]struct {
		breakIt func(*testing.T, *doctor)
		want    string // "level check", or "" for all ok
	}{
		"healthy":           {func(*testing.T, *doctor) {}, ""},
		"build runs out":    {built(80 * day), "warn soloist"},
		"build nearly gone": {built(88 * day), "FAIL soloist"},
		"build expired":     {built(91 * day), "FAIL soloist"},
		"binary changed":    {file("soloist", "other"), "warn binary hash"},
		"no hash log": {func(_ *testing.T, d *doctor) {
			_ = os.Remove(filepath.Join(filepath.Dir(d.dbPath), "soloist-hashes.log"))
		}, "warn binary hash"},
		"no binary":           {func(_ *testing.T, d *doctor) { d.bin += "x" }, "FAIL binary hash"},
		"service down":        {tool("failed\n", errors.New("exit 3")), "FAIL service"},
		"no systemd":          {tool("", errors.New("not found")), "warn service"},
		"weak sandbox":        {tool("Overall exposure level for x.service: 9.6 UNSAFE", nil), "warn sandbox"},
		"soloist exposed":     {file("tcp", procHeader+" 0: 00000000:2382 00000000:0000 0A\n"), "FAIL soloist port"},
		"soloist exposed v6":  {file("tcp6", procHeader+" 0: 00000000000000000000000000000000:2382 0:0 0A\n"), "FAIL soloist port"},
		"soloist on mapped":   {file("tcp6", procHeader+" 0: 0000000000000000FFFF00000900A8C0:2382 0:0 0A\n"), "FAIL soloist port"},
		"soloist silent":      {file("tcp", procHeader), "warn soloist port"},
		"gateway too open":    {file("tcp6", procHeader+" 0: 00000000000000000000000000000000:20FB 0:0 0A\n"), "FAIL gateway port"},
		"gateway silent":      {file("tcp6", procHeader), "warn gateway port"},
		"no certificate":      {func(_ *testing.T, d *doctor) { _ = os.RemoveAll(tlsDir(d.dbPath)) }, "warn certificate"},
		"certificate ageing":  {func(_ *testing.T, d *doctor) { d.clock = clock.NewFake(d.clock.Now().Add(380 * day)) }, "warn certificate"},
		"certificate expired": {func(_ *testing.T, d *doctor) { d.clock = clock.NewFake(d.clock.Now().Add(400 * day)) }, "FAIL certificate"},
		"readable key":        {func(_ *testing.T, d *doctor) { _ = os.Chmod(d.envFile, 0o644) }, "FAIL permissions"}, // #nosec G302 -- the point
		"bad config":          {file("config.toml", "listn = 1"), "FAIL config"},
	} {
		t.Run(name, func(t *testing.T) {
			d := healthy(t)
			tc.breakIt(t, &d)
			_, findings := d.check(t.Context())
			var bad []string
			for _, f := range findings {
				if f.level != levelOK {
					bad = append(bad, f.level+" "+f.check)
				}
			}
			if tc.want == "" && len(bad) > 0 || tc.want != "" && !strings.Contains(strings.Join(bad, "\n"), tc.want) {
				t.Fatalf("got %q, want %q", bad, tc.want)
			}
		})
	}

	// Open to the network is fine when that is what the config asks for.
	d := healthy(t)
	file("tcp6", procHeader+" 0: 00000000000000000000000000000000:20FB 0:0 0A\n")(t, &d)
	if f := d.gatewayPort("0.0.0.0:8443"); f.level != levelOK {
		t.Fatalf("%+v", f)
	}
}

func TestDoctorNotifies(t *testing.T) {
	var got string
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		got = r.Method + " " + r.Header.Get("Title") + ": " + string(body)
		if strings.HasSuffix(r.URL.Path, "full") {
			w.WriteHeader(http.StatusTooManyRequests)
		}
	}))
	defer srv.Close()
	rt := srv.Client().Transport
	if err := postNtfy(t.Context(), rt, srv.URL+"/topic", "T", "expires"); err != nil || got != "POST T: expires" {
		t.Fatalf("%v %q", err, got)
	}
	err := postNtfy(t.Context(), rt, srv.URL+"/secret-full", "T", "x")
	if err == nil || strings.Contains(err.Error(), "secret") {
		t.Fatalf("refusal: %v", err)
	}
	srv.Close()
	if err := postNtfy(t.Context(), rt, srv.URL+"/secret", "T", "x"); err == nil || strings.Contains(err.Error(), "secret") {
		t.Fatalf("outage: %v", err)
	}

	var shown []string
	d := doctor{run: func(_ context.Context, name string, args ...string) (string, error) {
		shown = append([]string{name}, args...)
		return "", nil
	}}
	if err := d.notify(t.Context(), config.Config{}.NtfyURL, "problem"); err != nil || shown[0] != "notify-send" || shown[len(shown)-1] != "problem" {
		t.Fatalf("%v %v", err, shown)
	}
}
