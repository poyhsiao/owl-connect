package services

import (
	"bufio"
	"context"
	"crypto/tls"
	"encoding/base64"
	"net"
	"net/textproto"
	"strings"
	"testing"
	"time"
)

// bufferedConn hands bytes already buffered during the plaintext phase to the
// TLS server, which would otherwise miss the ClientHello.
type bufferedConn struct {
	net.Conn
	r *bufio.Reader
}

func (c *bufferedConn) Read(p []byte) (int, error) { return c.r.Read(p) }

type smtpServerOptions struct {
	implicitTLS       bool
	advertiseSTARTTLS bool
	rejectSTARTTLS    bool
	// authPayload, when set, makes the server advertise AUTH PLAIN and
	// accept only this exact base64 payload.
	authPayload string
}

// startSMTPServer is a minimal SMTP server for the protocol tests.
func startSMTPServer(t *testing.T, cert tls.Certificate, opts smtpServerOptions) (host string, port int, received <-chan string) {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	t.Cleanup(func() { _ = listener.Close() })
	lines := make(chan string, 64)
	go func() {
		conn, err := listener.Accept()
		if err != nil {
			return
		}
		defer conn.Close()
		if opts.implicitTLS {
			secure := tls.Server(conn, &tls.Config{Certificates: []tls.Certificate{cert}})
			if err := secure.Handshake(); err != nil {
				lines <- "implicit handshake error: " + err.Error()

				return
			}
			lines <- "implicit TLS"
			conn := textproto.NewConn(secure)
			_ = conn.PrintfLine("220 test.local ESMTP")
			serveSMTP(conn, lines, opts.authPayload)

			return
		}
		reader := bufio.NewReader(conn)
		_, _ = conn.Write([]byte("220 test.local ESMTP\r\n"))
		line, err := reader.ReadString('\n')
		if err != nil {
			return
		}
		lines <- strings.TrimSpace(line)
		if opts.advertiseSTARTTLS {
			_, _ = conn.Write([]byte("250-test.local\r\n250-AUTH PLAIN\r\n250 STARTTLS\r\n"))
		} else if opts.authPayload != "" {
			_, _ = conn.Write([]byte("250-test.local\r\n250 AUTH PLAIN\r\n"))
		} else {
			_, _ = conn.Write([]byte("250 test.local\r\n"))
		}
		line, err = reader.ReadString('\n')
		if err != nil {
			return
		}
		lines <- strings.TrimSpace(line)
		if opts.rejectSTARTTLS {
			_, _ = conn.Write([]byte("454 TLS not available\r\n"))

			return
		}
		_, _ = conn.Write([]byte("220 Ready to start TLS\r\n"))
		secure := tls.Server(&bufferedConn{Conn: conn, r: reader}, &tls.Config{Certificates: []tls.Certificate{cert}})
		if err := secure.Handshake(); err != nil {
			return
		}
		serveSMTP(textproto.NewConn(secure), lines, opts.authPayload)
	}()
	addr := listener.Addr().(*net.TCPAddr)

	return addr.IP.String(), addr.Port, lines
}

func serveSMTP(conn *textproto.Conn, received chan<- string, authPayload string) {
	for {
		line, err := conn.ReadLine()
		if err != nil {
			return
		}
		received <- line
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
				received <- body
			}
			_ = conn.PrintfLine("250 queued")
		default:
			_ = conn.PrintfLine("250 OK")
		}
	}
}

func drain(lines <-chan string) []string {
	seen := make([]string, 0, len(lines))
	for len(lines) > 0 {
		seen = append(seen, <-lines)
	}

	return seen
}

func TestSMTPImplicitTLSDecision(t *testing.T) {
	secure := true
	insecure := false
	for _, tc := range []struct {
		name   string
		port   int
		secure *bool
		want   bool
	}{
		{"port 465", 465, nil, true},
		{"port 587", 587, nil, false},
		{"port 25", 25, nil, false},
		{"smtpSecure on 587", 587, &secure, true},
		{"smtpSecure off 465", 465, &insecure, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := smtpUsesImplicitTLS(tc.port, tc.secure); got != tc.want {
				t.Fatalf("smtpUsesImplicitTLS(%d, %v) = %v, want %v", tc.port, tc.secure, got, tc.want)
			}
		})
	}
}

func smtpAuthPayload(email, code string) string {
	return base64.StdEncoding.EncodeToString([]byte("\x00" + email + "\x00" + code))
}

// BDD misc-services.feature scenario 9: port 465 speaks implicit TLS and never
// sends STARTTLS.
func TestSMTPSendMailUsesImplicitTLS(t *testing.T) {
	host, port, received := startSMTPServer(t, testCertificate(t), smtpServerOptions{
		implicitTLS: true,
		authPayload: smtpAuthPayload("sender@example.com", "secret-app-password"),
	})
	protocol := &imapSMTPProtocol{Timeout: 3 * time.Second}
	secure := true
	result, err := protocol.SendMail(context.Background(), MailCredential{
		Email: "sender@example.com", AuthorizationCode: "secret-app-password", SMTPHost: host, SMTPPort: port, SMTPSecure: &secure,
	}, MailSendInput{To: []string{"rcpt@example.com"}, Subject: "hi", Text: "body"})
	if err != nil {
		t.Fatalf("send: %v (server saw %q)", err, drain(received))
	}
	if len(result.Accepted) != 1 || result.Accepted[0] != "rcpt@example.com" {
		t.Fatalf("accepted = %v", result.Accepted)
	}
	joined := strings.Join(drain(received), "\n")
	if strings.Contains(joined, "STARTTLS") {
		t.Fatalf("implicit TLS must not send STARTTLS:\n%s", joined)
	}
	if strings.Count(joined, "EHLO") != 1 {
		t.Fatalf("expected a single EHLO on implicit TLS:\n%s", joined)
	}
	if !strings.Contains(joined, "AUTH PLAIN") {
		t.Fatalf("server advertised AUTH but the client did not authenticate:\n%s", joined)
	}
}

