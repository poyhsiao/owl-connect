package feature_test

import (
	"context"
	"strconv"
	"strings"
	"testing"
	"time"

	"app/database/factories"
	"app/models"
	"app/services"
	"app/services/catalog"
	"app/services/files"
	"app/services/mail"
	"app/services/providers"
	"app/services/runtime"
	"app/tests"

	"go.laravel.com/db"
	"go.laravel.com/laraveltest"
	"go.laravel.com/model"
)

// BDD misc-services.feature scenario 2: sending mail stays under Runtime Policy.
func TestMailSendEmailIsBlockedByWorkspacePolicy(t *testing.T) {
	client := tests.New(t)

	ws := client.Create(factories.Workspace)
	_, plain, err := runtime.IssueRuntimeToken(client.Context(), ws.ID, runtime.IssueRuntimeTokenInput{Name: "agent", AllowedActions: []string{"mail.send_email"}})
	if err != nil {
		t.Fatalf("issue: %v", err)
	}
	client.Create(factories.Connection, func(c *models.Connection) {
		c.WorkspaceID = ws.ID
		c.Provider = mail.MailService
		c.Name = "default"
		c.AuthType = models.AuthCustomCredential
		c.Status = models.ConnectionActive
		c.SetCredentials(`{"email":"agent@example.com","authorizationCode":"secret"}`)
	})
	policy := models.RuntimePolicy{WorkspaceID: ws.ID, BlockedActions: db.NewJSON([]string{"mail.send_email"})}
	if err := model.Create(client.Context(), &policy); err != nil {
		t.Fatalf("policy: %v", err)
	}

	resp := client.WithToken(plain).PostJSON("/v1/actions/mail.send_email", map[string]any{
		"input": map[string]any{
			"to":      []any{"bob@example.com"},
			"subject": "Hello",
			"text":    "Body",
		},
	})
	resp.AssertStatus(403)
	if !strings.Contains(resp.Body, "policy_denied") {
		t.Fatalf("body = %s, want policy_denied", resp.Body)
	}
}

// BDD misc-services.feature scenario 3: mail Connections do not cross workspaces.
func TestMailConnectionDoesNotCrossWorkspaces(t *testing.T) {
	client := tests.New(t)

	a := client.Create(factories.Workspace)
	b := client.Create(factories.Workspace)
	client.Create(factories.Connection, func(c *models.Connection) {
		c.WorkspaceID = a.ID
		c.Provider = mail.MailService
		c.Name = "default"
		c.AuthType = models.AuthCustomCredential
		c.Status = models.ConnectionActive
		c.SetCredentials(`{"email":"agent@example.com","authorizationCode":"secret"}`)
	})
	_, plain, err := runtime.IssueRuntimeToken(client.Context(), b.ID, runtime.IssueRuntimeTokenInput{Name: "agent"})
	if err != nil {
		t.Fatalf("issue: %v", err)
	}

	resp := client.WithToken(plain).PostJSON("/v1/actions/mail.list_folders", map[string]any{})
	resp.AssertStatus(404)
	if !strings.Contains(resp.Body, "connection_not_found") {
		t.Fatalf("body = %s, want connection_not_found", resp.Body)
	}
}

// BDD misc-services.feature scenarios 10-19: the remaining IMAP/SMTP actions.

// mailActionClient swaps the bootstrap catalog for one mail provider backed by
// a fake protocol and an in-memory transit uploader.
func mailActionClient(t *testing.T, protocol mail.MailProtocol) *laraveltest.Client {
	t.Helper()
	client := tests.New(t)
	cat := catalog.NewCatalog(providers.ExampleProvider(), mail.MailProvider(mail.MailProviderOptions{
		Protocol: protocol,
		UploadTransit: func(_ context.Context, _ *models.RuntimeToken, filename string, body []byte, _ string) (*models.FileRecord, error) {
			return &models.FileRecord{ID: 77, Filename: filename, Size: int64(len(body))}, nil
		},
	}))
	svc := services.From(client.Context())
	svc.Catalog = cat
	svc.Runtime = runtime.NewRuntime(cat, svc.Files, svc.Runtime.Runs)

	return client
}

