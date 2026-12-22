package services_test

// Optional smoke tests against a real IMAP/SMTP server. They are skipped
// unless OWL_MAIL_TEST_IMAP_HOST / OWL_MAIL_TEST_SMTP_HOST /
// OWL_MAIL_TEST_EMAIL / OWL_MAIL_TEST_PASSWORD are set, so `go test ./...`
// never touches the network. The reproducible flow is documented in
// spec/mail-smoke.md.

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"

	"app/services"
	"app/services/contract"
)

const (
	mailSmokeIMAPHostEnv = "OWL_MAIL_TEST_IMAP_HOST"
	mailSmokeSMTPHostEnv = "OWL_MAIL_TEST_SMTP_HOST"
	mailSmokeEmailEnv    = "OWL_MAIL_TEST_EMAIL"
	mailSmokePasswordEnv = "OWL_MAIL_TEST_PASSWORD"
	mailSmokeToEnv       = "OWL_MAIL_TEST_TO"
	mailSmokeSMTPPortEnv = "OWL_MAIL_TEST_SMTP_PORT"
	mailSmokeSecureEnv   = "OWL_MAIL_TEST_SMTP_SECURE"
)

type mailSmokeServer struct {
	imapHost   string
	smtpHost   string
	email      string
	password   string
	to         string
	smtpPort   int
	smtpSecure *bool
}

// requireIMAPSmokeServer skips unless an IMAP mailbox is configured.
func requireIMAPSmokeServer(t *testing.T) mailSmokeServer {
	t.Helper()
	server := mailSmokeServer{
		imapHost: os.Getenv(mailSmokeIMAPHostEnv),
		smtpHost: os.Getenv(mailSmokeSMTPHostEnv),
		email:    os.Getenv(mailSmokeEmailEnv),
		password: os.Getenv(mailSmokePasswordEnv),
		to:       os.Getenv(mailSmokeToEnv),
	}
	if server.imapHost == "" || server.email == "" || server.password == "" {
		t.Skipf("mail smoke: set %s, %s and %s to run against a real mailbox", mailSmokeIMAPHostEnv, mailSmokeEmailEnv, mailSmokePasswordEnv)
	}
	if server.to == "" {
		server.to = server.email
	}

	return server
}

// requireSMTPSmokeServer additionally requires an SMTP host.
func requireSMTPSmokeServer(t *testing.T) mailSmokeServer {
	t.Helper()
	server := requireIMAPSmokeServer(t)
	if server.smtpHost == "" {
		t.Skipf("mail smoke: set %s to send mail through a real server", mailSmokeSMTPHostEnv)
	}
	if raw := os.Getenv(mailSmokeSMTPPortEnv); raw != "" {
		port, err := strconv.Atoi(raw)
		if err != nil || port <= 0 || port > 65535 {
			t.Fatalf("mail smoke: %s = %q is not a port", mailSmokeSMTPPortEnv, raw)
		}
		server.smtpPort = port
	}
	if raw := os.Getenv(mailSmokeSecureEnv); raw != "" {
		secure, err := strconv.ParseBool(raw)
		if err != nil {
			t.Fatalf("mail smoke: %s = %q is not a bool", mailSmokeSecureEnv, raw)
		}
		server.smtpSecure = &secure
	}

	return server
}

func (s mailSmokeServer) credential(t *testing.T, password string) string {
	t.Helper()
	credential := map[string]any{
		"email":             s.email,
		"authorizationCode": password,
		"imapHost":          s.imapHost,
		"smtpHost":          s.smtpHost,
	}
	if s.smtpPort != 0 {
		credential["smtpPort"] = s.smtpPort
	}
	if s.smtpSecure != nil {
		credential["smtpSecure"] = *s.smtpSecure
	}
	raw, err := json.Marshal(credential)
	if err != nil {
		t.Fatalf("mail smoke: marshal credential: %v", err)
	}

	return string(raw)
}

func mailSmokeProvider() *contract.Provider {
	return services.MailProvider(services.MailProviderOptions{})
}

func mailSmokeExecute(t *testing.T, provider *contract.Provider, actionID, credential string, input map[string]any) (any, error) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()

	return provider.Executor.Execute(ctx, contract.ExecuteRequest{ActionID: actionID, Credentials: credential, Input: input})
}

