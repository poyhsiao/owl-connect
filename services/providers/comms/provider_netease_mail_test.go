package comms

import (
	"context"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/mail"
	"app/services/providers/providertest"
)

func TestNeteaseMailActions(t *testing.T) {
	t.Setenv("OOMOL_CONNECT_ALLOW_PRIVATE_NETWORK", "1")
	const code = "1234567890abcdef"
	fake, port := startFakeMailIMAP(t, code)
	executor := NewNeteaseMailExecutor()
	executor.protocol = mail.NewIMAPSMTPProtocolOnPort(port)
	translate := executor.translate
	executor.translate = func(ctx context.Context, raw string) (mail.Credential, error) {
		credential, err := translate(ctx, raw)
		if err != nil {
			return credential, err
		}
		credential.IMAPHost = "127.0.0.1"
		return credential, nil
	}
	credentials := `{"email":"user@163.com","authorizationCode":"` + code + `"}`

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "netease_mail.list_folders", Credentials: credentials,
	})
	if err != nil {
		t.Fatalf("list_folders: %v", err)
	}
	folders := out.(map[string]any)["folders"].([]mail.Folder)
	if len(folders) != 1 || folders[0].Path != "INBOX" {
		t.Fatalf("folders = %#v", folders)
	}

	out, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "netease_mail.get_folder_status", Credentials: credentials,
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
		ActionID: "netease_mail.search_emails", Credentials: credentials,
	})
	if err != nil {
		t.Fatalf("search_emails: %v", err)
	}
	search, ok := out.(mail.SearchResult)
	if !ok || search.Folder != "INBOX" || len(search.Emails) != 0 {
		t.Fatalf("search_emails = %#v", out)
	}

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "netease_mail.unknown", Credentials: credentials,
	})
	providertest.AssertRuntimeCode(t, err, "action_not_found")

	joined := fake.commandLog()
	if !strings.Contains(joined, "LOGIN \"user@163.com\" \""+code+"\"") || !strings.Contains(joined, `LIST "" "*"`) {
		t.Fatalf("IMAP commands = %q", joined)
	}

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "netease_mail.list_folders",
		Credentials: `{"email":"user@163.com","authorizationCode":"fedcba0987654321"}`,
	})
	if err == nil || strings.Contains(err.Error(), "fedcba0987654321") {
		t.Fatalf("upstream error or redaction failed: %v", err)
	}
}

func TestNeteaseMailCredentials(t *testing.T) {
	code := "1234567890abcdef"
	personal := NewNeteaseMailExecutor()
	credential, err := personal.translate(context.Background(), `{"email":"user@163.com","authorizationCode":"`+code+`"}`)
	if err != nil || credential.IMAPHost != "imap.163.com" || credential.SMTPHost != "smtp.163.com" || credential.AuthorizationCode != code {
		t.Fatalf("personal credential = %#v, %v", credential, err)
	}
	for domain, server := range neteaseMailServers {
		credential, err := personal.translate(context.Background(), `{"email":"user@`+domain+`","authorizationCode":"`+code+`"}`)
		if err != nil || credential.IMAPHost != server.imap || credential.SMTPHost != server.smtp {
			t.Fatalf("%s credential = %#v, %v", domain, credential, err)
		}
	}
	for _, bad := range []string{
		"", "not-json", `{"email":"user@gmail.com","authorizationCode":"` + code + `"}`,
		`{"email":"user@163.com","authorizationCode":"short"}`,
		`{"email":"user@163.com","authorizationCode":"1234567890abcdefg"}`,
		`{"email":"not-an-email","authorizationCode":"` + code + `"}`,
	} {
		_, err := personal.Execute(context.Background(), contract.ExecuteRequest{ActionID: "netease_mail.list_folders", Credentials: bad})
		providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
	}
}
