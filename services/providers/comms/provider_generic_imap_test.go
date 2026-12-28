package comms

import (
	"bufio"
	"context"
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
	"strings"
	"sync"
	"testing"
	"time"

	"app/services/contract"
	"app/services/mail"
	"app/services/providers/providertest"
)

var mailTestTLSCertificateOnce struct {
	sync.Once
	cert tls.Certificate
	path string
	err  error
}

// mailTestTLSCertificate reuses one self-signed certificate per process because
// Go caches the root pool derived from SSL_CERT_FILE on first use.
func mailTestTLSCertificate(t *testing.T) tls.Certificate {
	t.Helper()
	mailTestTLSCertificateOnce.Do(func() {
		key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
		if err != nil {
			mailTestTLSCertificateOnce.err = err
			return
		}
		template := &x509.Certificate{
			SerialNumber: big.NewInt(1),
			Subject:      pkix.Name{CommonName: "127.0.0.1"},
			NotBefore:    time.Now().Add(-time.Hour),
			NotAfter:     time.Now().Add(time.Hour),
			KeyUsage:     x509.KeyUsageDigitalSignature,
			ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
			IPAddresses:  []net.IP{net.ParseIP("127.0.0.1")},
		}
		der, err := x509.CreateCertificate(rand.Reader, template, template, &key.PublicKey, key)
		if err != nil {
			mailTestTLSCertificateOnce.err = err
			return
		}
		keyDER, err := x509.MarshalECPrivateKey(key)
		if err != nil {
			mailTestTLSCertificateOnce.err = err
			return
		}
		certPEM := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})
		dir, err := os.MkdirTemp("", "comms-mail-test-root-")
		if err != nil {
			mailTestTLSCertificateOnce.err = err
			return
		}
		path := filepath.Join(dir, "cert.pem")
		if err := os.WriteFile(path, certPEM, 0o600); err != nil {
			mailTestTLSCertificateOnce.err = err
			return
		}
		cert, err := tls.X509KeyPair(certPEM, pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: keyDER}))
		if err != nil {
			mailTestTLSCertificateOnce.err = err
			return
		}
		mailTestTLSCertificateOnce.cert, mailTestTLSCertificateOnce.path = cert, path
	})
	if mailTestTLSCertificateOnce.err != nil {
		t.Fatalf("test TLS certificate: %v", mailTestTLSCertificateOnce.err)
	}
	t.Setenv("SSL_CERT_FILE", mailTestTLSCertificateOnce.path)

	return mailTestTLSCertificateOnce.cert
}

type fakeMailIMAP struct {
	mu       sync.Mutex
	commands []string
	password string
}

func startFakeMailIMAP(t *testing.T, password string) (*fakeMailIMAP, int) {
	t.Helper()
	cert := mailTestTLSCertificate(t)
	listener, err := tls.Listen("tcp", "127.0.0.1:0", &tls.Config{Certificates: []tls.Certificate{cert}})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = listener.Close() })
	server := &fakeMailIMAP{password: password}
	go func() {
		for {
			conn, err := listener.Accept()
			if err != nil {
				return
			}
			go server.serve(conn)
		}
	}()

	return server, listener.Addr().(*net.TCPAddr).Port
}

