package auth

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"time"

	"soloist-hub/internal/store"
)

const clientValidity = 365 * 24 * time.Hour

// IssueClient creates a client certificate for a device and writes it, with
// its key, to outFile as PKCS#12 protected by the returned password. The key
// exists nowhere else. The caller records the certificate in the store; until
// then it is worth nothing.
func IssueClient(ctx context.Context, dir, name, outFile string, now time.Time) (store.ClientCert, string, error) {
	none := store.ClientCert{}
	if err := CheckName(name); err != nil {
		return none, "", err
	}
	p := Certs(dir)
	ca, err := tls.LoadX509KeyPair(p.CA, p.CAKey)
	if err != nil {
		return none, "", fmt.Errorf("auth: load CA (run `soloist-hub cert init` first): %w", err)
	}
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return none, "", fmt.Errorf("auth: generate client key: %w", err)
	}
	tmpl := &x509.Certificate{
		SerialNumber: serial(), Subject: pkix.Name{CommonName: name, Organization: []string{"soloist-hub client"}},
		NotBefore: now.Add(-time.Hour), NotAfter: now.Add(clientValidity),
		KeyUsage: x509.KeyUsageDigitalSignature, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageClientAuth},
		BasicConstraintsValid: true,
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, ca.Leaf, key.Public(), ca.PrivateKey)
	if err != nil {
		return none, "", fmt.Errorf("auth: create client certificate: %w", err)
	}
	keyDER, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		return none, "", fmt.Errorf("auth: encode client key: %w", err)
	}
	password := strings.ToLower(rand.Text()[:20]) // 100 bits
	bundle := string(pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: keyDER})) +
		string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}))
	if err := writePKCS12(ctx, outFile, bundle, password); err != nil {
		return none, "", err
	}
	sum := sha256.Sum256(der)
	return store.ClientCert{Name: name, Fingerprint: sum[:], CreatedAt: now, NotAfter: tmpl.NotAfter}, password, nil
}

// writePKCS12 has openssl encode the bundle, as the standard library can't.
// Key and password go through pipes, so they never show up in the process
// list or on disk. 3DES is the newest encryption every phone can import; the
// random password is what protects the file.
func writePKCS12(ctx context.Context, path, bundle, password string) error {
	out, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600) // #nosec G304 -- operator-chosen path
	if err != nil {
		return fmt.Errorf("auth: create %s: %w", path, err)
	}
	r, w, err := os.Pipe()
	if err != nil {
		return errors.Join(fmt.Errorf("auth: %w", err), out.Close(), os.Remove(path))
	}
	_, err = w.WriteString(password + "\n") // fits the pipe's buffer
	err = errors.Join(err, w.Close())
	if err == nil {
		cmd := exec.CommandContext(ctx, "openssl", "pkcs12", "-export", "-keypbe", "PBE-SHA1-3DES",
			"-certpbe", "PBE-SHA1-3DES", "-macalg", "sha1", "-name", "soloist-hub", "-passout", "fd:3")
		cmd.Stdin, cmd.Stdout, cmd.ExtraFiles = strings.NewReader(bundle), out, []*os.File{r}
		err = cmd.Run()
	}
	if err = errors.Join(err, r.Close(), out.Close()); err != nil {
		return fmt.Errorf("auth: write PKCS#12 with openssl: %w", errors.Join(err, os.Remove(path)))
	}
	return nil
}

// ClientCAs returns the pool that client certificates must chain to.
func ClientCAs(dir string) (*x509.CertPool, error) {
	raw, err := os.ReadFile(Certs(dir).CA)
	if err != nil {
		return nil, fmt.Errorf("auth: load CA certificate: %w", err)
	}
	pool := x509.NewCertPool()
	if !pool.AppendCertsFromPEM(raw) {
		return nil, errors.New("auth: ca.crt holds no certificate")
	}
	return pool, nil
}

// ClientCertOK reports whether the TLS connection proved possession of a
// client certificate that the hub issued and has not revoked.
func (s *Service) ClientCertOK(ctx context.Context, cs *tls.ConnectionState) (bool, error) {
	// VerifiedChains, not PeerCertificates: only the former was checked.
	if cs == nil || len(cs.VerifiedChains) == 0 {
		return false, nil
	}
	sum := sha256.Sum256(cs.VerifiedChains[0][0].Raw)
	return s.store.ClientCertLive(ctx, sum[:], s.clock.Now())
}