func mailActionConnection(t *testing.T, client *laraveltest.Client, workspaceID int64) {
	t.Helper()
	client.Create(factories.Connection, func(c *models.Connection) {
		c.WorkspaceID = workspaceID
		c.Provider = mail.MailService
		c.Name = "default"
		c.AuthType = models.AuthCustomCredential
		c.Status = models.ConnectionActive
		c.SetCredentials(`{"email":"agent@example.com","authorizationCode":"secret","imapHost":"imap.example.com","smtpHost":"smtp.example.com"}`)
	})
}

func mailActionToken(t *testing.T, client *laraveltest.Client, workspaceID int64, allowed ...string) string {
	t.Helper()
	_, plain, err := runtime.IssueRuntimeToken(client.Context(), workspaceID, runtime.IssueRuntimeTokenInput{Name: "agent", AllowedActions: allowed})
	if err != nil {
		t.Fatalf("issue token: %v", err)
	}

	return plain
}

// BDD misc-services.feature scenario 10: searching returns summaries.
func TestMailSearchEmailsAction(t *testing.T) {
	var got mail.MailSearchInput
	client := mailActionClient(t, &featureMailProtocol{
		onSearch: func(in mail.MailSearchInput) (mail.MailSearchResult, error) {
			got = in

			return mail.MailSearchResult{Folder: in.Folder, Emails: []mail.MailMessageSummary{{UID: 3, Subject: "Report", To: []mail.MailAddress{}, Flags: []string{}}}}, nil
		},
	})
	ws := client.Create(factories.Workspace)
	mailActionConnection(t, client, ws.ID)
	token := mailActionToken(t, client, ws.ID, "mail.*")

	resp := client.WithToken(token).PostJSON("/v1/actions/mail.search_emails", map[string]any{
		"input": map[string]any{"folder": "Archive", "unseen": true, "limit": float64(5)},
	})
	resp.AssertStatus(200)
	if got.Folder != "Archive" || got.Unseen == nil || !*got.Unseen || got.Limit != 5 {
		t.Fatalf("search input = %+v", got)
	}
	if !strings.Contains(resp.Body, `"folder":"Archive"`) || !strings.Contains(resp.Body, `"uid":3`) {
		t.Fatalf("body = %s", resp.Body)
	}
	if strings.Contains(resp.Body, "secret") {
		t.Fatalf("credential leaked: %s", resp.Body)
	}
}

// BDD misc-services.feature scenario 11: reading one message does not mark it read.
func TestMailGetEmailAction(t *testing.T) {
	client := mailActionClient(t, &featureMailProtocol{})
	ws := client.Create(factories.Workspace)
	mailActionConnection(t, client, ws.ID)
	token := mailActionToken(t, client, ws.ID, "mail.*")

	resp := client.WithToken(token).PostJSON("/v1/actions/mail.get_email", map[string]any{
		"input": map[string]any{"uid": float64(2)},
	})
	resp.AssertStatus(200)
	if !strings.Contains(resp.Body, `"uid":2`) || !strings.Contains(resp.Body, `"subject":"Original"`) {
		t.Fatalf("body = %s", resp.Body)
	}
}

// BDD misc-services.feature scenario 12: attachments are stored as transit files.
func TestMailDownloadAttachmentAction(t *testing.T) {
	client := mailActionClient(t, &featureMailProtocol{
		onDownload: func(ref mail.MailMessageRef, attachmentID string) (mail.MailAttachmentContent, error) {
			return mail.MailAttachmentContent{AttachmentID: attachmentID, Filename: "report.pdf", ContentType: "application/pdf", Body: []byte("pdf")}, nil
		},
	})
	ws := client.Create(factories.Workspace)
	mailActionConnection(t, client, ws.ID)
	token := mailActionToken(t, client, ws.ID, "mail.*")

	resp := client.WithToken(token).PostJSON("/v1/actions/mail.download_attachment", map[string]any{
		"input": map[string]any{"uid": float64(2), "attachmentId": "2"},
	})
	resp.AssertStatus(200)
	if !strings.Contains(resp.Body, `"fileId":77`) || !strings.Contains(resp.Body, `"downloadUrl":"/v1/files/77"`) {
		t.Fatalf("body = %s", resp.Body)
	}
}

