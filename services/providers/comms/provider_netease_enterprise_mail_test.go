package comms

import (
	"context"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/mail"
	"app/services/providers/providertest"
)

func TestNeteaseEnterpriseMailActions(t *testing.T) {
	t.Setenv("OOMOL_CONNECT_ALLOW_PRIVATE_NETWORK", "1")
	fake, port := startFakeMailIMAP(t, "app-password")
	executor := NewNeteaseEnterpriseMailExecutor()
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
	credentials := `{"email":"user@corp.example.com","authorizationCode":"app-password"}`

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "netease_enterprise_mail.list_folders", Credentials: credentials,
	})
	if err != nil {
		t.Fatalf("list_folders: %v", err)
	}
	folders := out.(map[string]any)["folders"].([]mail.Folder)
	if len(folders) != 1 || folders[0].Path != "INBOX" {
		t.Fatalf("folders = %#v", folders)
	}

	out, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "netease_enterprise_mail.get_folder_status", Credentials: credentials,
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
		ActionID: "netease_enterprise_mail.search_emails", Credentials: credentials,
	})
	if err != nil {
		t.Fatalf("search_emails: %v", err)
	}
	search, ok := out.(mail.SearchResult)
	if !ok || search.Folder != "INBOX" || len(search.Emails) != 0 {
		t.Fatalf("search_emails = %#v", out)
	}

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "netease_enterprise_mail.unknown", Credentials: credentials,
	})
	providertest.AssertRuntimeCode(t, err, "action_not_found")

	joined := fake.commandLog()
	if !strings.Contains(joined, "LOGIN \"user@corp.example.com\" \"app-password\"") || !strings.Contains(joined, `LIST "" "*"`) {
		t.Fatalf("IMAP commands = %q", joined)
	}

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "netease_enterprise_mail.list_folders",
		Credentials: `{"email":"user@corp.example.com","authorizationCode":"wrong-password"}`,
	})
	if err == nil || strings.Contains(err.Error(), "wrong-password") {
		t.Fatalf("upstream error or redaction failed: %v", err)
	}
}

func TestNeteaseEnterpriseMailCredentials(t *testing.T) {
	enterprise := NewNeteaseEnterpriseMailExecutor()
	credential, err := enterprise.translate(context.Background(), `{"email":"user@corp.example.com","authorizationCode":"app-password"}`)
	if err != nil || credential.IMAPHost != "imaphz.qiye.163.com" || credential.SMTPHost != "smtphz.qiye.163.com" ||
		credential.SMTPPort != 994 || credential.SMTPSecure == nil || !*credential.SMTPSecure {
		t.Fatalf("enterprise credential = %#v, %v", credential, err)
	}
	for _, bad := range []string{
		"", "not-json", `{"email":"not-an-email","authorizationCode":"app-password"}`,
		`{"email":"user@corp.example.com","authorizationCode":""}`,
	} {
		_, err := enterprise.Execute(context.Background(), contract.ExecuteRequest{ActionID: "netease_enterprise_mail.list_folders", Credentials: bad})
		providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
	}
}
