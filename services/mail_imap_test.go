package services

import (
	"bufio"
	"context"
	"crypto/tls"
	"fmt"
	"net"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

// fakeIMAPMessage is one mailbox message served by the fake IMAP server.
type fakeIMAPMessage struct {
	uid       int
	flags     []string
	header    string
	raw       string
	parts     map[string]string
	structure string
}

// fakeIMAPServer is a scripted IMAP4rev1 server for the protocol tests. It
// understands the commands the mail provider issues and keeps mailbox state
// so STORE and MOVE can be asserted.
type fakeIMAPServer struct {
	mu       sync.Mutex
	messages []*fakeIMAPMessage
	commands []string
}

func startFakeIMAPServer(t *testing.T, messages []*fakeIMAPMessage) (*fakeIMAPServer, string, int) {
	t.Helper()
	cert := testCertificate(t)
	listener, err := tls.Listen("tcp", "127.0.0.1:0", &tls.Config{Certificates: []tls.Certificate{cert}})
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	t.Cleanup(func() { _ = listener.Close() })
	server := &fakeIMAPServer{messages: messages}
	go func() {
		for {
			conn, err := listener.Accept()
			if err != nil {
				return
			}
			go server.serve(conn)
		}
	}()
	addr := listener.Addr().(*net.TCPAddr)

	return server, addr.IP.String(), addr.Port
}

func (s *fakeIMAPServer) serve(conn net.Conn) {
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
		s.handle(writer, fields[0], fields[1])
		_ = writer.Flush()
	}
}

func (s *fakeIMAPServer) handle(w *bufio.Writer, tag, command string) {
	switch {
	case strings.HasPrefix(command, "LOGIN"), strings.HasPrefix(command, "LIST"):
		fmt.Fprintf(w, "%s OK completed\r\n", tag)
	case strings.HasPrefix(command, "SELECT"), strings.HasPrefix(command, "EXAMINE"):
		s.mu.Lock()
		count := len(s.messages)
		s.mu.Unlock()
		fmt.Fprintf(w, "* %d EXISTS\r\n* OK [UIDVALIDITY 7] UIDs valid\r\n* OK [UIDNEXT 10] Predicted next UID\r\n%s OK [READ-WRITE] completed\r\n", count, tag)
	case strings.HasPrefix(command, "UID SEARCH"):
		s.handleSearch(w, tag, command)
	case strings.HasPrefix(command, "UID FETCH"):
		s.handleFetch(w, tag, command)
	case strings.HasPrefix(command, "UID STORE"):
		s.handleStore(w, tag, command)
	case strings.HasPrefix(command, "UID MOVE"), strings.HasPrefix(command, "UID COPY"),
		strings.HasPrefix(command, "UID EXPUNGE"), strings.HasPrefix(command, "EXPUNGE"):
		fmt.Fprintf(w, "%s OK completed\r\n", tag)
	case strings.HasPrefix(command, "STATUS"):
		s.handleStatus(w, tag)
	case strings.HasPrefix(command, "LOGOUT"):
		fmt.Fprintf(w, "* BYE logging out\r\n%s OK completed\r\n", tag)
	default:
		fmt.Fprintf(w, "%s OK completed\r\n", tag)
	}
}

func (s *fakeIMAPServer) handleSearch(w *bufio.Writer, tag, command string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	uids := make([]string, 0, len(s.messages))
	wanted := 0
	if strings.HasPrefix(command, "UID SEARCH UID ") {
		wanted, _ = strconv.Atoi(strings.TrimSpace(strings.TrimPrefix(command, "UID SEARCH UID ")))
	}
	for _, message := range s.messages {
		if wanted == 0 || message.uid == wanted {
			uids = append(uids, strconv.Itoa(message.uid))
		}
	}
	fmt.Fprintf(w, "* SEARCH %s\r\n%s OK completed\r\n", strings.Join(uids, " "), tag)
}

