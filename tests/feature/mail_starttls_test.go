package feature_test

import (
	"bufio"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/base64"
	"encoding/pem"
	"math/big"
	"net"
	"net/textproto"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"app/database/factories"
	"app/models"
	"app/services/mail"
	"app/services/runtime"
	"app/tests"
)

// testCertificate builds a self-signed certificate for 127.0.0.1 and trusts
// it through SSL_CERT_FILE for the duration of the test. Go caches the root
// pool per process, so keep a single certificate for the whole package.
func testCertificate(t *testing.T) tls.Certificate {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatalf("generate key: %v", err)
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
		t.Fatalf("create certificate: %v", err)
	}
	certPEM := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})
	keyDER, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		t.Fatalf("marshal key: %v", err)
	}
	keyPEM := pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: keyDER})
	cert, err := tls.X509KeyPair(certPEM, keyPEM)
	if err != nil {
		t.Fatalf("key pair: %v", err)
	}
	rootFile := filepath.Join(t.TempDir(), "root.pem")
	if err := os.WriteFile(rootFile, certPEM, 0o600); err != nil {
		t.Fatalf("write root: %v", err)
	}
	t.Setenv("SSL_CERT_FILE", rootFile)

	return cert
}

// bufferedConn hands bytes buffered during the plaintext phase to the TLS
// server, which would otherwise miss the ClientHello.
type bufferedConn struct {
	net.Conn
	r *bufio.Reader
}

func (c *bufferedConn) Read(p []byte) (int, error) { return c.r.Read(p) }

// starttlsServer is a minimal SMTP server that advertises STARTTLS and
// upgrades every accepted connection when asked.
func starttlsServer(t *testing.T, cert tls.Certificate) (host string, port int, received <-chan string) {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	t.Cleanup(func() { _ = listener.Close() })
	lines := make(chan string, 64)
	go func() {
		for {
			conn, err := listener.Accept()
			if err != nil {
				return
			}
			go handleSMTPConnection(conn, cert, lines)
		}
	}()
	addr := listener.Addr().(*net.TCPAddr)

	return addr.IP.String(), addr.Port, lines
}

func handleSMTPConnection(conn net.Conn, cert tls.Certificate, lines chan<- string) {
	defer conn.Close()
	reader := bufio.NewReader(conn)
	_, _ = conn.Write([]byte("220 test.local ESMTP\r\n"))
	if !readSMTPLine(reader, lines) {
		return
	}
	_, _ = conn.Write([]byte("250-test.local\r\n250-AUTH PLAIN\r\n250 STARTTLS\r\n"))
	if !readSMTPLine(reader, lines) {
		return
	}
	_, _ = conn.Write([]byte("220 Ready to start TLS\r\n"))
	secure := tls.Server(&bufferedConn{Conn: conn, r: reader}, &tls.Config{Certificates: []tls.Certificate{cert}})
	if err := secure.Handshake(); err != nil {
		return
	}
	serveSMTP(textproto.NewConn(secure), lines, mailAuthPayload())
}

// mailAuthPayload is the AUTH PLAIN payload for agent@example.com/secret,
// the credential the feature test sends.
func mailAuthPayload() string {
	return base64.StdEncoding.EncodeToString([]byte("\x00agent@example.com\x00secret"))
}

func readSMTPLine(reader *bufio.Reader, lines chan<- string) bool {
	line, err := reader.ReadString('\n')
	if err != nil {
		return false
	}
	lines <- strings.TrimSpace(line)

	return true
}

func serveSMTP(conn *textproto.Conn, lines chan<- string, authPayload string) {
	for {
		line, err := conn.ReadLine()
		if err != nil {
			return
		}
		lines <- line
		switch {
		case strings.HasPrefix(line, "EHLO"):
			if authPayload != "" {
				_ = conn.PrintfLine("250-test.local\r\n250 AUTH PLAIN")
			} else {
				_ = conn.PrintfLine("250 test.local")
			}
		case strings.HasPrefix(line, "AUTH PLAIN"):
			if strings.TrimSpace(strings.TrimPrefix(line, "AUTH PLAIN")) == authPayload {
				_ = conn.PrintfLine("235 2.7.0 Authentication successful")
			} else {
				_ = conn.PrintfLine("535 5.7.8 Authentication credentials invalid")
			}
		case line == "QUIT":
			_ = conn.PrintfLine("221 Bye")

			return
		case strings.HasPrefix(line, "MAIL FROM"), strings.HasPrefix(line, "RCPT TO"):
			_ = conn.PrintfLine("250 OK")
		case line == "DATA":
			_ = conn.PrintfLine("354 End data with <CR><LF>.<CR><LF>")
			for {
				body, err := conn.ReadLine()
				if err != nil {
					return
				}
				if body == "." {
					break
				}
			}
			_ = conn.PrintfLine("250 queued")
		default:
			_ = conn.PrintfLine("250 OK")
		}
	}
}

// BDD misc-services.feature scenario 4: SMTP on 587 upgrades with STARTTLS.
func TestMailSendUpgradesPlaintextSMTPWithSTARTTLS(t *testing.T) {
	t.Setenv("OOMOL_CONNECT_ALLOW_PRIVATE_NETWORK", "1")
	client := tests.New(t)

	ws := client.Create(factories.Workspace)
	_, plain, err := runtime.IssueRuntimeToken(client.Context(), ws.ID, runtime.IssueRuntimeTokenInput{Name: "agent", AllowedActions: []string{"mail.send_email"}})
	if err != nil {
		t.Fatalf("issue: %v", err)
	}
	host, port, received := starttlsServer(t, testCertificate(t))
	credentials := `{"email":"agent@example.com","authorizationCode":"secret","smtpHost":"` + host + `","smtpPort":` + strconv.Itoa(port) + `}`
	client.Create(factories.Connection, func(c *models.Connection) {
		c.WorkspaceID = ws.ID
		c.Provider = mail.MailService
		c.Name = "default"
		c.AuthType = models.AuthCustomCredential
		c.Status = models.ConnectionActive
		c.SetCredentials(credentials)
	})

	resp := client.WithToken(plain).PostJSON("/v1/actions/mail.send_email", map[string]any{
		"input": map[string]any{
			"to":      []any{"bob@example.com"},
			"subject": "Hello",
			"text":    "Body",
		},
	})
	resp.AssertStatus(200)
	var seen []string
	for len(received) > 0 {
		seen = append(seen, <-received)
	}
	joined := strings.Join(seen, "\n")
	if !strings.Contains(joined, "STARTTLS") {
		t.Fatalf("server saw no STARTTLS:\n%s", joined)
	}
	if !strings.Contains(joined, "AUTH PLAIN") {
		t.Fatalf("server advertised AUTH but the client did not authenticate:\n%s", joined)
	}
	if strings.Contains(joined, "secret") || strings.Contains(resp.Body, "secret") {
		t.Fatalf("credential leaked: response=%s\nserver saw:\n%s", resp.Body, joined)
	}
}
