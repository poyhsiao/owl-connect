package services_test

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"app/models"
	"app/services"
	"app/services/contract"
)

// BDD misc-services.feature scenario 1: IMAP reads use the Connection credential
// and never echo the plaintext authorization code.
func TestMailProviderListsFoldersWithConnectionCredential(t *testing.T) {
	var gotCredential string
	provider := services.MailProvider(services.MailProviderOptions{
		Protocol: &fakeMailProtocol{
			onValidateIMAP: func(credential services.MailCredential) error {
				gotCredential = credential.AuthorizationCode
				return nil
			},
		},
	})
	credentials := `{"email":"agent@example.com","authorizationCode":"imap-secret","imapHost":"imap.example.com","smtpHost":"smtp.example.com"}`

	out, err := provider.Executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "mail.list_folders", Credentials: credentials})
	if err != nil {
		t.Fatalf("execute: %v", err)
	}
	if gotCredential != "imap-secret" {
		t.Fatalf("imap credential = %q, want the connection credential", gotCredential)
	}
	if body, ok := out.(map[string]any); !ok || body["folders"] == nil {
		t.Fatalf("output = %v, want folders object", out)
	}
	if strings.Contains(fmt.Sprint(out), "imap-secret") {
		t.Fatalf("output = %v, plaintext credential leaked", out)
	}
}

// The provider exposes each policy-relevant operation as its own action, so a
// workspace policy can block sending or deleting without blocking reads.
func TestMailProviderActionsHavePolicyRelevantOperationTypes(t *testing.T) {
	provider := services.MailProvider(services.MailProviderOptions{Protocol: &fakeMailProtocol{}})
	for id, want := range map[string]string{
		"mail.send_email":          "write",
		"mail.list_folders":        "read",
		"mail.search_emails":       "read",
		"mail.get_email":           "read",
		"mail.download_attachment": "read",
		"mail.mark_email_read":     "write",
		"mail.mark_email_unread":   "write",
		"mail.move_email":          "destructive",
		"mail.delete_email":        "destructive",
		"mail.get_folder_status":   "read",
		"mail.reply_email":         "write",
		"mail.forward_email":       "write",
	} {
		if action := findAction(t, provider, id); action.OperationType != want {
			t.Fatalf("%s operation = %q, want %q", id, action.OperationType, want)
		}
	}
}

// Missing credentials never reach the protocol.
func TestMailProviderRejectsMissingCredential(t *testing.T) {
	provider := services.MailProvider(services.MailProviderOptions{Protocol: &fakeMailProtocol{}})

	_, err := provider.Executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "mail.list_folders"})
	var re *contract.RuntimeError
	if !errors.As(err, &re) || re.Code != "connection_credential_invalid" {
		t.Fatalf("err = %v, want connection_credential_invalid", err)
	}
}

func TestMailProviderSendsEmailThroughSMTP(t *testing.T) {
	var sent services.MailSendInput
	provider := services.MailProvider(services.MailProviderOptions{
		Protocol: &fakeMailProtocol{
			onSend: func(_ services.MailCredential, in services.MailSendInput) (services.MailSendResult, error) {
				sent = in
				return services.MailSendResult{Accepted: []string{"bob@example.com"}}, nil
			},
		},
	})
	credentials := `{"email":"agent@example.com","authorizationCode":"smtp-secret","imapHost":"imap.example.com","smtpHost":"smtp.example.com"}`

	out, err := provider.Executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "mail.send_email", Credentials: credentials, Input: map[string]any{
		"to":      []any{"bob@example.com"},
		"subject": "Hello",
		"text":    "Body",
	}})
	if err != nil {
		t.Fatalf("execute: %v", err)
	}
	if sent.Subject != "Hello" || len(sent.To) != 1 || sent.To[0] != "bob@example.com" {
		t.Fatalf("sent = %+v, want the requested message", sent)
	}
	if strings.Contains(fmt.Sprint(out), "smtp-secret") {
		t.Fatalf("output = %v, plaintext credential leaked", out)
	}
}

func TestMailProviderRejectsMalformedCredential(t *testing.T) {
	provider := services.MailProvider(services.MailProviderOptions{Protocol: &fakeMailProtocol{}})

	_, err := provider.Executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "mail.list_folders", Credentials: "not-json"})
	var re *contract.RuntimeError
	if !errors.As(err, &re) || re.Code != "connection_credential_invalid" {
		t.Fatalf("err = %v, want connection_credential_invalid", err)
	}
}