// BDD workspace-isolation.feature scenario 2: mail attachment transit files
// stay in the workspace that downloaded them.
func TestMailAttachmentTransitFileIsWorkspaceScoped(t *testing.T) {
	store := newMemoryStore()
	client := tests.New(t)
	fileService := files.NewFileService(store)
	services.From(client.Context()).Files = fileService
	cat := catalog.NewCatalog(mail.MailProvider(mail.MailProviderOptions{
		Protocol: &featureMailProtocol{
			onDownload: func(_ mail.MailMessageRef, attachmentID string) (mail.MailAttachmentContent, error) {
				return mail.MailAttachmentContent{AttachmentID: attachmentID, Filename: "report.pdf", ContentType: "application/pdf", Body: []byte("pdf")}, nil
			},
		},
		UploadTransit: fileService.UploadTransit,
	}))
	svc := services.From(client.Context())
	svc.Catalog = cat
	svc.Runtime = runtime.NewRuntime(cat, svc.Files, svc.Runtime.Runs)

	a := client.Create(factories.Workspace)
	b := client.Create(factories.Workspace)
	mailActionConnection(t, client, a.ID)
	tokenA := mailActionToken(t, client, a.ID, "mail.*")
	tokenB := mailActionToken(t, client, b.ID, "mail.*")

	resp := client.WithToken(tokenA).PostJSON("/v1/actions/mail.download_attachment", map[string]any{
		"input": map[string]any{"uid": float64(2), "attachmentId": "2"},
	})
	resp.AssertStatus(200)

	transit, err := model.Query[models.FileRecord]().
		Scope(models.FileForWorkspace(a.ID)).
		WhereEq("status", models.FileStatusTransit).
		First(client.Context())
	if err != nil {
		t.Fatalf("transit file: %v", err)
	}
	prefix := "workspaces/" + strconv.FormatInt(a.ID, 10) + "/transit/"
	if !strings.HasPrefix(transit.Path, prefix) {
		t.Fatalf("transit path %q is outside workspace prefix %q", transit.Path, prefix)
	}
	if !store.has(transit.Path) {
		t.Fatalf("transit content is not stored under %q", transit.Path)
	}

	path := "/v1/files/" + strconv.FormatInt(transit.ID, 10)
	client.WithToken(tokenB).Get(path).AssertStatus(404)
	client.WithToken(tokenA).Get(path).AssertStatus(200)
}

// BDD misc-services.feature scenario 13: marking a message read adds Seen.
func TestMailMarkEmailReadAction(t *testing.T) {
	var seen bool
	client := mailActionClient(t, &featureMailProtocol{
		onSetSeen: func(_ mail.MailMessageRef, value bool) error { seen = value; return nil },
	})
	ws := client.Create(factories.Workspace)
	mailActionConnection(t, client, ws.ID)
	token := mailActionToken(t, client, ws.ID, "mail.*")

	resp := client.WithToken(token).PostJSON("/v1/actions/mail.mark_email_read", map[string]any{
		"input": map[string]any{"uid": float64(4)},
	})
	resp.AssertStatus(200)
	if !seen || !strings.Contains(resp.Body, `"read":true`) {
		t.Fatalf("seen = %v body = %s", seen, resp.Body)
	}
}