func (s *fakeIMAPServer) handleFetch(w *bufio.Writer, tag, command string) {
	rest := strings.TrimPrefix(command, "UID FETCH ")
	space := strings.Index(rest, " ")
	if space < 0 {
		fmt.Fprintf(w, "%s BAD malformed fetch\r\n", tag)
		return
	}
	set := rest[:space]
	items := strings.TrimSpace(rest[space+1:])
	if strings.HasPrefix(items, "(") && strings.HasSuffix(items, ")") {
		items = items[1 : len(items)-1]
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	sequence := 1
	for _, field := range strings.Split(set, ",") {
		uid, _ := strconv.Atoi(field)
		message := s.message(uid)
		if message == nil {
			continue
		}
		var b strings.Builder
		fmt.Fprintf(&b, "* %d FETCH (UID %d FLAGS (%s) RFC822.SIZE %d", sequence, uid, strings.Join(message.flags, " "), len(message.raw))
		if strings.Contains(items, "BODY.PEEK[HEADER") {
			fmt.Fprintf(&b, " BODY[HEADER.FIELDS (MESSAGE-ID SUBJECT FROM TO DATE)] {%d}\r\n%s", len(message.header), message.header)
		}
		if strings.Contains(items, "BODYSTRUCTURE") {
			b.WriteString(" BODYSTRUCTURE " + message.structure)
		}
		if strings.Contains(items, "BODY.PEEK[]") {
			fmt.Fprintf(&b, " BODY[] {%d}\r\n%s", len(message.raw), message.raw)
		} else if index := strings.Index(items, "BODY.PEEK["); index >= 0 {
			section := items[index+len("BODY.PEEK["):]
			if end := strings.Index(section, "]"); end >= 0 {
				section = section[:end]
			}
			if id := strings.TrimSuffix(section, ".MIME"); id != section {
				part := message.parts[id]
				fmt.Fprintf(&b, " BODY[%s.MIME] {%d}\r\n%s", id, len(part), part)
			}
		}
		b.WriteString(")\r\n")
		_, _ = w.WriteString(b.String())
		sequence++
	}
	fmt.Fprintf(w, "%s OK FETCH completed\r\n", tag)
}

func (s *fakeIMAPServer) handleStore(w *bufio.Writer, tag, command string) {
	fields := strings.Fields(strings.TrimPrefix(command, "UID STORE "))
	if len(fields) < 3 {
		fmt.Fprintf(w, "%s BAD malformed store\r\n", tag)
		return
	}
	uid, _ := strconv.Atoi(fields[0])
	op := fields[1]
	flags := strings.Trim(strings.Join(fields[2:], " "), "()")
	s.mu.Lock()
	defer s.mu.Unlock()
	message := s.message(uid)
	if message == nil {
		fmt.Fprintf(w, "%s OK completed\r\n", tag)
		return
	}
	for _, flag := range strings.Fields(flags) {
		if strings.HasPrefix(op, "+") {
			message.flags = append(message.flags, flag)
		} else {
			kept := message.flags[:0]
			for _, existing := range message.flags {
				if existing != flag {
					kept = append(kept, existing)
				}
			}
			message.flags = kept
		}
	}
	fmt.Fprintf(w, "* 1 FETCH (UID %d FLAGS (%s))\r\n%s OK completed\r\n", uid, strings.Join(message.flags, " "), tag)
}

func (s *fakeIMAPServer) handleStatus(w *bufio.Writer, tag string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	unseen := 0
	next := 1
	for _, message := range s.messages {
		if message.uid >= next {
			next = message.uid + 1
		}
		for _, flag := range message.flags {
			if strings.EqualFold(flag, `\Seen`) {
				unseen--
				break
			}
		}
		unseen++
	}
	fmt.Fprintf(w, "* STATUS \"INBOX\" (MESSAGES %d RECENT 0 UNSEEN %d UIDNEXT %d UIDVALIDITY 7)\r\n%s OK completed\r\n", len(s.messages), unseen, next, tag)
}

func (s *fakeIMAPServer) message(uid int) *fakeIMAPMessage {
	for _, message := range s.messages {
		if message.uid == uid {
			return message
		}
	}

	return nil
}

func (s *fakeIMAPServer) seenCommands() []string {
	s.mu.Lock()
	defer s.mu.Unlock()

	return append([]string{}, s.commands...)
}

func (s *fakeIMAPServer) messageFlags(uid int) []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	if message := s.message(uid); message != nil {
		return append([]string{}, message.flags...)
	}

	return nil
}