func TestSMTPSendMailUpgradesWithStartTLS(t *testing.T) {
	host, port, received := startSMTPServer(t, testCertificate(t), smtpServerOptions{
		advertiseSTARTTLS: true,
		authPayload:       smtpAuthPayload("sender@example.com", "secret-app-password"),
	})
	protocol := &imapSMTPProtocol{Timeout: 3 * time.Second}
	result, err := protocol.SendMail(context.Background(), MailCredential{
		Email: "sender@example.com", AuthorizationCode: "secret-app-password", SMTPHost: host, SMTPPort: port,
	}, MailSendInput{To: []string{"rcpt@example.com"}, Subject: "hi", Text: "body"})
	if err != nil {
		t.Fatalf("send: %v", err)
	}
	if len(result.Accepted) != 1 || result.Accepted[0] != "rcpt@example.com" {
		t.Fatalf("accepted = %v", result.Accepted)
	}
	joined := strings.Join(drain(received), "\n")
	if !strings.Contains(joined, "STARTTLS") {
		t.Fatalf("server saw no STARTTLS:\n%s", joined)
	}
	if strings.Count(joined, "EHLO") != 2 {
		t.Fatalf("expected EHLO before and after STARTTLS:\n%s", joined)
	}
	if !strings.Contains(joined, "AUTH PLAIN") {
		t.Fatalf("server advertised AUTH but the client did not authenticate:\n%s", joined)
	}
}

// BDD misc-services.feature scenario 5: a failed SMTP AUTH is reported clearly
// without echoing the credential.
func TestSMTPSendMailFailsOnBadCredential(t *testing.T) {
	host, port, received := startSMTPServer(t, testCertificate(t), smtpServerOptions{
		implicitTLS: true,
		authPayload: smtpAuthPayload("sender@example.com", "secret-app-password"),
	})
	protocol := &imapSMTPProtocol{Timeout: 3 * time.Second}
	secure := true
	_, err := protocol.SendMail(context.Background(), MailCredential{
		Email: "sender@example.com", AuthorizationCode: "wrong-password", SMTPHost: host, SMTPPort: port, SMTPSecure: &secure,
	}, MailSendInput{To: []string{"rcpt@example.com"}, Subject: "hi", Text: "body"})
	if err == nil {
		t.Fatal("expected an authentication error")
	}
	if !strings.Contains(err.Error(), "authentication failed") {
		t.Fatalf("err = %v, want an authentication failure", err)
	}
	if strings.Contains(err.Error(), "wrong-password") {
		t.Fatalf("error leaked the credential: %v", err)
	}
	if joined := strings.Join(drain(received), "\n"); !strings.Contains(joined, "AUTH PLAIN") {
		t.Fatalf("client never attempted AUTH:\n%s", joined)
	}
}

// BDD misc-services.feature scenario 8: cc and bcc both get an envelope
// recipient, Cc and Reply-To appear in the headers, and Bcc does not.
func TestSMTPSendMailCcBccAndReplyTo(t *testing.T) {
	host, port, received := startSMTPServer(t, testCertificate(t), smtpServerOptions{
		implicitTLS: true,
		authPayload: smtpAuthPayload("sender@example.com", "secret-app-password"),
	})
	protocol := &imapSMTPProtocol{Timeout: 3 * time.Second}
	secure := true
	_, err := protocol.SendMail(context.Background(), MailCredential{
		Email: "sender@example.com", AuthorizationCode: "secret-app-password", SMTPHost: host, SMTPPort: port, SMTPSecure: &secure,
	}, MailSendInput{
		To:      []string{"to@example.com"},
		Cc:      []string{"cc@example.com"},
		Bcc:     []string{"bcc@example.com"},
		ReplyTo: []string{"reply@example.com"},
		Subject: "hi",
		Text:    "body",
	})
	if err != nil {
		t.Fatalf("send: %v (server saw %q)", err, drain(received))
	}
	joined := strings.Join(drain(received), "\n")
	for _, want := range []string{
		"RCPT TO:<to@example.com>",
		"RCPT TO:<cc@example.com>",
		"RCPT TO:<bcc@example.com>",
		"Cc: cc@example.com",
		"Reply-To: reply@example.com",
	} {
		if !strings.Contains(joined, want) {
			t.Fatalf("server saw no %q:\n%s", want, joined)
		}
	}
	if strings.Contains(joined, "Bcc:") {
		t.Fatalf("Bcc leaked into the message headers:\n%s", joined)
	}
}

func TestSMTPSendMailReportsRejectedSTARTTLSWithoutCredential(t *testing.T) {
	host, port, _ := startSMTPServer(t, testCertificate(t), smtpServerOptions{advertiseSTARTTLS: true, rejectSTARTTLS: true})
	protocol := &imapSMTPProtocol{Timeout: 3 * time.Second}
	_, err := protocol.SendMail(context.Background(), MailCredential{
		Email: "sender@example.com", AuthorizationCode: "secret-app-password", SMTPHost: host, SMTPPort: port,
	}, MailSendInput{To: []string{"rcpt@example.com"}, Subject: "hi", Text: "body"})
	if err == nil {
		t.Fatal("expected an error when the server rejects STARTTLS")
	}
	if strings.Contains(err.Error(), "secret-app-password") {
		t.Fatalf("error leaked the credential: %v", err)
	}
}
