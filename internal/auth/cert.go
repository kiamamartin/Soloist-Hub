package auth

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"errors"
	"fmt"
	"io/fs"
	"math/big"
	"net"
	"net/netip"
	"os"
	"path/filepath"
	"strings"
	"time"
)

const (
	caValidity     = 10 * 365 * 24 * time.Hour
	serverValidity = 397 * 24 * time.Hour // what Apple clients accept
	// CertWarning is when serve starts asking for `cert init` again.
	CertWarning = 30 * 24 * time.Hour
)

// The CA is only good for private names and addresses. Whoever steals its key
// can't impersonate public sites to the devices that trust it.
var (
	privateDomains = []string{"localhost", "local", "lan", "internal", "home.arpa", "ts.net"}
	privateRanges  = []string{
		"127.0.0.0/8", "10.0.0.0/8", "172.16.0.0/12", "192.168.0.0/16", "100.64.0.0/10",
		"::1/128", "fc00::/7", "fe80::/10",
	}
)

// CertPaths locates the TLS files in dir.
type CertPaths struct{ CA, CAKey, Server, ServerKey string }

// Certs returns the TLS file paths for dir.
func Certs(dir string) CertPaths {
	f := func(name string) string { return filepath.Join(dir, name) }
	return CertPaths{CA: f("ca.crt"), CAKey: f("ca.key"), Server: f("server.crt"), ServerKey: f("server.key")}
}

// InitCerts creates the private CA if there is none and issues a new server
// certificate for hosts. It reports whether the CA is new.
func InitCerts(dir string, hosts []string, now time.Time) (newCA bool, err error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return false, fmt.Errorf("auth: create TLS dir: %w", err)
	}
	p := Certs(dir)
	if _, err := os.Stat(p.CAKey); errors.Is(err, fs.ErrNotExist) {
		if err := createCA(p, hosts, now); err != nil {
			return false, err
		}
		newCA = true
	} else if err != nil {
		return false, fmt.Errorf("auth: %w", err)
	}
	ca, err := tls.LoadX509KeyPair(p.CA, p.CAKey)
	if err != nil {
		return false, fmt.Errorf("auth: load CA: %w", err)
	}
	return newCA, issueServer(p, ca, hosts, now)
}

func createCA(p CertPaths, hosts []string, now time.Time) error {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return fmt.Errorf("auth: generate CA key: %w", err)
	}
	tmpl := &x509.Certificate{
		SerialNumber: serial(), Subject: pkix.Name{CommonName: "soloist-hub private CA"},
		NotBefore: now.Add(-time.Hour), NotAfter: now.Add(caValidity),
		KeyUsage: x509.KeyUsageCertSign | x509.KeyUsageCRLSign, BasicConstraintsValid: true, IsCA: true, MaxPathLenZero: true,
		PermittedDNSDomainsCritical: true, PermittedDNSDomains: append([]string(nil), privateDomains...),
	}
	for _, r := range privateRanges {
		_, n, _ := net.ParseCIDR(r) // constants
		tmpl.PermittedIPRanges = append(tmpl.PermittedIPRanges, n)
	}
	for _, h := range hosts {
		if ip, err := netip.ParseAddr(h); err == nil {
			_, n, _ := net.ParseCIDR(netip.PrefixFrom(ip, ip.BitLen()).String())
			tmpl.PermittedIPRanges = append(tmpl.PermittedIPRanges, n)
		} else {
			tmpl.PermittedDNSDomains = append(tmpl.PermittedDNSDomains, h)
		}
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, key.Public(), key)
	if err != nil {
		return fmt.Errorf("auth: create CA: %w", err)
	}
	// The key goes last: its presence is what marks the CA as complete.
	return errors.Join(writeCert(p.CA, der), writeKey(p.CAKey, key))
}

func issueServer(p CertPaths, ca tls.Certificate, hosts []string, now time.Time) error {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return fmt.Errorf("auth: generate server key: %w", err)
	}
	tmpl := &x509.Certificate{
		SerialNumber: serial(), Subject: pkix.Name{CommonName: "soloist-hub"},
		NotBefore: now.Add(-time.Hour), NotAfter: now.Add(serverValidity),
		KeyUsage: x509.KeyUsageDigitalSignature, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		BasicConstraintsValid: true,
	}
	for _, h := range hosts {
		if ip := net.ParseIP(h); ip != nil {
			tmpl.IPAddresses = append(tmpl.IPAddresses, ip)
		} else {
			tmpl.DNSNames = append(tmpl.DNSNames, h)
		}
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, ca.Leaf, key.Public(), ca.PrivateKey)
	if err != nil {
		return fmt.Errorf("auth: create server certificate: %w", err)
	}
	cert, err := x509.ParseCertificate(der)
	if err != nil {
		return fmt.Errorf("auth: parse server certificate: %w", err)
	}
	roots := x509.NewCertPool()
	roots.AddCert(ca.Leaf)
	if _, err := cert.Verify(x509.VerifyOptions{Roots: roots, CurrentTime: now}); err != nil {
		return fmt.Errorf("auth: the existing CA can't vouch for %s; delete %s and %s, run cert init again and reinstall ca.crt on your devices: %w",
			strings.Join(hosts, ", "), p.CA, p.CAKey, err)
	}
	return errors.Join(writeCert(p.Server, der), writeKey(p.ServerKey, key))
}

func serial() *big.Int {
	n, _ := rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), 127)) // never fails
	return n
}

func writeCert(path string, der []byte) error {
	return writeFile(path, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}))
}

func writeKey(path string, key *ecdsa.PrivateKey) error {
	der, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		return fmt.Errorf("auth: encode key: %w", err)
	}
	return writeFile(path, pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: der}))
}

// writeFile replaces path atomically with a 0600 file.
func writeFile(path string, data []byte) error {
	f, err := os.CreateTemp(filepath.Dir(path), ".tmp-*") // created 0600
	if err != nil {
		return fmt.Errorf("auth: write %s: %w", path, err)
	}
	_, err = f.Write(data)
	if err = errors.Join(err, f.Close()); err == nil {
		err = os.Rename(f.Name(), path)
	}
	if err != nil {
		return fmt.Errorf("auth: write %s: %w", path, errors.Join(err, os.Remove(f.Name())))
	}
	return nil
}