const imapMultipartRaw = "From: Alice <alice@example.com>\r\n" +
	"To: agent@example.com\r\n" +
	"Cc: carol@example.com\r\n" +
	"Subject: Quarterly report\r\n" +
	"Date: Mon, 01 Dec 2025 10:00:00 +0000\r\n" +
	"Message-ID: <original@example.com>\r\n" +
	"References: <root@example.com>\r\n" +
	"MIME-Version: 1.0\r\n" +
	"Content-Type: multipart/mixed; boundary=\"mix\"\r\n" +
	"\r\n" +
	"--mix\r\n" +
	"Content-Type: multipart/alternative; boundary=\"alt\"\r\n" +
	"\r\n" +
	"--alt\r\n" +
	"Content-Type: text/plain; charset=utf-8\r\n" +
	"\r\n" +
	"Hello from Alice\r\n" +
	"--alt\r\n" +
	"Content-Type: text/html; charset=utf-8\r\n" +
	"\r\n" +
	"<p>Hello from Alice</p>\r\n" +
	"--alt--\r\n" +
	"--mix\r\n" +
	"Content-Type: application/pdf; name=\"report.pdf\"\r\n" +
	"Content-Disposition: attachment; filename=\"report.pdf\"\r\n" +
	"Content-Transfer-Encoding: base64\r\n" +
	"\r\n" +
	"JVBERi0=\r\n" +
	"--mix--\r\n"

func imapTestMessages() []*fakeIMAPMessage {
	return []*fakeIMAPMessage{
		{
			uid: 1, flags: []string{`\Seen`},
			header:    "From: Bob <bob@example.com>\r\nTo: agent@example.com\r\nSubject: Plain hello\r\nDate: Sun, 30 Nov 2025 09:00:00 +0000\r\nMessage-ID: <plain@example.com>\r\n\r\n",
			raw:       "From: Bob <bob@example.com>\r\nTo: agent@example.com\r\nSubject: Plain hello\r\nDate: Sun, 30 Nov 2025 09:00:00 +0000\r\nMessage-ID: <plain@example.com>\r\nContent-Type: text/plain; charset=utf-8\r\n\r\nPlain body\r\n",
			parts:     map[string]string{},
			structure: `("TEXT" "PLAIN" ("CHARSET" "UTF-8") NIL NIL "7BIT" 11 1 NIL NIL NIL NIL)`,
		},
		{
			uid: 2, flags: []string{},
			header: "From: Alice <alice@example.com>\r\nTo: agent@example.com\r\nSubject: Quarterly report\r\nDate: Mon, 01 Dec 2025 10:00:00 +0000\r\nMessage-ID: <original@example.com>\r\n\r\n",
			raw:    imapMultipartRaw,
			parts: map[string]string{
				"1":   "Content-Type: multipart/alternative; boundary=\"alt\"\r\n\r\n",
				"1.1": "Content-Type: text/plain; charset=utf-8\r\n\r\nHello from Alice\r\n",
				"1.2": "Content-Type: text/html; charset=utf-8\r\n\r\n<p>Hello from Alice</p>\r\n",
				"2":   "Content-Type: application/pdf; name=\"report.pdf\"\r\nContent-Disposition: attachment; filename=\"report.pdf\"\r\nContent-Transfer-Encoding: base64\r\n\r\nJVBERi0=\r\n",
			},
			structure: `(("ALTERNATIVE" ("BOUNDARY" "alt")("TEXT" "PLAIN" ("CHARSET" "UTF-8") NIL NIL "7BIT" 16 1)("TEXT" "HTML" ("CHARSET" "UTF-8") NIL NIL "7BIT" 24 1) NIL NIL NIL)("APPLICATION" "PDF" ("NAME" "report.pdf") NIL NIL "BASE64" 8 NIL ("ATTACHMENT" ("FILENAME" "report.pdf")) NIL NIL) "MIXED" ("BOUNDARY" "mix") NIL NIL NIL)`,
		},
	}
}

func imapTestProtocol(port int) *imapSMTPProtocol {
	return &imapSMTPProtocol{Timeout: 3 * time.Second, imapPort: port}
}