// The real server must complete TLS, LOGIN and LIST.
func TestMailSmokeListFolders(t *testing.T) {
	server := requireIMAPSmokeServer(t)

	out, err := mailSmokeExecute(t, mailSmokeProvider(), services.MailActionListFolders, server.credential(t, server.password), nil)
	if err != nil {
		t.Fatalf("list_folders against %s: %v", server.imapHost, err)
	}
	body, ok := out.(map[string]any)
	if !ok {
		t.Fatalf("list_folders output = %T, want a folder map", out)
	}
	folders, ok := body["folders"].([]services.MailFolder)
	if !ok {
		t.Fatalf("folders = %T, want []services.MailFolder", body["folders"])
	}
	if len(folders) == 0 {
		t.Fatal("the server returned no folders")
	}
	for _, folder := range folders {
		if strings.EqualFold(folder.Path, "INBOX") {
			return
		}
	}
	t.Fatalf("folders = %+v, want an INBOX", folders)
}

// The real server must accept a multipart/alternative message whose subject
// is Chinese, which exercises MIME header encoding and the body parts.
func TestMailSmokeSendEmailWithChineseSubjectAndMultipart(t *testing.T) {
	server := requireSMTPSmokeServer(t)
	subject := "整合冒煙測試：中文主旨 ✓"
	input := map[string]any{
		"to":      []any{server.to},
		"subject": subject,
		"text":    "這是純文字內容。\n第二行。",
		"html":    "<p>這是 <strong>HTML</strong> 內容。</p>",
	}

	out, err := mailSmokeExecute(t, mailSmokeProvider(), services.MailActionSendEmail, server.credential(t, server.password), input)
	if err != nil {
		t.Fatalf("send_email against %s: %v", server.smtpHost, err)
	}
	result, ok := out.(services.MailSendResult)
	if !ok {
		t.Fatalf("send_email output = %T, want MailSendResult", out)
	}
	if result.MessageID == "" {
		t.Fatal("send_email returned no Message-ID")
	}
	for _, accepted := range result.Accepted {
		if accepted == server.to {
			return
		}
	}
	t.Fatalf("accepted = %v, want %s", result.Accepted, server.to)
}

// A wrong password must surface as the mail protocol error without echoing
// either password.
func TestMailSmokeMapsBadCredential(t *testing.T) {
	server := requireIMAPSmokeServer(t)
	const wrongPassword = "owl-smoke-wrong-password"

	_, err := mailSmokeExecute(t, mailSmokeProvider(), services.MailActionListFolders, server.credential(t, wrongPassword), nil)
	assertMailSmokeProtocolError(t, err, server.password, wrongPassword)
}

// An unreachable host must surface as the mail protocol error. The .invalid
// TLD is reserved and never resolves, so this fails at the network layer.
func TestMailSmokeMapsNetworkError(t *testing.T) {
	server := requireIMAPSmokeServer(t)
	server.imapHost = "mail-smoke.invalid"

	_, err := mailSmokeExecute(t, mailSmokeProvider(), services.MailActionListFolders, server.credential(t, server.password), nil)
	assertMailSmokeProtocolError(t, err, server.password)

	var dnsErr *net.DNSError
	if !errors.As(err, &dnsErr) && !strings.Contains(strings.ToLower(err.Error()), "connect") {
		t.Fatalf("err = %v, want a connection or DNS failure", err)
	}
}

func assertMailSmokeProtocolError(t *testing.T, err error, secrets ...string) {
	t.Helper()
	var runtimeErr *contract.RuntimeError
	if !errors.As(err, &runtimeErr) {
		t.Fatalf("err = %v (%T), want a RuntimeError", err, err)
	}
	if runtimeErr.Code != "mail_protocol_error" || runtimeErr.Status != 502 {
		t.Fatalf("err = %+v, want mail_protocol_error/502", runtimeErr)
	}
	for _, secret := range secrets {
		if secret != "" && strings.Contains(err.Error(), secret) {
			t.Fatalf("err = %v leaked a credential", err)
		}
	}
}
