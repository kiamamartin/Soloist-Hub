package api

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"net"
	"net/http"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"soloist-hub/internal/auth"
	"soloist-hub/internal/clock"
)

// lan makes loopback connections look like they come from another device.
type (
	lanListener struct{ net.Listener }
	lanConn     struct{ net.Conn }
)

func (l lanListener) Accept() (net.Conn, error) {
	c, err := l.Listener.Accept()
	return lanConn{c}, err
}

func (lanConn) RemoteAddr() net.Addr { return &net.TCPAddr{IP: net.IPv4(192, 168, 1, 9), Port: 40000} }

// issue makes a client certificate the way the CLI does and opens the file
// the way a device would.
func issue(t *testing.T, dir, name string) (cert tls.Certificate, fingerprinted func(*env) int64) {
	t.Helper()
	file := filepath.Join(t.TempDir(), "client.p12")
	rec, password, err := auth.IssueClient(t.Context(), dir, name, file, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if out, err := exec.CommandContext(t.Context(), "openssl", "pkcs12", "-in", file, "-nodes", "-passin", "pass:wrong").Output(); err == nil { // #nosec G204 -- test
		t.Fatalf("opened with a wrong password: %d bytes", len(out))
	}
	pem, err := exec.CommandContext(t.Context(), "openssl", "pkcs12", "-in", file, "-nodes", "-passin", "pass:"+password).Output() // #nosec G204 -- test
	if err != nil {
		t.Fatal(err)
	}
	if cert, err = tls.X509KeyPair(pem, pem); err != nil {
		t.Fatal(err)
	}
	return cert, func(e *env) int64 {
		id, err := e.store.AddClientCert(t.Context(), rec)
		if err != nil {
			t.Fatal(err)
		}
		return id
	}
}

func TestRemoteAdminNeedsAClientCertificate(t *testing.T) {
	e := newEnv(t)
	e.clock = clock.NewFake(time.Now()) // certificates live in real time
	e.srv.cfg.Clock, e.srv.auth = e.clock, auth.New(e.store, e.clock)
	e.auth = e.srv.auth
	dir, otherDir := t.TempDir(), t.TempDir()
	for _, d := range []string{dir, otherDir} {
		if _, err := auth.InitCerts(d, []string{"127.0.0.1"}, time.Now()); err != nil {
			t.Fatal(err)
		}
	}
	p := auth.Certs(dir)
	server, err := tls.LoadX509KeyPair(p.Server, p.ServerKey)
	if err != nil {
		t.Fatal(err)
	}
	pool, err := auth.ClientCAs(dir)
	if err != nil {
		t.Fatal(err)
	}
	ln, err := (&net.ListenConfig{}).Listen(t.Context(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	ctx, stop := context.WithCancel(t.Context())
	done := make(chan error, 1)
	go func() { done <- e.srv.serve(ctx, lanListener{ln}, server, pool) }()
	defer func() {
		stop()
		if err := <-done; err != nil {
			t.Error(err)
		}
	}()

	admin, reader := e.token(allScopes), e.token("read")
	// status returns 0 if the handshake fails.
	status := func(cert *tls.Certificate, path, secret string) int {
		t.Helper()
		cfg := &tls.Config{RootCAs: pool}
		if cert != nil {
			// Offered even if the server's hints say it won't be accepted.
			cfg.GetClientCertificate = func(*tls.CertificateRequestInfo) (*tls.Certificate, error) { return cert, nil }
		}
		tr := &http.Transport{TLSClientConfig: cfg}
		defer tr.CloseIdleConnections()
		resp, err := get(t, &http.Client{Transport: tr}, "https://"+ln.Addr().String()+path, secret)
		if err != nil {
			return 0
		}
		_ = resp.Body.Close()
		return resp.StatusCode
	}
	const tokens, state = "/api/v1/admin/tokens", "/api/v1/state"

	phone, record := issue(t, dir, "phone")
	stranger, _ := issue(t, otherDir, "stranger")
	want := func(what string, got, want int) {
		t.Helper()
		if got != want {
			t.Fatalf("%s: got %d, want %d", what, got, want)
		}
	}
	want("admin without a certificate", status(nil, tokens, admin), 403)
	want("read without a certificate", status(nil, state, admin), 200)
	want("certificate the store doesn't know", status(&phone, tokens, admin), 403)
	id := record(e)
	want("admin with a certificate", status(&phone, tokens, admin), 200)
	want("certificate without a token", status(&phone, tokens, ""), 401)
	want("certificate with a read token", status(&phone, tokens, reader), 403)
	want("certificate from another CA", status(&stranger, state, admin), 0)
	want("the server's own certificate", status(&server, state, admin), 0)

	// Spotify would send the browser to the phone's own 127.0.0.1.
	e.want(e.do("POST", "/api/v1/admin/spotify/login", "", bearer(admin)), 200, "")
	e.want(e.do("POST", "/api/v1/admin/spotify/login", "", bearer(admin), from("192.168.1.9:1"), func(r *http.Request) {
		r.TLS = &tls.ConnectionState{VerifiedChains: [][]*x509.Certificate{{phone.Leaf}}}
	}), 409, "local_only")

	e.want(e.do("DELETE", "/api/v1/admin/certs/99", "", bearer(admin)), 404, "not_found")
	e.want(e.do("DELETE", "/api/v1/admin/certs/1", "", bearer(admin)), 204, "")
	if id != 1 || !e.audited("admin.cert.revoke", "ok") {
		t.Fatalf("id %d, or revocation not audited", id)
	}
	want("revoked certificate", status(&phone, tokens, admin), 403)
	want("revoked certificate, no admin needed", status(&phone, state, admin), 200)

	second, record2 := issue(t, dir, "tablet")
	record2(e)
	want("second certificate", status(&second, tokens, admin), 200)
	e.clock.Advance(366 * 24 * time.Hour)
	if ok, err := e.auth.ClientCertOK(t.Context(), &tls.ConnectionState{VerifiedChains: [][]*x509.Certificate{{second.Leaf}}}); ok || err != nil {
		t.Fatalf("expired certificate: %v %v", ok, err)
	}
}