func TestIMAPSearchEmailsFetchesSummaries(t *testing.T) {
	_, host, port := startFakeIMAPServer(t, imapTestMessages())
	unseen := true
	result, err := imapTestProtocol(port).SearchEmails(context.Background(), MailCredential{Email: "agent@example.com", AuthorizationCode: "secret", IMAPHost: host}, MailSearchInput{
		Folder: "INBOX", Unseen: &unseen, Subject: "report", Limit: 1,
	})
	if err != nil {
		t.Fatalf("search: %v", err)
	}
	if result.Folder != "INBOX" || len(result.Emails) != 1 {
		t.Fatalf("result = %+v", result)
	}
	summary := result.Emails[0]
	if summary.UID != 2 || summary.Subject != "Quarterly report" || summary.From == nil || summary.From.Email != "alice@example.com" {
		t.Fatalf("summary = %+v", summary)
	}
	if !summary.HasAttachments || summary.Seen {
		t.Fatalf("summary flags = %+v", summary)
	}
	if result.NextBeforeUID == nil || *result.NextBeforeUID != 2 {
		t.Fatalf("nextBeforeUid = %v, want 2", result.NextBeforeUID)
	}
}

func TestIMAPSearchEmailsSendsCriteria(t *testing.T) {
	server, host, port := startFakeIMAPServer(t, imapTestMessages())
	_, err := imapTestProtocol(port).SearchEmails(context.Background(), MailCredential{Email: "agent@example.com", AuthorizationCode: "secret", IMAPHost: host}, MailSearchInput{
		Folder: "Archive", From: "alice@example.com", Since: "2025-01-02",
	})
	if err != nil {
		t.Fatalf("search: %v", err)
	}
	joined := strings.Join(server.seenCommands(), "\n")
	for _, want := range []string{`EXAMINE "Archive"`, `UID SEARCH FROM "alice@example.com" SINCE 02-Jan-2025`} {
		if !strings.Contains(joined, want) {
			t.Fatalf("commands missing %q:\n%s", want, joined)
		}
	}
}

func TestIMAPFetchMessageParsesMIME(t *testing.T) {
	_, host, port := startFakeIMAPServer(t, imapTestMessages())
	message, err := imapTestProtocol(port).FetchMessage(context.Background(), MailCredential{Email: "agent@example.com", AuthorizationCode: "secret", IMAPHost: host}, MailMessageRef{Folder: "INBOX", UID: 2}, MailMessageFetchByteLimit)
	if err != nil {
		t.Fatalf("fetch: %v", err)
	}
	if message.Folder != "INBOX" || message.UID != 2 || message.Subject != "Quarterly report" {
		t.Fatalf("message = %+v", message.MailMessage)
	}
	if message.From == nil || message.From.Email != "alice@example.com" {
		t.Fatalf("from = %+v", message.From)
	}
	if len(message.Cc) != 1 || message.Cc[0].Email != "carol@example.com" {
		t.Fatalf("cc = %+v", message.Cc)
	}
	if message.InReplyTo != "" || len(message.References) != 1 || message.References[0] != "<root@example.com>" {
		t.Fatalf("thread headers = %q %v", message.InReplyTo, message.References)
	}
	if !strings.Contains(message.Text, "Hello from Alice") || !strings.Contains(message.Html, "<p>Hello from Alice</p>") {
		t.Fatalf("bodies = text %q html %q", message.Text, message.Html)
	}
	if len(message.Attachments) != 1 {
		t.Fatalf("attachments = %+v", message.Attachments)
	}
	attachment := message.Attachments[0]
	if attachment.AttachmentID != "2" || attachment.Filename != "report.pdf" || attachment.ContentType != "application/pdf" {
		t.Fatalf("attachment = %+v", attachment)
	}
}

func TestIMAPFetchMessageUnknownUID(t *testing.T) {
	_, host, port := startFakeIMAPServer(t, imapTestMessages())
	_, err := imapTestProtocol(port).FetchMessage(context.Background(), MailCredential{Email: "agent@example.com", AuthorizationCode: "secret", IMAPHost: host}, MailMessageRef{Folder: "INBOX", UID: 99}, MailMessageFetchByteLimit)
	if err != errMailUIDNotFound {
		t.Fatalf("err = %v, want errMailUIDNotFound", err)
	}
}