func TestMailProviderSearchEmailsParsesFilters(t *testing.T) {
	var got services.MailSearchInput
	provider := services.MailProvider(services.MailProviderOptions{
		Protocol: &fakeMailProtocol{
			onSearch: func(in services.MailSearchInput) (services.MailSearchResult, error) {
				got = in
				return services.MailSearchResult{Folder: in.Folder, Emails: []services.MailMessageSummary{{UID: 4}}}, nil
			},
		},
	})

	out, err := provider.Executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "mail.search_emails", Credentials: mailCredentials(), Input: map[string]any{
			"folder": "Archive", "unseen": true, "from": "alice@example.com",
			"since": "2025-01-02", "limit": float64(5), "beforeUid": float64(9),
		},
	})
	if err != nil {
		t.Fatalf("execute: %v", err)
	}
	if got.Folder != "Archive" || got.Unseen == nil || !*got.Unseen || got.From != "alice@example.com" ||
		got.Since != "2025-01-02" || got.Limit != 5 || got.BeforeUID != 9 {
		t.Fatalf("search input = %+v", got)
	}
	result, ok := out.(services.MailSearchResult)
	if !ok || result.Folder != "Archive" || len(result.Emails) != 1 || result.Emails[0].UID != 4 {
		t.Fatalf("output = %+v", out)
	}
}

func TestMailProviderRejectsInvalidSearchDate(t *testing.T) {
	provider := services.MailProvider(services.MailProviderOptions{Protocol: &fakeMailProtocol{}})

	_, err := provider.Executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "mail.search_emails", Credentials: mailCredentials(), Input: map[string]any{"since": "02/01/2025"},
	})
	var re *contract.RuntimeError
	if !errors.As(err, &re) || re.Code != "invalid_input" {
		t.Fatalf("err = %v, want invalid_input", err)
	}
}

func TestMailProviderGetEmailReturnsMessage(t *testing.T) {
	var gotRef services.MailMessageRef
	var gotMax int
	provider := services.MailProvider(services.MailProviderOptions{
		Protocol: &fakeMailProtocol{
			onFetch: func(ref services.MailMessageRef, maxBytes int) (services.MailFetchedMessage, error) {
				gotRef, gotMax = ref, maxBytes

				return services.MailFetchedMessage{MailMessage: services.MailMessage{
					Folder: ref.Folder, UID: ref.UID, Subject: "Report", Text: "Body",
				}}, nil
			},
		},
	})

	out, err := provider.Executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "mail.get_email", Credentials: mailCredentials(), Input: map[string]any{"folder": "INBOX", "uid": float64(7)},
	})
	if err != nil {
		t.Fatalf("execute: %v", err)
	}
	if gotRef.Folder != "INBOX" || gotRef.UID != 7 || gotMax != services.MailMessageFetchByteLimit {
		t.Fatalf("ref = %+v max = %d", gotRef, gotMax)
	}
	message, ok := out.(services.MailMessage)
	if !ok || message.UID != 7 || message.Subject != "Report" || message.Text != "Body" {
		t.Fatalf("output = %+v", out)
	}
}

func TestMailProviderRejectsInvalidUID(t *testing.T) {
	provider := services.MailProvider(services.MailProviderOptions{Protocol: &fakeMailProtocol{}})
	for _, value := range []any{float64(0), float64(-1), float64(1.5), "1"} {
		_, err := provider.Executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "mail.get_email", Credentials: mailCredentials(), Input: map[string]any{"uid": value},
		})
		var re *contract.RuntimeError
		if !errors.As(err, &re) || re.Code != "invalid_input" {
			t.Fatalf("uid %v: err = %v, want invalid_input", value, err)
		}
	}
}

