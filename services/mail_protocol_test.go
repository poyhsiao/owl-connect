package services

import (
	"reflect"
	"strings"
	"testing"
)

func TestParseIMAPListLine(t *testing.T) {
	folder, ok := parseIMAPListLine(`* LIST (\HasNoChildren) "/" "INBOX"`)
	if !ok || folder.Path != "INBOX" || folder.Name != "INBOX" || folder.Delimiter != "/" ||
		!reflect.DeepEqual(folder.Flags, []string{`\HasNoChildren`}) {
		t.Fatalf("folder = %+v ok = %v", folder, ok)
	}
}

func TestParseIMAPListLineWithParenthesisInName(t *testing.T) {
	folder, ok := parseIMAPListLine(`* LIST (\HasNoChildren \Sent) "/" "Archive (2024)"`)
	if !ok {
		t.Fatal("line with a parenthesis in the folder name was skipped")
	}
	if folder.Path != "Archive (2024)" || folder.Name != "Archive (2024)" {
		t.Fatalf("folder = %+v, want the full path including the parenthesis", folder)
	}
	if !reflect.DeepEqual(folder.Flags, []string{`\HasNoChildren`, `\Sent`}) {
		t.Fatalf("flags = %v", folder.Flags)
	}
}

func TestParseIMAPListLineSkipsMalformedFlags(t *testing.T) {
	if folder, ok := parseIMAPListLine(`* LIST (\HasNoChildren "/" "INBOX"`); ok {
		t.Fatalf("malformed line parsed as %+v, want skipped", folder)
	}
	if _, ok := parseIMAPListLine(`* OK no list here`); ok {
		t.Fatal("non-LIST line was parsed")
	}
}

func TestIMAPQuotedStripsCommandInjection(t *testing.T) {
	quoted := imapQuoted("INBOX\r\na9 DELETE \"INBOX\"")
	if strings.ContainsAny(quoted, "\r\n") {
		t.Fatalf("quoted = %q, contains a line break", quoted)
	}
	if !strings.Contains(quoted, `\"INBOX\"`) {
		t.Fatalf("quoted = %q, want the quote escaped", quoted)
	}
}

func TestParseMailSendInputReadsOptionalAddresses(t *testing.T) {
	in, err := parseMailSendInput(map[string]any{
		"to":      []any{"to@example.com"},
		"cc":      []any{"cc@example.com"},
		"bcc":     []any{"bcc@example.com"},
		"replyTo": []any{"reply@example.com"},
		"subject": "hi",
		"text":    "body",
	})
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	if !reflect.DeepEqual(in.Cc, []string{"cc@example.com"}) ||
		!reflect.DeepEqual(in.Bcc, []string{"bcc@example.com"}) ||
		!reflect.DeepEqual(in.ReplyTo, []string{"reply@example.com"}) {
		t.Fatalf("input = %+v, want cc/bcc/replyTo parsed", in)
	}
}

func TestMailMessageCarriesMessageIDAndReplyTo(t *testing.T) {
	const id = "<test-id@mail.local>"
	message, err := mailMessage("from@example.com", MailSendInput{
		To:      []string{"to@example.com"},
		ReplyTo: []string{"reply@example.com"},
		Subject: "hi",
		Text:    "body",
	}, id)
	if err != nil {
		t.Fatalf("render: %v", err)
	}
	rendered := string(message)
	if !strings.Contains(rendered, "Message-ID: "+id+"\r\n") {
		t.Fatalf("message has no Message-ID header:\n%s", rendered)
	}
	if !strings.Contains(rendered, "Reply-To: reply@example.com\r\n") {
		t.Fatalf("message has no Reply-To header:\n%s", rendered)
	}
}
