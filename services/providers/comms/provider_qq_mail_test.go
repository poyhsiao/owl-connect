package comms

import (
	"context"
	"errors"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/mail"
	"app/services/providers/providertest"
)

const qqMailTestCredential = `{"email":"user@qq.com","authorizationCode":"abcdefghijklmnop"}`

type qqMailFakeProtocol struct {
	credential mail.Credential
	fail       error
}

func (f *qqMailFakeProtocol) check(credential mail.Credential) error {
	f.credential = credential
	return f.fail
}

func (f *qqMailFakeProtocol) ValidateIMAP(_ context.Context, c mail.Credential) error {
	return f.check(c)
}
func (f *qqMailFakeProtocol) ValidateSMTP(_ context.Context, c mail.Credential) error {
	return f.check(c)
}
func (f *qqMailFakeProtocol) ListFolders(_ context.Context, c mail.Credential) ([]mail.Folder, error) {
	if err := f.check(c); err != nil {
		return nil, err
	}
	return []mail.Folder{{Path: "INBOX", Name: "INBOX"}}, nil
}
func (f *qqMailFakeProtocol) SearchEmails(_ context.Context, c mail.Credential, in mail.SearchInput) (mail.SearchResult, error) {
	if err := f.check(c); err != nil {
		return mail.SearchResult{}, err
	}
	return mail.SearchResult{Folder: in.Folder, Emails: []mail.MessageSummary{{UID: 7, Subject: "hello"}}}, nil
}
func (f *qqMailFakeProtocol) FetchMessage(_ context.Context, c mail.Credential, _ mail.MessageRef, _ int) (mail.FetchedMessage, error) {
	if err := f.check(c); err != nil {
		return mail.FetchedMessage{}, err
	}
	return mail.FetchedMessage{Message: mail.Message{UID: 7, Subject: "hello"}}, nil
}
func (f *qqMailFakeProtocol) DownloadAttachment(_ context.Context, c mail.Credential, _ mail.MessageRef, _ string) (mail.AttachmentContent, error) {
	if err := f.check(c); err != nil {
		return mail.AttachmentContent{}, err
	}
	return mail.AttachmentContent{}, nil
}
func (f *qqMailFakeProtocol) SetSeen(_ context.Context, c mail.Credential, _ mail.MessageRef, _ bool) error {
	return f.check(c)
}
func (f *qqMailFakeProtocol) MoveEmail(_ context.Context, c mail.Credential, _ mail.MessageRef, _ string) error {
	return f.check(c)
}
func (f *qqMailFakeProtocol) DeleteEmail(_ context.Context, c mail.Credential, _ mail.MessageRef) error {
	return f.check(c)
}
func (f *qqMailFakeProtocol) FolderStatus(_ context.Context, c mail.Credential, _ string) (mail.FolderStatus, error) {
	if err := f.check(c); err != nil {
		return mail.FolderStatus{}, err
	}
	return mail.FolderStatus{}, nil
}
func (f *qqMailFakeProtocol) SendMail(_ context.Context, c mail.Credential, _ mail.SendInput) (mail.SendResult, error) {
	if err := f.check(c); err != nil {
		return mail.SendResult{}, err
	}
	return mail.SendResult{MessageID: "<sent@qq.com>"}, nil
}

func TestQQMailActions(t *testing.T) {
	t.Parallel()

	fake := &qqMailFakeProtocol{}
	executor := &qqMailExecutor{Protocol: fake}
	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "qq_mail.list_folders", Credentials: qqMailTestCredential,
	})
	if err != nil {
		t.Fatalf("list_folders: %v", err)
	}
	folders := out.(map[string]any)["folders"].([]mail.Folder)
	if len(folders) != 1 || folders[0].Path != "INBOX" {
		t.Fatalf("folders = %#v", folders)
	}
	if fake.credential.IMAPHost != "imap.qq.com" || fake.credential.SMTPHost != "smtp.qq.com" || fake.credential.AuthorizationCode != "abcdefghijklmnop" {
		t.Fatalf("delegated credential = %#v", fake.credential)
	}
	out, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "qq_mail.send_email", Credentials: qqMailTestCredential,
		Input: map[string]any{"to": []any{"dest@qq.com"}, "subject": "Hi", "text": "Body"},
	})
	sent, ok := out.(mail.SendResult)
	if err != nil || !ok || sent.MessageID != "<sent@qq.com>" {
		t.Fatalf("send_email = %#v, %v", out, err)
	}
	out, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "qq_mail.search_emails", Credentials: qqMailTestCredential,
		Input: map[string]any{"folder": "INBOX", "subject": "hello"},
	})
	found, ok := out.(mail.SearchResult)
	if err != nil || !ok || len(found.Emails) != 1 {
		t.Fatalf("search_emails = %#v, %v", out, err)
	}
}

func TestQQMailErrors(t *testing.T) {
	t.Parallel()

	fake := &qqMailFakeProtocol{fail: errors.New("IMAP rejected authorization code abcdefghijklmnop")}
	executor := &qqMailExecutor{Protocol: fake}
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "qq_mail.list_folders", Credentials: qqMailTestCredential,
	})
	providertest.AssertRuntimeCode(t, err, "mail_protocol_error")
	if strings.Contains(err.Error(), "abcdefghijklmnop") {
		t.Fatalf("secret leaked: %v", err)
	}
	cases := []string{
		``,
		`not-json`,
		`{"email":"bad","authorizationCode":"abcdefghijklmnop"}`,
		`{"email":"user@qq.com","authorizationCode":"short"}`,
	}
	for _, credential := range cases {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "qq_mail.list_folders", Credentials: credential,
		})
		providertest.RequireRuntimeStatus(t, err, "connection_credential_invalid", 422)
	}
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "qq_mail.unknown"})
	providertest.AssertRuntimeCode(t, err, "action_not_found")
}