func TestMailProviderDownloadAttachmentStoresTransitFile(t *testing.T) {
	var uploaded struct {
		name, mime string
		body       []byte
		token      *models.RuntimeToken
	}
	token := &models.RuntimeToken{WorkspaceID: 12}
	provider := services.MailProvider(services.MailProviderOptions{
		Protocol: &fakeMailProtocol{
			onDownload: func(ref services.MailMessageRef, attachmentID string) (services.MailAttachmentContent, error) {
				if ref.UID != 3 || attachmentID != "2" {
					t.Fatalf("ref = %+v attachment = %q", ref, attachmentID)
				}

				return services.MailAttachmentContent{AttachmentID: "2", Filename: "report.pdf", ContentType: "application/pdf", Body: []byte("pdf")}, nil
			},
		},
		UploadTransit: func(_ context.Context, gotToken *models.RuntimeToken, filename string, body []byte, mimeType string) (*models.FileRecord, error) {
			uploaded.name, uploaded.mime, uploaded.body, uploaded.token = filename, mimeType, body, gotToken

			return &models.FileRecord{ID: 44, Filename: filename, Size: int64(len(body))}, nil
		},
	})

	out, err := provider.Executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "mail.download_attachment", Credentials: mailCredentials(), Token: token,
		Input: map[string]any{"uid": float64(3), "attachmentId": "2"},
	})
	if err != nil {
		t.Fatalf("execute: %v", err)
	}
	if uploaded.name != "report.pdf" || uploaded.mime != "application/pdf" || string(uploaded.body) != "pdf" || uploaded.token != token {
		t.Fatalf("uploaded = %+v", uploaded)
	}
	result, ok := out.(services.MailDownloadResult)
	if !ok || result.File.FileID != 44 || result.File.DownloadURL != "/v1/files/44" || result.Size == nil || *result.Size != 3 {
		t.Fatalf("output = %+v", out)
	}
}

func TestMailProviderDownloadAttachmentRejectsEmptyContent(t *testing.T) {
	provider := services.MailProvider(services.MailProviderOptions{
		Protocol: &fakeMailProtocol{
			onDownload: func(services.MailMessageRef, string) (services.MailAttachmentContent, error) {
				return services.MailAttachmentContent{AttachmentID: "1", Filename: "empty.txt"}, nil
			},
		},
		UploadTransit: func(context.Context, *models.RuntimeToken, string, []byte, string) (*models.FileRecord, error) {
			t.Fatal("an empty attachment reached storage")

			return nil, nil
		},
	})

	_, err := provider.Executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "mail.download_attachment", Credentials: mailCredentials(), Token: &models.RuntimeToken{WorkspaceID: 1},
		Input: map[string]any{"uid": float64(1), "attachmentId": "1"},
	})
	var re *contract.RuntimeError
	if !errors.As(err, &re) || re.Code != "file_invalid" {
		t.Fatalf("err = %v, want file_invalid", err)
	}
}

func TestMailProviderDownloadAttachmentNeedsToken(t *testing.T) {
	provider := services.MailProvider(services.MailProviderOptions{
		Protocol: &fakeMailProtocol{
			onDownload: func(services.MailMessageRef, string) (services.MailAttachmentContent, error) {
				return services.MailAttachmentContent{AttachmentID: "1", Body: []byte("x")}, nil
			},
		},
	})

	_, err := provider.Executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "mail.download_attachment", Credentials: mailCredentials(),
		Input: map[string]any{"uid": float64(1), "attachmentId": "1"},
	})
	var re *contract.RuntimeError
	if !errors.As(err, &re) || re.Code != "policy_denied" {
		t.Fatalf("err = %v, want policy_denied", err)
	}
}

func TestMailProviderMarkReadAndUnread(t *testing.T) {
	for _, tc := range []struct {
		action string
		want   bool
	}{
		{"mail.mark_email_read", true},
		{"mail.mark_email_unread", false},
	} {
		var gotSeen bool
		provider := services.MailProvider(services.MailProviderOptions{
			Protocol: &fakeMailProtocol{
				onSetSeen: func(ref services.MailMessageRef, seen bool) error {
					if ref.UID != 5 {
						t.Fatalf("ref = %+v", ref)
					}
					gotSeen = seen

					return nil
				},
			},
		})
		out, err := provider.Executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: tc.action, Credentials: mailCredentials(), Input: map[string]any{"uid": float64(5)},
		})
		if err != nil {
			t.Fatalf("%s: %v", tc.action, err)
		}
		if gotSeen != tc.want {
			t.Fatalf("%s seen = %v, want %v", tc.action, gotSeen, tc.want)
		}
		if body, ok := out.(map[string]any); !ok || body["read"] != tc.want {
			t.Fatalf("%s output = %+v", tc.action, out)
		}
	}
}

