package main

import (
	"path/filepath"
	"strings"
	"testing"

	"soloist-hub/internal/clock"
)

func TestAccessCommands(t *testing.T) {
	dir := t.TempDir()
	db, cfg := filepath.Join(dir, "hub.db"), filepath.Join(dir, "config.toml")
	var out strings.Builder
	step := func(want string, err error) {
		t.Helper()
		if err != nil || !strings.Contains(out.String(), want) {
			t.Fatalf("err %v, output %q, want %q", err, out.String(), want)
		}
		out.Reset()
	}
	clk := clock.Real{}
	step("Created a private CA", runCert(&out, clk, []string{"init", "--db", db, "--config", cfg}))
	step("shub_", runToken(&out, clk, []string{"create", "--name", "phone", "--scopes", "read,control", "--db", db}))
	step("active", runToken(&out, clk, []string{"list", "--db", db}))
	step("revoked", runToken(&out, clk, []string{"revoke", "--db", db, "1"}))
	step("revoked", runToken(&out, clk, []string{"list", "--db", db}))
	step("Pairing code: ", runPair(&out, clk, []string{"--name", "phone", "--db", db}))

	for _, args := range [][]string{
		{"create", "--db", db},
		{"create", "--name", "x", "--scopes", "root", "--db", db},
		{"revoke", "--db", db, "1"},
		{"revoke", "--db", db},
		{"nope"},
	} {
		if err := runToken(&out, clk, args); err == nil {
			t.Errorf("token %v succeeded", args)
		}
	}
}
