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

func mailTestTLSCertificate(t *testing.T) tls.Certificate {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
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
		t.Fatal(err)
	}
	keyDER, err := x509.MarshalECPrivateKey(key)
	if err != nil {
		t.Fatal(err)
	}
	certPEM := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})
	path := filepath.Join(t.TempDir(), "cert.pem")
	if err := os.WriteFile(path, certPEM, 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("SSL_CERT_FILE", path)
	cert, err := tls.X509KeyPair(certPEM, pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: keyDER}))
	if err != nil {
		t.Fatal(err)
	}

	return cert
}

type fakeMailIMAP struct {
	mu       sync.Mutex
	commands []string
}

func startFakeMailIMAP(t *testing.T) (*fakeMailIMAP, int) {
	t.Helper()
	cert := mailTestTLSCertificate(t)
	listener, err := tls.Listen("tcp", "127.0.0.1:0", &tls.Config{Certificates: []tls.Certificate{cert}})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = listener.Close() })
	server := &fakeMailIMAP{}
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
			if !strings.Contains(command, `"secret-code"`) {
				_, _ = writer.WriteString(tag + " NO bad credentials\r\n")
			} else {
				_, _ = writer.WriteString(tag + " OK logged in\r\n")
			}
		case strings.HasPrefix(command, `LIST ""`):
			_, _ = writer.WriteString("* LIST (\\HasNoChildren) \"/\" \"INBOX\"\r\n")
			_, _ = writer.WriteString(tag + " OK list complete\r\n")
		case strings.HasPrefix(command, "LOGOUT"):
			_, _ = writer.WriteString("* BYE bye\r\n")
			_, _ = writer.WriteString(tag + " OK logout\r\n")
			return
		default:
			_, _ = writer.WriteString(tag + " OK done\r\n")
		}
		_ = writer.Flush()
	}
}

func TestGenericIMAPMailActions(t *testing.T) {
	t.Setenv("OOMOL_CONNECT_ALLOW_PRIVATE_NETWORK", "1")
	fake, port := startFakeMailIMAP(t)
	executor := NewGenericIMAPExecutor()
	executor.protocol = mail.NewIMAPSMTPProtocolOnPort(port)
	credentials := `{"email":"agent@example.com","password":"secret-code","imapHost":"127.0.0.1","smtpHost":"127.0.0.1"}`

	for _, service := range []string{"generic_imap", "netease_mail", "netease_enterprise_mail"} {
		if service != "generic_imap" {
			continue
		}
		out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID:    service + ".list_folders",
			Credentials: credentials,
		})
		if err != nil {
			t.Fatalf("list_folders: %v", err)
		}
		folders := out.(map[string]any)["folders"].([]mail.Folder)
		if len(folders) != 1 || folders[0].Path != "INBOX" {
			t.Fatalf("folders = %#v", folders)
		}
		_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID:    service + ".unknown",
			Credentials: credentials,
		})
		providertest.AssertRuntimeCode(t, err, "action_not_found")
	}
	fake.mu.Lock()
	joined := strings.Join(fake.commands, "\n")
	fake.mu.Unlock()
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

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "generic_imap.list_folders",
		Credentials: `{"email":"agent@example.com","password":"wrong-code","imapHost":"127.0.0.1","smtpHost":"127.0.0.1"}`,
	})
	if err == nil || strings.Contains(err.Error(), "wrong-code") {
		t.Fatalf("upstream error or redaction failed: %v", err)
	}
}

func TestNeteaseMailCredentials(t *testing.T) {
	code := "1234567890abcdef"
	personal := NewNeteaseMailExecutor()
	credential, err := personal.translate(`{"email":"user@163.com","authorizationCode":"` + code + `"}`)
	if err != nil || credential.IMAPHost != "imap.163.com" || credential.SMTPHost != "smtp.163.com" || credential.AuthorizationCode != code {
		t.Fatalf("personal credential = %#v, %v", credential, err)
	}
	for _, bad := range []string{"", "not-json", `{"email":"user@gmail.com","authorizationCode":"` + code + `"}`, `{"email":"user@163.com","authorizationCode":"short"}`} {
		_, err := personal.Execute(context.Background(), contract.ExecuteRequest{ActionID: "netease_mail.list_folders", Credentials: bad})
		providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
	}

	enterprise := NewNeteaseEnterpriseMailExecutor()
	entCredential, err := enterprise.translate(`{"email":"user@corp.example.com","authorizationCode":"app-password"}`)
	if err != nil || entCredential.IMAPHost != "imaphz.qiye.163.com" || entCredential.SMTPPort != 994 || entCredential.SMTPSecure == nil || !*entCredential.SMTPSecure {
		t.Fatalf("enterprise credential = %#v, %v", entCredential, err)
	}
	_, err = enterprise.Execute(context.Background(), contract.ExecuteRequest{ActionID: "netease_enterprise_mail.list_folders", Credentials: `{"email":"user@corp.example.com","authorizationCode":""}`})
	providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
}