func TestMailProviderMoveEmail(t *testing.T) {
	var gotTarget string
	provider := services.MailProvider(services.MailProviderOptions{
		Protocol: &fakeMailProtocol{
			onMove: func(ref services.MailMessageRef, target string) error {
				if ref.UID != 8 {
					t.Fatalf("ref = %+v", ref)
				}
				gotTarget = target

				return nil
			},
		},
	})

	out, err := provider.Executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "mail.move_email", Credentials: mailCredentials(), Input: map[string]any{"uid": float64(8), "targetFolder": "Archive"},
	})
	if err != nil {
		t.Fatalf("execute: %v", err)
	}
	if gotTarget != "Archive" {
		t.Fatalf("target = %q", gotTarget)
	}
	if body, ok := out.(map[string]any); !ok || body["moved"] != true {
		t.Fatalf("output = %+v", out)
	}
}

func TestMailProviderMoveEmailRequiresTarget(t *testing.T) {
	provider := services.MailProvider(services.MailProviderOptions{Protocol: &fakeMailProtocol{}})

	_, err := provider.Executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "mail.move_email", Credentials: mailCredentials(), Input: map[string]any{"uid": float64(1)},
	})
	var re *contract.RuntimeError
	if !errors.As(err, &re) || re.Code != "invalid_input" {
		t.Fatalf("err = %v, want invalid_input", err)
	}
}

func TestMailProviderDeleteEmail(t *testing.T) {
	var deleted int
	provider := services.MailProvider(services.MailProviderOptions{
		Protocol: &fakeMailProtocol{
			onDelete: func(ref services.MailMessageRef) error { deleted = ref.UID; return nil },
		},
	})

	out, err := provider.Executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "mail.delete_email", Credentials: mailCredentials(), Input: map[string]any{"uid": float64(6)},
	})
	if err != nil {
		t.Fatalf("execute: %v", err)
	}
	if deleted != 6 {
		t.Fatalf("deleted uid = %d", deleted)
	}
	if body, ok := out.(map[string]any); !ok || body["deleted"] != true {
		t.Fatalf("output = %+v", out)
	}
}

func TestMailProviderFolderStatus(t *testing.T) {
	provider := services.MailProvider(services.MailProviderOptions{
		Protocol: &fakeMailProtocol{
			onStatus: func(folder string) (services.MailFolderStatus, error) {
				messages := 3
				uidValidity := "99"

				return services.MailFolderStatus{Folder: folder, Messages: &messages, UIDValidity: &uidValidity}, nil
			},
		},
	})

	out, err := provider.Executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "mail.get_folder_status", Credentials: mailCredentials(), Input: map[string]any{"folder": "INBOX"},
	})
	if err != nil {
		t.Fatalf("execute: %v", err)
	}
	status, ok := out.(services.MailFolderStatus)
	if !ok || status.Messages == nil || *status.Messages != 3 || status.UIDValidity == nil || *status.UIDValidity != "99" {
		t.Fatalf("output = %+v", out)
	}
}

func TestMailProviderReplyEmailBuildsThreadHeaders(t *testing.T) {
	var sent services.MailSendInput
	original := sampleFetchedMessage()
	provider := services.MailProvider(services.MailProviderOptions{
		Protocol: &fakeMailProtocol{
			onFetch: func(services.MailMessageRef, int) (services.MailFetchedMessage, error) { return original, nil },
			onSend: func(_ services.MailCredential, in services.MailSendInput) (services.MailSendResult, error) {
				sent = in

				return services.MailSendResult{Accepted: in.To}, nil
			},
		},
	})

	_, err := provider.Executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "mail.reply_email", Credentials: mailCredentials(), Input: map[string]any{
			"uid": float64(2), "text": "Thanks",
		},
	})
	if err != nil {
		t.Fatalf("execute: %v", err)
	}
	if len(sent.To) != 1 || sent.To[0] != "alice@example.com" {
		t.Fatalf("to = %v", sent.To)
	}
	if sent.Subject != "Re: Quarterly report" {
		t.Fatalf("subject = %q", sent.Subject)
	}
	if sent.InReplyTo != "<original@example.com>" {
		t.Fatalf("in-reply-to = %q", sent.InReplyTo)
	}
	if sent.References != "<root@example.com> <original@example.com>" {
		t.Fatalf("references = %q", sent.References)
	}
	if !strings.Contains(sent.Text, "> Hello from Alice") || !strings.Contains(sent.Text, "Thanks") {
		t.Fatalf("text = %q", sent.Text)
	}
}

