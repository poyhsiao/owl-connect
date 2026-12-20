package services

import (
	"bufio"
	"bytes"
	"context"
	"crypto/tls"
	"encoding/base64"
	"fmt"
	"mime"
	"mime/multipart"
	"mime/quotedprintable"
	"net"
	"net/textproto"
	"strconv"
	"strings"
	"sync/atomic"
	"time"
)

// Mail server defaults mirror the upstream IMAP/SMTP integration.
const (
	MailIMAPPort          = 993
	MailSMTPPort          = 465
	MailConnectionTimeout = 30 * time.Second
)

// imapSMTPProtocol is the Go-native mailbox transport: IMAP over implicit TLS
// for reads, SMTP (implicit TLS or STARTTLS) for sending.
type imapSMTPProtocol struct {
	Timeout time.Duration
}

// NewIMAPSMTPProtocol returns the production mailbox transport.
func NewIMAPSMTPProtocol() MailProtocol {
	return &imapSMTPProtocol{Timeout: MailConnectionTimeout}
}

func (p *imapSMTPProtocol) timeout() time.Duration {
	if p.Timeout <= 0 {
		return MailConnectionTimeout
	}

	return p.Timeout
}

func (p *imapSMTPProtocol) dialTLS(ctx context.Context, host string, port int) (*tls.Conn, *bufio.Reader, error) {
	dialer := &net.Dialer{Timeout: p.timeout()}
	conn, err := dialer.DialContext(ctx, "tcp", net.JoinHostPort(host, strconv.Itoa(port)))
	if err != nil {
		return nil, nil, fmt.Errorf("connect %s:%d: %w", host, port, err)
	}
	_ = conn.SetDeadline(time.Now().Add(p.timeout()))
	secure := tls.Client(conn, &tls.Config{ServerName: host, MinVersion: tls.VersionTLS12})
	if err := secure.HandshakeContext(ctx); err != nil {
		_ = conn.Close()
		return nil, nil, fmt.Errorf("tls handshake %s:%d: %w", host, port, err)
	}

	return secure, bufio.NewReader(secure), nil
}

// imapClient is a minimal IMAP4rev1 client: enough for LOGIN, LIST, SELECT and
// FETCH of envelope and body metadata.
type imapClient struct {
	conn *tls.Conn
	text *textproto.Reader
	w    *textproto.Writer
}

func (p *imapSMTPProtocol) dialIMAP(ctx context.Context, credential MailCredential) (*imapClient, error) {
	host := credential.IMAPHost
	if host == "" {
		return nil, runtimeErr(ErrCredentialInvalid, "The mail Connection needs imapHost.")
	}
	conn, reader, err := p.dialTLS(ctx, host, MailIMAPPort)
	if err != nil {
		return nil, err
	}
	client := &imapClient{conn: conn, text: textproto.NewReader(reader), w: textproto.NewWriter(bufio.NewWriter(conn))}
	if err := client.expect("* OK"); err != nil {
		_ = conn.Close()
		return nil, err
	}
	if err := client.command("LOGIN " + imapQuoted(credential.Email) + " " + imapQuoted(credential.AuthorizationCode)); err != nil {
		_ = conn.Close()
		return nil, err
	}

	return client, nil
}

func (c *imapClient) expect(prefix string) error {
	for {
		line, err := c.text.ReadLine()
		if err != nil {
			return err
		}
		if strings.HasPrefix(line, prefix) {
			return nil
		}
		if strings.HasPrefix(line, "* BYE") {
			return fmt.Errorf("imap: server closed: %s", line)
		}
	}
}

func (c *imapClient) command(command string) error {
	if err := c.w.PrintfLine("a1 %s", command); err != nil {
		return err
	}
	for {
		line, err := c.text.ReadLine()
		if err != nil {
			return err
		}
		if strings.HasPrefix(line, "a1 OK") {
			return nil
		}
		if strings.HasPrefix(line, "a1 NO") || strings.HasPrefix(line, "a1 BAD") {
			return fmt.Errorf("imap: %s", line)
		}
	}
}

