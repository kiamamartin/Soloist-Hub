package main

import (
	"os"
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
	p12 := filepath.Join(dir, "phone.p12")
	step("Client certificate 1 (phone)", runCert(&out, clk, []string{"issue", "--name", "phone", "--out", p12, "--db", db}))
	if fi, err := os.Stat(p12); err != nil || fi.Mode().Perm() != 0o600 {
		t.Fatalf("%v %v", fi, err)
	}
	step("active until", runCert(&out, clk, []string{"list", "--db", db}))
	step("revoked", runCert(&out, clk, []string{"revoke", "--db", db, "1"}))
	step("revoked", runCert(&out, clk, []string{"list", "--db", db}))
	for _, args := range [][]string{
		{},
		{"nope"},
		{"issue", "--db", db, "--out", p12 + "2"},          // no name
		{"issue", "--name", "x", "--db", db, "--out", p12}, // would overwrite
		{"revoke", "--db", db, "1"},
		{"revoke", "--db", db}, // already revoked, no ID
	} {
		if err := runCert(&out, clk, args); err == nil {
			t.Errorf("cert %v succeeded", args)
		}
	}
	out.Reset()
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
