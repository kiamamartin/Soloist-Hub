package auth

import (
	"crypto/tls"
	"crypto/x509"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestInitCerts(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "tls")
	now := time.Now()
	hosts := []string{"localhost", "127.0.0.1", "hub.local", "192.168.1.20"}
	if created, err := InitCerts(dir, hosts, now); err != nil || !created {
		t.Fatalf("created=%v err=%v", created, err)
	}
	files, _ := filepath.Glob(filepath.Join(dir, "*"))
	if len(files) != 4 {
		t.Fatalf("files = %v", files)
	}
	for _, f := range files {
		if fi, err := os.Stat(f); err != nil || fi.Mode().Perm() != 0o600 {
			t.Errorf("%s: %v %v", f, fi.Mode(), err)
		}
	}
	p := Certs(dir)
	caPEM, err := os.ReadFile(p.CA)
	if err != nil {
		t.Fatal(err)
	}
	roots := x509.NewCertPool()
	roots.AppendCertsFromPEM(caPEM)
	server, err := tls.LoadX509KeyPair(p.Server, p.ServerKey)
	if err != nil {
		t.Fatal(err)
	}
	for _, h := range hosts {
		if _, err := server.Leaf.Verify(x509.VerifyOptions{Roots: roots, DNSName: h}); err != nil {
			t.Errorf("verify %s: %v", h, err)
		}
	}

	// Reissuing keeps the CA, so devices don't need it installed again.
	if created, err := InitCerts(dir, append(hosts, "den.lan"), now); err != nil || created {
		t.Fatalf("reissue: created=%v err=%v", created, err)
	}
	if again, _ := os.ReadFile(p.CA); string(again) != string(caPEM) {
		t.Fatal("CA changed")
	}
	// The CA can't vouch for public names.
	if _, err := InitCerts(dir, []string{"www.example.com"}, now); err == nil {
		t.Fatal("CA issued a certificate for a public site")
	}
}