func (c *imapClient) Close() error {
	_ = c.w.PrintfLine("a2 LOGOUT")
	return c.conn.Close()
}

func (p *imapSMTPProtocol) ValidateIMAP(ctx context.Context, credential MailCredential) error {
	client, err := p.dialIMAP(ctx, credential)
	if err != nil {
		return err
	}

	return client.Close()
}

func (p *imapSMTPProtocol) ValidateSMTP(ctx context.Context, credential MailCredential) error {
	client, err := p.dialSMTP(ctx, credential)
	if err != nil {
		return err
	}

	return client.Close()
}

func (p *imapSMTPProtocol) ListFolders(ctx context.Context, credential MailCredential) ([]MailFolder, error) {
	client, err := p.dialIMAP(ctx, credential)
	if err != nil {
		return nil, err
	}
	defer client.Close()

	if err := client.w.PrintfLine("a3 LIST " + `""` + ` "*"`); err != nil {
		return nil, err
	}
	folders := make([]MailFolder, 0)
	for {
		line, err := client.text.ReadLine()
		if err != nil {
			return nil, err
		}
		if strings.HasPrefix(line, "a3 OK") {
			return folders, nil
		}
		if strings.HasPrefix(line, "a3 NO") || strings.HasPrefix(line, "a3 BAD") {
			return nil, fmt.Errorf("imap: %s", line)
		}
		if folder, ok := parseIMAPListLine(line); ok {
			folders = append(folders, folder)
		}
	}
}

// parseIMAPListLine reads `* LIST (\HasNoChildren) "/" "INBOX"`.
func parseIMAPListLine(line string) (MailFolder, bool) {
	if !strings.HasPrefix(line, "* LIST ") {
		return MailFolder{}, false
	}
	rest := strings.TrimPrefix(line, "* LIST ")
	open := strings.Index(rest, "(")
	if open < 0 {
		return MailFolder{}, false
	}
	close := strings.Index(rest[open+1:], ")")
	if close < 0 {
		return MailFolder{}, false
	}
	flags := strings.Fields(rest[open+1 : open+1+close])
	quoted := imapQuotedValues(rest)
	if len(quoted) < 2 {
		return MailFolder{}, false
	}
	path := quoted[len(quoted)-1]
	name := path
	if index := strings.LastIndex(path, quoted[len(quoted)-2]); index >= 0 {
		name = path[index+len(quoted[len(quoted)-2]):]
	}

	return MailFolder{Path: path, Name: name, Delimiter: quoted[len(quoted)-2], Flags: flags}, true
}

func imapQuotedValues(s string) []string {
	values := make([]string, 0, 2)
	for {
		start := strings.Index(s, `"`)
		if start < 0 {
			return values
		}
		s = s[start+1:]
		end := strings.Index(s, `"`)
		if end < 0 {
			return values
		}
		values = append(values, s[:end])
		s = s[end+1:]
	}
}