func TestMailProviderReplyAllAddsOriginalRecipients(t *testing.T) {
	var sent services.MailSendInput
	provider := services.MailProvider(services.MailProviderOptions{
		Protocol: &fakeMailProtocol{
			onFetch: func(services.MailMessageRef, int) (services.MailFetchedMessage, error) {
				return sampleFetchedMessage(), nil
			},
			onSend: func(_ services.MailCredential, in services.MailSendInput) (services.MailSendResult, error) {
				sent = in

				return services.MailSendResult{}, nil
			},
		},
	})

	_, err := provider.Executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "mail.reply_email", Credentials: mailCredentials(), Input: map[string]any{
			"uid": float64(2), "replyAll": true, "text": "Thanks",
		},
	})
	if err != nil {
		t.Fatalf("execute: %v", err)
	}
	if len(sent.To) != 1 || sent.To[0] != "alice@example.com" {
		t.Fatalf("to = %v, want only the sender after excluding the connected account", sent.To)
	}
	if len(sent.Cc) != 1 || sent.Cc[0] != "carol@example.com" {
		t.Fatalf("cc = %v", sent.Cc)
	}
}

func TestMailProviderForwardEmailQuotesOriginal(t *testing.T) {
	var sent services.MailSendInput
	provider := services.MailProvider(services.MailProviderOptions{
		Protocol: &fakeMailProtocol{
			onFetch: func(services.MailMessageRef, int) (services.MailFetchedMessage, error) {
				return sampleFetchedMessage(), nil
			},
			onSend: func(_ services.MailCredential, in services.MailSendInput) (services.MailSendResult, error) {
				sent = in

				return services.MailSendResult{}, nil
			},
		},
	})

	_, err := provider.Executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "mail.forward_email", Credentials: mailCredentials(), Input: map[string]any{
			"uid": float64(2), "to": []any{"bob@example.com"}, "text": "See below",
		},
	})
	if err != nil {
		t.Fatalf("execute: %v", err)
	}
	if len(sent.To) != 1 || sent.To[0] != "bob@example.com" {
		t.Fatalf("to = %v", sent.To)
	}
	if sent.Subject != "Fwd: Quarterly report" {
		t.Fatalf("subject = %q", sent.Subject)
	}
	for _, want := range []string{"See below", "---------- Forwarded message ---------", "Hello from Alice"} {
		if !strings.Contains(sent.Text, want) {
			t.Fatalf("forward text missing %q:\n%s", want, sent.Text)
		}
	}
}

func mailCredentials() string {
	return `{"email":"agent@example.com","authorizationCode":"secret","imapHost":"imap.example.com","smtpHost":"smtp.example.com"}`
}

func sampleFetchedMessage() services.MailFetchedMessage {
	date := time.Date(2025, 12, 1, 10, 0, 0, 0, time.UTC)

	return services.MailFetchedMessage{
		MailMessage: services.MailMessage{
			Folder: "INBOX", UID: 2, MessageID: "<original@example.com>", Subject: "Quarterly report",
			From: &services.MailAddress{Name: "Alice", Email: "alice@example.com"},
			To:   []services.MailAddress{{Email: "agent@example.com"}},
			Cc:   []services.MailAddress{{Email: "carol@example.com"}},
			Date: &date, Text: "Hello from Alice",
			Flags: []string{}, Attachments: []services.MailAttachmentMeta{},
		},
		References: []string{"<root@example.com>"},
	}
}