// BDD misc-services.feature scenario 13: marking a message unread removes Seen.
func TestMailMarkEmailUnreadAction(t *testing.T) {
	var seen bool
	client := mailActionClient(t, &featureMailProtocol{
		onSetSeen: func(_ mail.MailMessageRef, value bool) error { seen = value; return nil },
	})
	ws := client.Create(factories.Workspace)
	mailActionConnection(t, client, ws.ID)
	token := mailActionToken(t, client, ws.ID, "mail.*")

	resp := client.WithToken(token).PostJSON("/v1/actions/mail.mark_email_unread", map[string]any{
		"input": map[string]any{"uid": float64(4)},
	})
	resp.AssertStatus(200)
	if seen || !strings.Contains(resp.Body, `"read":false`) {
		t.Fatalf("seen = %v body = %s", seen, resp.Body)
	}
}

// BDD misc-services.feature scenario 14: moving a message reports the target.
func TestMailMoveEmailAction(t *testing.T) {
	var target string
	client := mailActionClient(t, &featureMailProtocol{
		onMove: func(_ mail.MailMessageRef, value string) error { target = value; return nil },
	})
	ws := client.Create(factories.Workspace)
	mailActionConnection(t, client, ws.ID)
	token := mailActionToken(t, client, ws.ID, "mail.*")

	resp := client.WithToken(token).PostJSON("/v1/actions/mail.move_email", map[string]any{
		"input": map[string]any{"uid": float64(4), "targetFolder": "Archive"},
	})
	resp.AssertStatus(200)
	if target != "Archive" || !strings.Contains(resp.Body, `"moved":true`) {
		t.Fatalf("target = %q body = %s", target, resp.Body)
	}
}

// BDD misc-services.feature scenario 15: moving mail stays under Runtime Policy.
func TestMailMoveEmailIsBlockedByWorkspacePolicy(t *testing.T) {
	client := mailActionClient(t, &featureMailProtocol{})
	ws := client.Create(factories.Workspace)
	mailActionConnection(t, client, ws.ID)
	token := mailActionToken(t, client, ws.ID, "mail.*")
	policy := models.RuntimePolicy{WorkspaceID: ws.ID, BlockedActions: db.NewJSON([]string{"mail.move_email"})}
	if err := model.Create(client.Context(), &policy); err != nil {
		t.Fatalf("policy: %v", err)
	}

	resp := client.WithToken(token).PostJSON("/v1/actions/mail.move_email", map[string]any{
		"input": map[string]any{"uid": float64(4), "targetFolder": "Archive"},
	})
	resp.AssertStatus(403)
	if !strings.Contains(resp.Body, "policy_denied") {
		t.Fatalf("body = %s, want policy_denied", resp.Body)
	}
}

// BDD misc-services.feature scenario 16: deleting a message reports the UID.
func TestMailDeleteEmailAction(t *testing.T) {
	var deleted int
	client := mailActionClient(t, &featureMailProtocol{
		onDelete: func(ref mail.MailMessageRef) error { deleted = ref.UID; return nil },
	})
	ws := client.Create(factories.Workspace)
	mailActionConnection(t, client, ws.ID)
	token := mailActionToken(t, client, ws.ID, "mail.*")

	resp := client.WithToken(token).PostJSON("/v1/actions/mail.delete_email", map[string]any{
		"input": map[string]any{"uid": float64(4)},
	})
	resp.AssertStatus(200)
	if deleted != 4 || !strings.Contains(resp.Body, `"deleted":true`) {
		t.Fatalf("deleted = %d body = %s", deleted, resp.Body)
	}
}