func (s *fakeMailIMAP) serve(conn net.Conn) {
	defer conn.Close()
	reader := bufio.NewReader(conn)
	writer := bufio.NewWriter(conn)
	_, _ = writer.WriteString("* OK fake IMAP ready\r\n")
	_ = writer.Flush()
	for {
		line, err := reader.ReadString('\n')
		if err != nil {
			return
		}
		line = strings.TrimRight(line, "\r\n")
		s.mu.Lock()
		s.commands = append(s.commands, line)
		s.mu.Unlock()
		fields := strings.SplitN(line, " ", 2)
		if len(fields) != 2 {
			continue
		}
		tag, command := fields[0], fields[1]
		switch {
		case strings.HasPrefix(command, "LOGIN"):
			if !strings.Contains(command, `"`+s.password+`"`) {
				_, _ = writer.WriteString(tag + " NO bad credentials\r\n")
			} else {
				_, _ = writer.WriteString(tag + " OK logged in\r\n")
			}
		case strings.HasPrefix(command, `LIST ""`):
			_, _ = writer.WriteString("* LIST (\\HasNoChildren) \"/\" \"INBOX\"\r\n")
			_, _ = writer.WriteString(tag + " OK list complete\r\n")
		case strings.HasPrefix(command, "STATUS"):
			_, _ = writer.WriteString("* STATUS \"INBOX\" (MESSAGES 2 RECENT 0 UNSEEN 1 UIDNEXT 10 UIDVALIDITY 7)\r\n")
			_, _ = writer.WriteString(tag + " OK status complete\r\n")
		case strings.HasPrefix(command, "SELECT"):
			_, _ = writer.WriteString("* 0 EXISTS\r\n* OK [UIDVALIDITY 7] UIDs valid\r\n")
			_, _ = writer.WriteString(tag + " OK selected\r\n")
		case strings.HasPrefix(command, "UID SEARCH"):
			_, _ = writer.WriteString("* SEARCH\r\n")
			_, _ = writer.WriteString(tag + " OK search complete\r\n")
		case strings.HasPrefix(command, "LOGOUT"):
			_, _ = writer.WriteString("* BYE bye\r\n")
			_, _ = writer.WriteString(tag + " OK logout\r\n")
			_ = writer.Flush()
			return
		default:
			_, _ = writer.WriteString(tag + " OK done\r\n")
		}
		_ = writer.Flush()
	}
}

func (s *fakeMailIMAP) commandLog() string {
	s.mu.Lock()
	defer s.mu.Unlock()

	return strings.Join(s.commands, "\n")
}

func TestGenericIMAPMailActions(t *testing.T) {
	t.Setenv("OOMOL_CONNECT_ALLOW_PRIVATE_NETWORK", "1")
	fake, port := startFakeMailIMAP(t, "secret-code")
	executor := NewGenericIMAPExecutor()
	executor.protocol = mail.NewIMAPSMTPProtocolOnPort(port)
	credentials := `{"email":"agent@example.com","password":"secret-code","imapHost":"127.0.0.1","smtpHost":"127.0.0.1"}`

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "generic_imap.list_folders", Credentials: credentials,
	})
	if err != nil {
		t.Fatalf("list_folders: %v", err)
	}
	folders := out.(map[string]any)["folders"].([]mail.Folder)
	if len(folders) != 1 || folders[0].Path != "INBOX" {
		t.Fatalf("folders = %#v", folders)
	}

	out, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "generic_imap.get_folder_status", Credentials: credentials,
		Input: map[string]any{"folder": "INBOX"},
	})
	if err != nil {
		t.Fatalf("get_folder_status: %v", err)
	}
	status, ok := out.(mail.FolderStatus)
	if !ok || status.Folder != "INBOX" || status.Messages == nil || *status.Messages != 2 {
		t.Fatalf("get_folder_status = %#v", out)
	}

	out, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "generic_imap.search_emails", Credentials: credentials,
	})
	if err != nil {
		t.Fatalf("search_emails: %v", err)
	}
	search, ok := out.(mail.SearchResult)
	if !ok || search.Folder != "INBOX" || len(search.Emails) != 0 {
		t.Fatalf("search_emails = %#v", out)
	}

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "generic_imap.unknown", Credentials: credentials,
	})
	providertest.AssertRuntimeCode(t, err, "action_not_found")

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "generic_imap.search_emails", Credentials: credentials,
		Input: map[string]any{"since": "not-a-date"},
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	joined := fake.commandLog()
	if !strings.Contains(joined, "LOGIN \"agent@example.com\" \"secret-code\"") || !strings.Contains(joined, `LIST "" "*"`) {
		t.Fatalf("IMAP commands = %q", joined)
	}

	for _, bad := range []string{
		"", "not-json", `{"email":"bad","password":"p","imapHost":"127.0.0.1"}`,
		`{"email":"a@b.c","imapHost":"127.0.0.1"}`,
		`{"email":"a@b.c","password":"p","imapHost":"https://evil.test"}`,
		`{"email":"a@b.c","password":"p","imapHost":"127.0.0.1","smtpPort":"99999"}`,
	} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "generic_imap.list_folders", Credentials: bad,
		})
		providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
	}

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "generic_imap.list_folders",
		Credentials: `{"email":"agent@example.com","password":"wrong-code","imapHost":"127.0.0.1","smtpHost":"127.0.0.1"}`,
	})
	if err == nil || strings.Contains(err.Error(), "wrong-code") {
		t.Fatalf("upstream error or redaction failed: %v", err)
	}
}