func TestIMAPDownloadAttachment(t *testing.T) {
	_, host, port := startFakeIMAPServer(t, imapTestMessages())
	content, err := imapTestProtocol(port).DownloadAttachment(context.Background(), MailCredential{Email: "agent@example.com", AuthorizationCode: "secret", IMAPHost: host}, MailMessageRef{Folder: "INBOX", UID: 2}, "2")
	if err != nil {
		t.Fatalf("download: %v", err)
	}
	if content.Filename != "report.pdf" || content.ContentType != "application/pdf" || string(content.Body) != "%PDF-" {
		t.Fatalf("content = %+v body = %q", content, content.Body)
	}
}

func TestIMAPSetSeenMoveAndDelete(t *testing.T) {
	server, host, port := startFakeIMAPServer(t, imapTestMessages())
	protocol := imapTestProtocol(port)
	credential := MailCredential{Email: "agent@example.com", AuthorizationCode: "secret", IMAPHost: host}
	ref := MailMessageRef{Folder: "INBOX", UID: 1}

	if err := protocol.SetSeen(context.Background(), credential, ref, false); err != nil {
		t.Fatalf("unsee: %v", err)
	}
	if flags := server.messageFlags(1); mailHasFlag(flags, `\Seen`) {
		t.Fatalf("flags = %v, want \\Seen removed", flags)
	}
	if err := protocol.SetSeen(context.Background(), credential, ref, true); err != nil {
		t.Fatalf("see: %v", err)
	}
	if flags := server.messageFlags(1); !mailHasFlag(flags, `\Seen`) {
		t.Fatalf("flags = %v, want \\Seen added", flags)
	}
	if err := protocol.MoveEmail(context.Background(), credential, ref, "Archive"); err != nil {
		t.Fatalf("move: %v", err)
	}
	if err := protocol.DeleteEmail(context.Background(), credential, ref); err != nil {
		t.Fatalf("delete: %v", err)
	}
	joined := strings.Join(server.seenCommands(), "\n")
	for _, want := range []string{`UID STORE 1 -FLAGS.SILENT (\Seen)`, `UID MOVE 1 "Archive"`, `UID STORE 1 +FLAGS.SILENT (\Deleted)`, `UID EXPUNGE 1`} {
		if !strings.Contains(joined, want) {
			t.Fatalf("commands missing %q:\n%s", want, joined)
		}
	}
}

func TestIMAPSetSeenUnknownUID(t *testing.T) {
	_, host, port := startFakeIMAPServer(t, imapTestMessages())
	err := imapTestProtocol(port).SetSeen(context.Background(), MailCredential{Email: "agent@example.com", AuthorizationCode: "secret", IMAPHost: host}, MailMessageRef{Folder: "INBOX", UID: 99}, true)
	if err != errMailUIDNotFound {
		t.Fatalf("err = %v, want errMailUIDNotFound", err)
	}
}

func TestIMAPFolderStatus(t *testing.T) {
	_, host, port := startFakeIMAPServer(t, imapTestMessages())
	status, err := imapTestProtocol(port).FolderStatus(context.Background(), MailCredential{Email: "agent@example.com", AuthorizationCode: "secret", IMAPHost: host}, "INBOX")
	if err != nil {
		t.Fatalf("status: %v", err)
	}
	if status.Folder != "INBOX" || status.Messages == nil || *status.Messages != 2 ||
		status.Unseen == nil || *status.Unseen != 1 || status.UIDNext == nil || *status.UIDNext != 3 ||
		status.UIDValidity == nil || *status.UIDValidity != "7" {
		t.Fatalf("status = %+v", status)
	}
}

func TestIMAPListFolders(t *testing.T) {
	_, host, port := startFakeIMAPServer(t, imapTestMessages())
	folders, err := imapTestProtocol(port).ListFolders(context.Background(), MailCredential{Email: "agent@example.com", AuthorizationCode: "secret", IMAPHost: host})
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	if len(folders) != 0 {
		t.Fatalf("folders = %+v", folders)
	}
}