// BDD misc-services.feature scenario 17: folder status returns counters.
func TestMailGetFolderStatusAction(t *testing.T) {
	client := mailActionClient(t, &featureMailProtocol{
		onStatus: func(folder string) (mail.MailFolderStatus, error) {
			messages, unseen := 7, 2
			uidValidity := "42"

			return mail.MailFolderStatus{Folder: folder, Messages: &messages, Unseen: &unseen, UIDValidity: &uidValidity}, nil
		},
	})
	ws := client.Create(factories.Workspace)
	mailActionConnection(t, client, ws.ID)
	token := mailActionToken(t, client, ws.ID, "mail.*")

	resp := client.WithToken(token).PostJSON("/v1/actions/mail.get_folder_status", map[string]any{
		"input": map[string]any{"folder": "INBOX"},
	})
	resp.AssertStatus(200)
	if !strings.Contains(resp.Body, `"messages":7`) || !strings.Contains(resp.Body, `"uidValidity":"42"`) {
		t.Fatalf("body = %s", resp.Body)
	}
}

// BDD misc-services.feature scenario 18: replies thread and quote the original.
func TestMailReplyEmailAction(t *testing.T) {
	var sent mail.MailSendInput
	client := mailActionClient(t, &featureMailProtocol{
		onSend: func(_ mail.MailCredential, in mail.MailSendInput) (mail.MailSendResult, error) {
			sent = in

			return mail.MailSendResult{Accepted: in.To}, nil
		},
	})
	ws := client.Create(factories.Workspace)
	mailActionConnection(t, client, ws.ID)
	token := mailActionToken(t, client, ws.ID, "mail.*")

	resp := client.WithToken(token).PostJSON("/v1/actions/mail.reply_email", map[string]any{
		"input": map[string]any{"uid": float64(2), "text": "Thanks"},
	})
	resp.AssertStatus(200)
	if len(sent.To) != 1 || sent.To[0] != "alice@example.com" || sent.Subject != "Re: Original" || sent.InReplyTo != "<original@example.com>" {
		t.Fatalf("sent = %+v", sent)
	}
	if !strings.Contains(resp.Body, `"accepted":["alice@example.com"]`) {
		t.Fatalf("body = %s", resp.Body)
	}
}

// BDD misc-services.feature scenario 19: forwards carry the original content.
func TestMailForwardEmailAction(t *testing.T) {
	var sent mail.MailSendInput
	client := mailActionClient(t, &featureMailProtocol{
		onSend: func(_ mail.MailCredential, in mail.MailSendInput) (mail.MailSendResult, error) {
			sent = in

			return mail.MailSendResult{Accepted: in.To}, nil
		},
	})
	ws := client.Create(factories.Workspace)
	mailActionConnection(t, client, ws.ID)
	token := mailActionToken(t, client, ws.ID, "mail.*")

	resp := client.WithToken(token).PostJSON("/v1/actions/mail.forward_email", map[string]any{
		"input": map[string]any{"uid": float64(2), "to": []any{"bob@example.com"}},
	})
	resp.AssertStatus(200)
	if len(sent.To) != 1 || sent.To[0] != "bob@example.com" || sent.Subject != "Fwd: Original" || !strings.Contains(sent.Text, "Hello from Alice") {
		t.Fatalf("sent = %+v", sent)
	}
}

// BDD misc-services.feature scenario 3: mail data does not cross workspaces.
func TestMailGetEmailDoesNotCrossWorkspaces(t *testing.T) {
	client := mailActionClient(t, &featureMailProtocol{})
	a := client.Create(factories.Workspace)
	b := client.Create(factories.Workspace)
	mailActionConnection(t, client, a.ID)
	token := mailActionToken(t, client, b.ID, "mail.*")

	resp := client.WithToken(token).PostJSON("/v1/actions/mail.get_email", map[string]any{
		"input": map[string]any{"uid": float64(2)},
	})
	resp.AssertStatus(404)
	if !strings.Contains(resp.Body, "connection_not_found") {
		t.Fatalf("body = %s, want connection_not_found", resp.Body)
	}
}