// BDD misc-services.feature scenario 6: an IMAP authentication failure maps to
// mail_protocol_error without echoing the credential.
func TestMailProviderMapsTransportError(t *testing.T) {
	provider := services.MailProvider(services.MailProviderOptions{Protocol: &fakeMailProtocol{
		onValidateIMAP: func(services.MailCredential) error {
			return errors.New("imap: a1 NO [AUTHENTICATIONFAILED] Invalid credentials")
		},
	}})
	credentials := `{"email":"agent@example.com","authorizationCode":"imap-secret","imapHost":"imap.example.com"}`

	_, err := provider.Executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "mail.list_folders", Credentials: credentials})
	var re *contract.RuntimeError
	if !errors.As(err, &re) || re.Code != "mail_protocol_error" || re.Status != 502 {
		t.Fatalf("err = %v, want mail_protocol_error/502", err)
	}
	if strings.Contains(err.Error(), "imap-secret") {
		t.Fatalf("err = %v leaked the credential", err)
	}
}

// BDD misc-services.feature scenario 7: an unreachable mail server maps to
// mail_protocol_error without echoing the credential.
func TestMailProviderMapsUnreachableServer(t *testing.T) {
	provider := services.MailProvider(services.MailProviderOptions{Protocol: &fakeMailProtocol{
		onValidateIMAP: func(services.MailCredential) error {
			return errors.New("dial tcp 127.0.0.1:1: connect: connection refused")
		},
	}})
	credentials := `{"email":"agent@example.com","authorizationCode":"imap-secret","imapHost":"imap.example.com"}`

	_, err := provider.Executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "mail.list_folders", Credentials: credentials})
	var re *contract.RuntimeError
	if !errors.As(err, &re) || re.Code != "mail_protocol_error" || re.Status != 502 {
		t.Fatalf("err = %v, want mail_protocol_error/502", err)
	}
	if strings.Contains(err.Error(), "imap-secret") {
		t.Fatalf("err = %v leaked the credential", err)
	}
}

// BDD misc-services.feature scenario 5: an SMTP authentication failure maps to
// a clear mail_protocol_error without echoing the credential.
func TestMailProviderMapsSMTPAuthenticationFailure(t *testing.T) {
	provider := services.MailProvider(services.MailProviderOptions{Protocol: &fakeMailProtocol{
		onSend: func(services.MailCredential, services.MailSendInput) (services.MailSendResult, error) {
			return services.MailSendResult{}, errors.New("smtp authentication failed: 535 5.7.8 Authentication credentials invalid")
		},
	}})
	credentials := `{"email":"agent@example.com","authorizationCode":"smtp-secret","smtpHost":"smtp.example.com"}`

	_, err := provider.Executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "mail.send_email", Credentials: credentials,
		Input: map[string]any{"to": []any{"bob@example.com"}, "subject": "hi", "text": "body"},
	})
	var re *contract.RuntimeError
	if !errors.As(err, &re) || re.Code != "mail_protocol_error" || re.Status != 502 {
		t.Fatalf("err = %v, want mail_protocol_error/502", err)
	}
	if !strings.Contains(err.Error(), "authentication failed") {
		t.Fatalf("err = %v, want a clear authentication failure", err)
	}
	if strings.Contains(err.Error(), "smtp-secret") {
		t.Fatalf("err = %v leaked the credential", err)
	}
}

// A protocol error that is already a RuntimeError keeps its own code and
// status instead of being flattened into mail_protocol_error.
func TestMailProviderKeepsProtocolRuntimeError(t *testing.T) {
	provider := services.MailProvider(services.MailProviderOptions{Protocol: &fakeMailProtocol{
		onValidateIMAP: func(services.MailCredential) error {
			return &contract.RuntimeError{Code: "connection_credential_invalid", Status: 422, Message: "bad host"}
		},
	}})
	credentials := `{"email":"agent@example.com","authorizationCode":"imap-secret","imapHost":"imap.example.com"}`

	_, err := provider.Executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "mail.list_folders", Credentials: credentials})
	var re *contract.RuntimeError
	if !errors.As(err, &re) || re.Code != "connection_credential_invalid" || re.Status != 422 {
		t.Fatalf("err = %v, want the protocol's connection_credential_invalid/422", err)
	}
}

// A credential without imapHost fails before any network I/O.
func TestMailProviderRejectsMissingIMAPHost(t *testing.T) {
	provider := services.MailProvider(services.MailProviderOptions{})
	credentials := `{"email":"agent@example.com","authorizationCode":"imap-secret"}`

	_, err := provider.Executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "mail.list_folders", Credentials: credentials})
	var re *contract.RuntimeError
	if !errors.As(err, &re) || re.Code != "connection_credential_invalid" || re.Status != 422 {
		t.Fatalf("err = %v, want connection_credential_invalid/422", err)
	}
}

