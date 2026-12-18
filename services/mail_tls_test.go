package services

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"math/big"
	"net"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"
)

var testTLSCertificate struct {
	once     sync.Once
	cert     tls.Certificate
	rootFile string
	err      error
}

// testCertificate builds a self-signed certificate for 127.0.0.1 once and
// trusts it through SSL_CERT_FILE for the duration of each test. Go caches the
// root pool per process, so every test must reuse the same certificate.
func testCertificate(t *testing.T) tls.Certificate {
	t.Helper()
	testTLSCertificate.once.Do(func() {
		testTLSCertificate.cert, testTLSCertificate.rootFile, testTLSCertificate.err = generateTestCertificate()
	})
	if testTLSCertificate.err != nil {
		t.Fatalf("test certificate: %v", testTLSCertificate.err)
	}
	t.Setenv("SSL_CERT_FILE", testTLSCertificate.rootFile)

	return testTLSCertificate.cert
}

func generateTestCertificate() (tls.Certificate, string, error) {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return tls.Certificate{}, "", err
	}
	template := &x509.Certificate{
		SerialNumber:          big.NewInt(1),
		Subject:               pkix.Name{CommonName: "mail.test"},
		NotBefore:             time.Now().Add(-time.Hour),
		NotAfter:              time.Now().Add(time.Hour),
		KeyUsage:              x509.KeyUsageDigitalSignature,
		ExtKeyUsage:           []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		BasicConstraintsValid: true,
		IPAddresses:           []net.IP{net.ParseIP("127.0.0.1")},
	}
	der, err := x509.CreateCertificate(rand.Reader, template, template, &key.PublicKey, key)
	if err != nil {
		return tls.Certificate{}, "", err
	}
	certPEM := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})
	keyDER, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		return tls.Certificate{}, "", err
	}
	keyPEM := pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: keyDER})
	cert, err := tls.X509KeyPair(certPEM, keyPEM)
	if err != nil {
		return tls.Certificate{}, "", err
	}
	dir, err := os.MkdirTemp("", "mail-test-root-")
	if err != nil {
		return tls.Certificate{}, "", err
	}
	rootFile := filepath.Join(dir, "root.pem")
	if err := os.WriteFile(rootFile, certPEM, 0o600); err != nil {
		return tls.Certificate{}, "", err
	}

	return cert, rootFile, nil
}