func imapQuoted(value string) string {
	return `"` + strings.NewReplacer(`\`, `\\`, `"`, `\"`).Replace(value) + `"`
}

// command sends one SMTP verb and requires the expected reply code.
func (c *smtpClient) command(code int, format string, args ...any) error {
	if err := c.text.PrintfLine(format, args...); err != nil {
		return err
	}
	_, _, err := c.text.ReadResponse(code)

	return err
}

// data sends the message body, dot-stuffed and CRLF terminated.
func (c *smtpClient) data(message []byte) error {
	if err := c.command(354, "DATA"); err != nil {
		return err
	}
	lines := strings.Split(strings.ReplaceAll(string(message), "\r\n", "\n"), "\n")
	for _, line := range lines {
		if strings.HasPrefix(line, ".") {
			line = "." + line
		}
		if _, err := c.text.W.WriteString(line + "\r\n"); err != nil {
			return err
		}
	}
	if _, err := c.text.W.WriteString(".\r\n"); err != nil {
		return err
	}
	if err := c.text.W.Flush(); err != nil {
		return err
	}
	_, _, err := c.text.ReadResponse(250)

	return err
}

func mailRecipients(addresses []string) []string {
	seen := make(map[string]bool, len(addresses))
	out := make([]string, 0, len(addresses))
	for _, address := range addresses {
		address = strings.TrimSpace(address)
		if address == "" || seen[address] {
			continue
		}
		seen[address] = true
		out = append(out, address)
	}

	return out
}

// mailMessage renders a minimal RFC 5322 message, multipart when both text
// and HTML bodies are supplied. messageID is written verbatim so the caller
// reports exactly the header it sent.
func mailMessage(from string, in MailSendInput, messageID string) ([]byte, error) {
	var body bytes.Buffer
	header := func(key, value string) {
		body.WriteString(key + ": " + value + "\r\n")
	}
	header("From", from)
	header("To", strings.Join(in.To, ", "))
	if len(in.Cc) > 0 {
		header("Cc", strings.Join(in.Cc, ", "))
	}
	if len(in.ReplyTo) > 0 {
		header("Reply-To", strings.Join(in.ReplyTo, ", "))
	}
	header("Subject", mime.QEncoding.Encode("utf-8", in.Subject))
	header("Date", time.Now().Format(time.RFC1123Z))
	header("Message-ID", messageID)
	header("MIME-Version", "1.0")
	if in.Html != "" && in.Text != "" {
		var writer *multipart.Writer
		writer = multipart.NewWriter(&body)
		header("Content-Type", "multipart/alternative; boundary=\""+writer.Boundary()+"\"")
		body.WriteString("\r\n")
		for _, part := range []struct{ kind, value string }{{"text/plain", in.Text}, {"text/html", in.Html}} {
			partHeader := textproto.MIMEHeader{}
			partHeader.Set("Content-Type", part.kind+"; charset=utf-8")
			partHeader.Set("Content-Transfer-Encoding", "quoted-printable")
			section, err := writer.CreatePart(partHeader)
			if err != nil {
				return nil, err
			}
			qp := quotedprintable.NewWriter(section)
			if _, err := qp.Write([]byte(part.value)); err != nil {
				return nil, err
			}
			if err := qp.Close(); err != nil {
				return nil, err
			}
		}
		if err := writer.Close(); err != nil {
			return nil, err
		}

		return body.Bytes(), nil
	}
	kind, value := "text/plain", in.Text
	if in.Html != "" {
		kind, value = "text/html", in.Html
	}
	header("Content-Type", kind+"; charset=utf-8")
	header("Content-Transfer-Encoding", "quoted-printable")
	body.WriteString("\r\n")
	qp := quotedprintable.NewWriter(&body)
	if _, err := qp.Write([]byte(value)); err != nil {
		return nil, err
	}
	if err := qp.Close(); err != nil {
		return nil, err
	}

	return body.Bytes(), nil
}

var messageIDSeq atomic.Uint64

func messageID() string {
	return fmt.Sprintf("<%d.%d@mail.local>", time.Now().UnixNano(), messageIDSeq.Add(1))
}

type smtpClient struct {
	conn net.Conn
	text *textproto.Conn
	host string
	auth bool
}

// smtpUsesImplicitTLS reports whether SMTP starts with TLS established: port
// 465, or an explicit smtpSecure credential. 587/25 start in plaintext.
func smtpUsesImplicitTLS(port int, secure *bool) bool {
	return port == MailSMTPPort || (secure != nil && *secure)
}

func (p *imapSMTPProtocol) dialSMTP(ctx context.Context, credential MailCredential) (*smtpClient, error) {
	if credential.SMTPHost == "" {
		return nil, runtimeErr(ErrCredentialInvalid, "The mail Connection needs smtpHost.")
	}
	port := credential.SMTPPort
	if port == 0 {
		port = MailSMTPPort
	}
	if smtpUsesImplicitTLS(port, credential.SMTPSecure) {
		conn, _, err := p.dialTLS(ctx, credential.SMTPHost, port)
		if err != nil {
			return nil, err
		}
		client := &smtpClient{conn: conn, text: textproto.NewConn(conn), host: credential.SMTPHost}
		if err := client.hello(); err != nil {
			_ = conn.Close()
			return nil, err
		}
		if err := client.authenticate(credential.Email, credential.AuthorizationCode); err != nil {
			_ = conn.Close()
			return nil, err
		}

		return client, nil
	}
	conn, err := (&net.Dialer{Timeout: p.timeout()}).DialContext(ctx, "tcp", net.JoinHostPort(credential.SMTPHost, strconv.Itoa(port)))
	if err != nil {
		return nil, fmt.Errorf("connect %s:%d: %w", credential.SMTPHost, port, err)
	}
	_ = conn.SetDeadline(time.Now().Add(p.timeout()))
	client := &smtpClient{conn: conn, text: textproto.NewConn(conn), host: credential.SMTPHost}
	if err := client.startTLS(ctx); err != nil {
		_ = conn.Close()
		return nil, err
	}
	if err := client.authenticate(credential.Email, credential.AuthorizationCode); err != nil {
		_ = conn.Close()
		return nil, err
	}

	return client, nil
}

func (c *smtpClient) hello() error {
	if _, _, err := c.text.ReadResponse(220); err != nil {
		return err
	}

	return c.ehlo()
}

// ehlo greets the server and remembers whether it advertises AUTH.
func (c *smtpClient) ehlo() error {
	if err := c.text.PrintfLine("EHLO %s", c.host); err != nil {
		return err
	}
	_, message, err := c.text.ReadResponse(250)
	if err != nil {
		return err
	}
	c.auth = false
	for _, line := range strings.Split(message, "\n") {
		if fields := strings.Fields(strings.ToUpper(line)); len(fields) > 0 && fields[0] == "AUTH" {
			c.auth = true
		}
	}

	return nil
}

// authenticate sends AUTH PLAIN when the server advertised it. The credential
// is the mailbox authorization code, never logged.
func (c *smtpClient) authenticate(email, code string) error {
	if !c.auth {
		return nil
	}
	payload := base64.StdEncoding.EncodeToString([]byte("\x00" + email + "\x00" + code))
	if err := c.command(235, "AUTH PLAIN %s", payload); err != nil {
		return fmt.Errorf("smtp authentication failed: %w", err)
	}

	return nil
}

// startTLS upgrades a plaintext connection and greets the server again.
func (c *smtpClient) startTLS(ctx context.Context) error {
	if err := c.hello(); err != nil {
		return err
	}
	if err := c.command(220, "STARTTLS"); err != nil {
		return err
	}
	secure := tls.Client(c.conn, &tls.Config{ServerName: c.host, MinVersion: tls.VersionTLS12})
	if deadline, ok := ctx.Deadline(); ok {
		_ = secure.SetDeadline(deadline)
	}
	if err := secure.HandshakeContext(ctx); err != nil {
		return fmt.Errorf("tls handshake %s: %w", c.host, err)
	}
	c.conn = secure
	c.text = textproto.NewConn(secure)

	return c.ehlo()
}

func (c *smtpClient) Close() error {
	_ = c.text.PrintfLine("QUIT")
	_, _, _ = c.text.ReadResponse(221)

	return c.conn.Close()
}

func (p *imapSMTPProtocol) SendMail(ctx context.Context, credential MailCredential, in MailSendInput) (MailSendResult, error) {
	client, err := p.dialSMTP(ctx, credential)
	if err != nil {
		return MailSendResult{}, err
	}
	defer client.Close()

	to := mailRecipients(append(append(append([]string{}, in.To...), in.Cc...), in.Bcc...))
	if err := client.command(250, "MAIL FROM:<%s>", credential.Email); err != nil {
		return MailSendResult{}, err
	}
	for _, address := range to {
		if err := client.command(250, "RCPT TO:<%s>", address); err != nil {
			return MailSendResult{}, err
		}
	}
	id := messageID()
	message, err := mailMessage(credential.Email, in, id)
	if err != nil {
		return MailSendResult{}, err
	}
	if err := client.data(message); err != nil {
		return MailSendResult{}, err
	}

	return MailSendResult{Accepted: to, MessageID: id}, nil
}