func findAction(t *testing.T, provider *contract.Provider, id string) contract.ActionDefinition {
	t.Helper()
	for _, action := range provider.Actions {
		if action.ID == id {
			return action
		}
	}
	t.Fatalf("action %s not found in %+v", id, provider.Actions)
	return contract.ActionDefinition{}
}

type fakeMailProtocol struct {
	onValidateIMAP func(credential services.MailCredential) error
	onSend         func(credential services.MailCredential, in services.MailSendInput) (services.MailSendResult, error)
	onSearch       func(in services.MailSearchInput) (services.MailSearchResult, error)
	onFetch        func(ref services.MailMessageRef, maxBytes int) (services.MailFetchedMessage, error)
	onDownload     func(ref services.MailMessageRef, attachmentID string) (services.MailAttachmentContent, error)
	onSetSeen      func(ref services.MailMessageRef, seen bool) error
	onMove         func(ref services.MailMessageRef, targetFolder string) error
	onDelete       func(ref services.MailMessageRef) error
	onStatus       func(folder string) (services.MailFolderStatus, error)
}

func (f *fakeMailProtocol) ValidateIMAP(_ context.Context, credential services.MailCredential) error {
	if f.onValidateIMAP != nil {
		return f.onValidateIMAP(credential)
	}
	return nil
}

func (f *fakeMailProtocol) ValidateSMTP(context.Context, services.MailCredential) error { return nil }

func (f *fakeMailProtocol) ListFolders(context.Context, services.MailCredential) ([]services.MailFolder, error) {
	return []services.MailFolder{{Path: "INBOX", Name: "INBOX"}}, nil
}

func (f *fakeMailProtocol) SendMail(_ context.Context, credential services.MailCredential, in services.MailSendInput) (services.MailSendResult, error) {
	if f.onSend != nil {
		return f.onSend(credential, in)
	}
	return services.MailSendResult{}, nil
}

func (f *fakeMailProtocol) SearchEmails(_ context.Context, _ services.MailCredential, in services.MailSearchInput) (services.MailSearchResult, error) {
	if f.onSearch != nil {
		return f.onSearch(in)
	}
	return services.MailSearchResult{Folder: in.Folder, Emails: []services.MailMessageSummary{}}, nil
}

func (f *fakeMailProtocol) FetchMessage(_ context.Context, _ services.MailCredential, ref services.MailMessageRef, maxBytes int) (services.MailFetchedMessage, error) {
	if f.onFetch != nil {
		return f.onFetch(ref, maxBytes)
	}
	return services.MailFetchedMessage{MailMessage: services.MailMessage{Folder: ref.Folder, UID: ref.UID}}, nil
}

func (f *fakeMailProtocol) DownloadAttachment(_ context.Context, _ services.MailCredential, ref services.MailMessageRef, attachmentID string) (services.MailAttachmentContent, error) {
	if f.onDownload != nil {
		return f.onDownload(ref, attachmentID)
	}
	return services.MailAttachmentContent{AttachmentID: attachmentID}, nil
}

func (f *fakeMailProtocol) SetSeen(_ context.Context, _ services.MailCredential, ref services.MailMessageRef, seen bool) error {
	if f.onSetSeen != nil {
		return f.onSetSeen(ref, seen)
	}
	return nil
}

func (f *fakeMailProtocol) MoveEmail(_ context.Context, _ services.MailCredential, ref services.MailMessageRef, targetFolder string) error {
	if f.onMove != nil {
		return f.onMove(ref, targetFolder)
	}
	return nil
}

func (f *fakeMailProtocol) DeleteEmail(_ context.Context, _ services.MailCredential, ref services.MailMessageRef) error {
	if f.onDelete != nil {
		return f.onDelete(ref)
	}
	return nil
}

func (f *fakeMailProtocol) FolderStatus(_ context.Context, _ services.MailCredential, folder string) (services.MailFolderStatus, error) {
	if f.onStatus != nil {
		return f.onStatus(folder)
	}
	return services.MailFolderStatus{Folder: folder}, nil
}