// featureMailProtocol is a scriptable MailProtocol for HTTP feature tests.
type featureMailProtocol struct {
	onSearch   func(in mail.MailSearchInput) (mail.MailSearchResult, error)
	onFetch    func(ref mail.MailMessageRef, maxBytes int) (mail.MailFetchedMessage, error)
	onDownload func(ref mail.MailMessageRef, attachmentID string) (mail.MailAttachmentContent, error)
	onSetSeen  func(ref mail.MailMessageRef, seen bool) error
	onMove     func(ref mail.MailMessageRef, targetFolder string) error
	onDelete   func(ref mail.MailMessageRef) error
	onStatus   func(folder string) (mail.MailFolderStatus, error)
	onSend     func(credential mail.MailCredential, in mail.MailSendInput) (mail.MailSendResult, error)
}

func (f *featureMailProtocol) ValidateIMAP(context.Context, mail.MailCredential) error {
	return nil
}

func (f *featureMailProtocol) ValidateSMTP(context.Context, mail.MailCredential) error {
	return nil
}

func (f *featureMailProtocol) ListFolders(context.Context, mail.MailCredential) ([]mail.MailFolder, error) {
	return []mail.MailFolder{{Path: "INBOX", Name: "INBOX"}}, nil
}

func (f *featureMailProtocol) SearchEmails(_ context.Context, _ mail.MailCredential, in mail.MailSearchInput) (mail.MailSearchResult, error) {
	if f.onSearch != nil {
		return f.onSearch(in)
	}

	return mail.MailSearchResult{Folder: in.Folder, Emails: []mail.MailMessageSummary{}}, nil
}

func (f *featureMailProtocol) FetchMessage(_ context.Context, _ mail.MailCredential, ref mail.MailMessageRef, maxBytes int) (mail.MailFetchedMessage, error) {
	if f.onFetch != nil {
		return f.onFetch(ref, maxBytes)
	}
	date := time.Date(2025, 12, 1, 10, 0, 0, 0, time.UTC)

	return mail.MailFetchedMessage{
		MailMessage: mail.MailMessage{
			Folder: ref.Folder, UID: ref.UID, MessageID: "<original@example.com>", Subject: "Original",
			From: &mail.MailAddress{Name: "Alice", Email: "alice@example.com"},
			To:   []mail.MailAddress{{Email: "agent@example.com"}}, Cc: []mail.MailAddress{},
			Date: &date, Text: "Hello from Alice", Flags: []string{}, Attachments: []mail.MailAttachmentMeta{},
		},
		References: []string{"<root@example.com>"},
	}, nil
}

func (f *featureMailProtocol) DownloadAttachment(_ context.Context, _ mail.MailCredential, ref mail.MailMessageRef, attachmentID string) (mail.MailAttachmentContent, error) {
	if f.onDownload != nil {
		return f.onDownload(ref, attachmentID)
	}

	return mail.MailAttachmentContent{AttachmentID: attachmentID, Body: []byte("x")}, nil
}

func (f *featureMailProtocol) SetSeen(_ context.Context, _ mail.MailCredential, ref mail.MailMessageRef, seen bool) error {
	if f.onSetSeen != nil {
		return f.onSetSeen(ref, seen)
	}

	return nil
}

func (f *featureMailProtocol) MoveEmail(_ context.Context, _ mail.MailCredential, ref mail.MailMessageRef, targetFolder string) error {
	if f.onMove != nil {
		return f.onMove(ref, targetFolder)
	}

	return nil
}

func (f *featureMailProtocol) DeleteEmail(_ context.Context, _ mail.MailCredential, ref mail.MailMessageRef) error {
	if f.onDelete != nil {
		return f.onDelete(ref)
	}

	return nil
}

func (f *featureMailProtocol) FolderStatus(_ context.Context, _ mail.MailCredential, folder string) (mail.MailFolderStatus, error) {
	if f.onStatus != nil {
		return f.onStatus(folder)
	}

	return mail.MailFolderStatus{Folder: folder}, nil
}

func (f *featureMailProtocol) SendMail(_ context.Context, credential mail.MailCredential, in mail.MailSendInput) (mail.MailSendResult, error) {
	if f.onSend != nil {
		return f.onSend(credential, in)
	}

	return mail.MailSendResult{Accepted: in.To}, nil
}
