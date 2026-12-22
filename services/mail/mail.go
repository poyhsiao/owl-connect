package mail

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/mail"
	"strconv"
	"strings"
	"time"

	"app/models"
	"app/services/contract"
)

// MailService is the provider service name for IMAP/SMTP mailbox actions.
const MailService = "mail"

// Mail errors surfaced to the /v1 wire as errorCode values (ADR-0006).
var (
	ErrMailProtocol = &contract.RuntimeError{Code: "mail_protocol_error", Status: 502}

	ErrMailFolderNotFound     = &contract.RuntimeError{Code: "mail_folder_not_found", Status: 404}
	ErrMailUIDNotFound        = &contract.RuntimeError{Code: "mail_uid_not_found", Status: 404}
	ErrMailAttachmentNotFound = &contract.RuntimeError{Code: "mail_attachment_not_found", Status: 404}
)

// Mail action ids. Sending is its own action so a workspace policy can block
// it without blocking mailbox reads; destructive mailbox actions stay
// separate for the same reason.
const (
	MailActionSendEmail          = "mail.send_email"
	MailActionListFolders        = "mail.list_folders"
	MailActionSearchEmails       = "mail.search_emails"
	MailActionGetEmail           = "mail.get_email"
	MailActionDownloadAttachment = "mail.download_attachment"
	MailActionMarkEmailRead      = "mail.mark_email_read"
	MailActionMarkEmailUnread    = "mail.mark_email_unread"
	MailActionMoveEmail          = "mail.move_email"
	MailActionDeleteEmail        = "mail.delete_email"
	MailActionGetFolderStatus    = "mail.get_folder_status"
	MailActionReplyEmail         = "mail.reply_email"
	MailActionForwardEmail       = "mail.forward_email"
)

// MailCredential is the Connection credential payload for a mailbox.
type MailCredential struct {
	Email             string `json:"email"`
	AuthorizationCode string `json:"authorizationCode"`
	IMAPHost          string `json:"imapHost"`
	SMTPHost          string `json:"smtpHost"`
	SMTPPort          int    `json:"smtpPort,omitempty"`
	SMTPSecure        *bool  `json:"smtpSecure,omitempty"`
}

// MailFolder is one IMAP mailbox.
type MailFolder struct {
	Path       string   `json:"path"`
	Name       string   `json:"name"`
	Delimiter  string   `json:"delimiter,omitempty"`
	Flags      []string `json:"flags,omitempty"`
	SpecialUse string   `json:"specialUse,omitempty"`
}

// MailAddress is one normalized email address.
type MailAddress struct {
	Name  string `json:"name,omitempty"`
	Email string `json:"email,omitempty"`
}

// MailMessageSummary is a lightweight message listing.
type MailMessageSummary struct {
	UID            int           `json:"uid"`
	MessageID      string        `json:"messageId,omitempty"`
	Subject        string        `json:"subject,omitempty"`
	From           *MailAddress  `json:"from"`
	To             []MailAddress `json:"to"`
	Date           *time.Time    `json:"date"`
	Flags          []string      `json:"flags"`
	Seen           bool          `json:"seen"`
	HasAttachments bool          `json:"hasAttachments"`
	Size           int           `json:"size,omitempty"`
}

// MailSearchInput filters one folder's messages.
type MailSearchInput struct {
	Folder    string
	Unseen    *bool
	From      string
	To        string
	Subject   string
	Text      string
	Since     string
	Before    string
	Limit     int
	BeforeUID int
}

// MailSearchResult is one page of summaries, newest UID first.
type MailSearchResult struct {
	Folder        string               `json:"folder"`
	Emails        []MailMessageSummary `json:"emails"`
	NextBeforeUID *int                 `json:"nextBeforeUid"`
}

// MailMessageRef addresses one message inside a folder.
type MailMessageRef struct {
	Folder string
	UID    int
}

// MailAttachmentMeta describes an attachment without its content.
type MailAttachmentMeta struct {
	AttachmentID string `json:"attachmentId"`
	Filename     string `json:"filename,omitempty"`
	ContentType  string `json:"contentType,omitempty"`
	Size         *int   `json:"size"`
	ContentID    string `json:"contentId,omitempty"`
}

// MailMessage is the public view of one fetched message.
type MailMessage struct {
	Folder      string               `json:"folder"`
	UID         int                  `json:"uid"`
	MessageID   string               `json:"messageId,omitempty"`
	Subject     string               `json:"subject,omitempty"`
	From        *MailAddress         `json:"from"`
	To          []MailAddress        `json:"to"`
	Cc          []MailAddress        `json:"cc"`
	Date        *time.Time           `json:"date"`
	Flags       []string             `json:"flags"`
	Seen        bool                 `json:"seen"`
	Text        string               `json:"text,omitempty"`
	Html        string               `json:"html,omitempty"`
	Truncated   bool                 `json:"truncated"`
	Attachments []MailAttachmentMeta `json:"attachments"`
}

// MailFetchedMessage carries the public view plus thread headers and reply
// addresses that only reply_email needs.
type MailFetchedMessage struct {
	MailMessage
	References []string
	InReplyTo  string
	ReplyTo    []MailAddress
}

// MailAttachmentContent is one downloaded attachment body.
type MailAttachmentContent struct {
	AttachmentID string
	Filename     string
	ContentType  string
	Body         []byte
}

// MailFolderStatus is one mailbox's counters.
type MailFolderStatus struct {
	Folder      string  `json:"folder"`
	Messages    *int    `json:"messages"`
	Recent      *int    `json:"recent"`
	Unseen      *int    `json:"unseen"`
	UIDNext     *int    `json:"uidNext"`
	UIDValidity *string `json:"uidValidity"`
}

// MailTransitFile is a downloaded attachment stored as a workspace transit
// file.
type MailTransitFile struct {
	FileID      int64  `json:"fileId"`
	DownloadURL string `json:"downloadUrl"`
	Name        string `json:"name"`
	MimeType    string `json:"mimeType"`
	SizeBytes   int64  `json:"sizeBytes"`
}

// MailDownloadResult is the output of download_attachment.
type MailDownloadResult struct {
	Folder       string          `json:"folder"`
	UID          int             `json:"uid"`
	AttachmentID string          `json:"attachmentId"`
	Size         *int            `json:"size"`
	File         MailTransitFile `json:"file"`
}

// MailSendInput is one outgoing message.
type MailSendInput struct {
	To         []string `json:"to"`
	Cc         []string `json:"cc,omitempty"`
	Bcc        []string `json:"bcc,omitempty"`
	ReplyTo    []string `json:"replyTo,omitempty"`
	Subject    string   `json:"subject"`
	Text       string   `json:"text,omitempty"`
	Html       string   `json:"html,omitempty"`
	InReplyTo  string   `json:"inReplyTo,omitempty"`
	References string   `json:"references,omitempty"`
}

// MailSendResult is what the SMTP server reported.
type MailSendResult struct {
	MessageID string   `json:"messageId,omitempty"`
	Accepted  []string `json:"accepted,omitempty"`
	Rejected  []string `json:"rejected,omitempty"`
	Response  string   `json:"response,omitempty"`
}

// MailReplyInput is one reply request.
type MailReplyInput struct {
	Folder   string
	UID      int
	To       []string
	Cc       []string
	Bcc      []string
	ReplyAll bool
	Subject  string
	Text     string
	Html     string
}

// MailForwardInput is one forward request.
type MailForwardInput struct {
	Folder  string
	UID     int
	To      []string
	Cc      []string
	Bcc     []string
	Subject string
	Text    string
	Html    string
}

// MailProtocol is the mailbox transport: production uses SMTP over TLS and an
// IMAP client, tests substitute a fake.
type MailProtocol interface {
	ValidateIMAP(ctx context.Context, credential MailCredential) error
	ValidateSMTP(ctx context.Context, credential MailCredential) error
	ListFolders(ctx context.Context, credential MailCredential) ([]MailFolder, error)
	SearchEmails(ctx context.Context, credential MailCredential, in MailSearchInput) (MailSearchResult, error)
	FetchMessage(ctx context.Context, credential MailCredential, ref MailMessageRef, maxBytes int) (MailFetchedMessage, error)
	DownloadAttachment(ctx context.Context, credential MailCredential, ref MailMessageRef, attachmentID string) (MailAttachmentContent, error)
	SetSeen(ctx context.Context, credential MailCredential, ref MailMessageRef, seen bool) error
	MoveEmail(ctx context.Context, credential MailCredential, ref MailMessageRef, targetFolder string) error
	DeleteEmail(ctx context.Context, credential MailCredential, ref MailMessageRef) error
	FolderStatus(ctx context.Context, credential MailCredential, folder string) (MailFolderStatus, error)
	SendMail(ctx context.Context, credential MailCredential, in MailSendInput) (MailSendResult, error)
}

// MailTransitUploader stores a downloaded attachment for the workspace.
type MailTransitUploader func(ctx context.Context, token *models.RuntimeToken, filename string, body []byte, mimeType string) (*models.FileRecord, error)

// MailProviderOptions configures the mail provider.
type MailProviderOptions struct {
	Protocol      MailProtocol
	UploadTransit MailTransitUploader
}

// MailProvider registers the mail actions on top of a mailbox transport.
func MailProvider(opts MailProviderOptions) *contract.Provider {
	if opts.Protocol == nil {
		opts.Protocol = NewIMAPSMTPProtocol()
	}
	return &contract.Provider{
		Service:     MailService,
		DisplayName: "Mail",
		Description: "Read, organize and send mail over IMAP/SMTP with a workspace Connection.",
		AuthTypes:   []models.ConnectionAuthType{models.AuthCustomCredential},
		Actions: []contract.ActionDefinition{
			mailListFoldersAction(),
			mailSendEmailAction(),
			mailSearchEmailsAction(),
			mailGetEmailAction(),
			mailDownloadAttachmentAction(),
			mailMarkAction(MailActionMarkEmailRead, "mark_email_read", "Mark one message as read."),
			mailMarkAction(MailActionMarkEmailUnread, "mark_email_unread", "Mark one message as unread."),
			mailMoveEmailAction(),
			mailDeleteEmailAction(),
			mailFolderStatusAction(),
			mailReplyEmailAction(),
			mailForwardEmailAction(),
		},
		Executor: &mailExecutor{protocol: opts.Protocol, uploadTransit: opts.UploadTransit},
	}
}

func mailInputSchema(properties map[string]any, required ...string) map[string]any {
	schema := map[string]any{"type": "object", "properties": properties}
	if len(required) > 0 {
		names := make([]any, 0, len(required))
		for _, name := range required {
			names = append(names, name)
		}
		schema["required"] = names
	}

	return schema
}

func mailStringProperty(description string) map[string]any {
	return map[string]any{"type": "string", "description": description}
}

func mailAddressArrayProperty(description string) map[string]any {
	return map[string]any{"type": "array", "description": description, "items": map[string]any{"type": "string", "format": "email"}}
}

func mailFolderProperty() map[string]any {
	return map[string]any{"type": "string", "description": "The IMAP folder path.", "default": MailDefaultFolder}
}

func mailUIDProperty() map[string]any {
	return map[string]any{"type": "integer", "description": "The IMAP UID of the message.", "minimum": 1}
}

func mailObjectOutput() map[string]any {
	return map[string]any{"type": "object"}
}

func mailListFoldersAction() contract.ActionDefinition {
	return contract.ActionDefinition{
		ID: MailActionListFolders, Service: MailService, Name: "list_folders",
		Description: "List the mailbox folders.", OperationType: "read",
		InputSchema:  mailInputSchema(map[string]any{}),
		OutputSchema: mailInputSchema(map[string]any{"folders": map[string]any{"type": "array"}}),
	}
}

func mailSendEmailAction() contract.ActionDefinition {
	return contract.ActionDefinition{
		ID: MailActionSendEmail, Service: MailService, Name: "send_email",
		Description: "Send an email over SMTP.", OperationType: "write",
		InputSchema: mailInputSchema(map[string]any{
			"to":      mailAddressArrayProperty("The primary recipients."),
			"cc":      mailAddressArrayProperty("The carbon-copy recipients."),
			"bcc":     mailAddressArrayProperty("The blind-carbon-copy recipients."),
			"replyTo": mailAddressArrayProperty("The Reply-To addresses."),
			"subject": mailStringProperty("The subject."),
			"text":    mailStringProperty("The plain text body."),
			"html":    mailStringProperty("The HTML body."),
		}, "to", "subject"),
		OutputSchema: mailObjectOutput(),
	}
}

func mailSearchEmailsAction() contract.ActionDefinition {
	return contract.ActionDefinition{
		ID: MailActionSearchEmails, Service: MailService, Name: "search_emails",
		Description: "Search one folder and return message summaries, newest UID first.", OperationType: "read",
		InputSchema: mailInputSchema(map[string]any{
			"folder":    mailFolderProperty(),
			"unseen":    map[string]any{"type": "boolean", "description": "Only return unread messages."},
			"from":      mailStringProperty("A sender search term."),
			"to":        mailStringProperty("A recipient search term."),
			"subject":   mailStringProperty("A subject search term."),
			"text":      mailStringProperty("A body text search term."),
			"since":     mailStringProperty("Only messages on or after this YYYY-MM-DD date."),
			"before":    mailStringProperty("Only messages before this YYYY-MM-DD date."),
			"limit":     map[string]any{"type": "integer", "description": "Maximum summaries to return.", "minimum": 1, "maximum": MailMaxSearchLimit, "default": MailDefaultSearchLimit},
			"beforeUid": map[string]any{"type": "integer", "description": "Only messages with a lower UID (pagination cursor).", "minimum": 1},
		}),
		OutputSchema: mailObjectOutput(),
	}
}

func mailGetEmailAction() contract.ActionDefinition {
	return contract.ActionDefinition{
		ID: MailActionGetEmail, Service: MailService, Name: "get_email",
		Description: "Fetch and parse one message without marking it read.", OperationType: "read",
		InputSchema: mailInputSchema(map[string]any{
			"folder": mailFolderProperty(),
			"uid":    mailUIDProperty(),
		}, "uid"),
		OutputSchema: mailObjectOutput(),
	}
}

func mailDownloadAttachmentAction() contract.ActionDefinition {
	return contract.ActionDefinition{
		ID: MailActionDownloadAttachment, Service: MailService, Name: "download_attachment",
		Description: "Download one attachment by body part id and store it as a transit file.", OperationType: "read",
		InputSchema: mailInputSchema(map[string]any{
			"folder":       mailFolderProperty(),
			"uid":          mailUIDProperty(),
			"attachmentId": mailStringProperty("The body part id returned by get_email."),
		}, "uid", "attachmentId"),
		OutputSchema: mailObjectOutput(),
	}
}

func mailMarkAction(id, name, description string) contract.ActionDefinition {
	return contract.ActionDefinition{
		ID: id, Service: MailService, Name: name,
		Description: description, OperationType: "write",
		InputSchema: mailInputSchema(map[string]any{
			"folder": mailFolderProperty(),
			"uid":    mailUIDProperty(),
		}, "uid"),
		OutputSchema: mailObjectOutput(),
	}
}

func mailMoveEmailAction() contract.ActionDefinition {
	return contract.ActionDefinition{
		ID: MailActionMoveEmail, Service: MailService, Name: "move_email",
		Description: "Move one message to another folder.", OperationType: "destructive",
		InputSchema: mailInputSchema(map[string]any{
			"folder":       mailFolderProperty(),
			"uid":          mailUIDProperty(),
			"targetFolder": mailStringProperty("The destination folder path."),
		}, "uid", "targetFolder"),
		OutputSchema: mailObjectOutput(),
	}
}

func mailDeleteEmailAction() contract.ActionDefinition {
	return contract.ActionDefinition{
		ID: MailActionDeleteEmail, Service: MailService, Name: "delete_email",
		Description: "Delete one message from a folder.", OperationType: "destructive",
		InputSchema: mailInputSchema(map[string]any{
			"folder": mailFolderProperty(),
			"uid":    mailUIDProperty(),
		}, "uid"),
		OutputSchema: mailObjectOutput(),
	}
}

func mailFolderStatusAction() contract.ActionDefinition {
	return contract.ActionDefinition{
		ID: MailActionGetFolderStatus, Service: MailService, Name: "get_folder_status",
		Description: "Get message counters for one folder.", OperationType: "read",
		InputSchema: mailInputSchema(map[string]any{
			"folder": mailFolderProperty(),
		}),
		OutputSchema: mailObjectOutput(),
	}
}

func mailReplyEmailAction() contract.ActionDefinition {
	return contract.ActionDefinition{
		ID: MailActionReplyEmail, Service: MailService, Name: "reply_email",
		Description: "Reply to one message with SMTP reply headers and quoted content.", OperationType: "write",
		InputSchema: mailInputSchema(map[string]any{
			"folder":   mailFolderProperty(),
			"uid":      mailUIDProperty(),
			"to":       mailAddressArrayProperty("Override reply recipients."),
			"cc":       mailAddressArrayProperty("Override carbon-copy recipients."),
			"bcc":      mailAddressArrayProperty("Blind-carbon-copy recipients."),
			"replyAll": map[string]any{"type": "boolean", "description": "Include the original To and Cc recipients except the connected account.", "default": false},
			"subject":  mailStringProperty("Override the reply subject."),
			"text":     mailStringProperty("The plain text reply body."),
			"html":     mailStringProperty("The HTML reply body."),
		}, "uid"),
		OutputSchema: mailObjectOutput(),
	}
}

func mailForwardEmailAction() contract.ActionDefinition {
	return contract.ActionDefinition{
		ID: MailActionForwardEmail, Service: MailService, Name: "forward_email",
		Description: "Forward one message with quoted original content.", OperationType: "write",
		InputSchema: mailInputSchema(map[string]any{
			"folder":  mailFolderProperty(),
			"uid":     mailUIDProperty(),
			"to":      mailAddressArrayProperty("The forwarding recipients."),
			"cc":      mailAddressArrayProperty("The carbon-copy recipients."),
			"bcc":     mailAddressArrayProperty("The blind-carbon-copy recipients."),
			"subject": mailStringProperty("Override the forward subject."),
			"text":    mailStringProperty("Additional plain text to prepend."),
			"html":    mailStringProperty("Additional HTML to prepend."),
		}, "uid", "to"),
		OutputSchema: mailObjectOutput(),
	}
}

type mailExecutor struct {
	protocol      MailProtocol
	uploadTransit MailTransitUploader
}

// Execute reads the Connection credential and dispatches by action. The
// credential is never included in the result.
func (e *mailExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	credential, err := parseMailCredential(req.Credentials)
	if err != nil {
		return nil, err
	}

	switch req.ActionID {
	case MailActionListFolders:
		if err := e.protocol.ValidateIMAP(ctx, credential); err != nil {
			return nil, mailProtocolErr(err)
		}
		folders, err := e.protocol.ListFolders(ctx, credential)
		if err != nil {
			return nil, mailProtocolErr(err)
		}

		return map[string]any{"folders": folders}, nil
	case MailActionSearchEmails:
		in, err := parseMailSearchInput(req.Input)
		if err != nil {
			return nil, err
		}
		result, err := e.protocol.SearchEmails(ctx, credential, in)
		if err != nil {
			return nil, mailProtocolErr(err)
		}

		return result, nil
	case MailActionGetEmail:
		ref, err := parseMailMessageRef(req.Input)
		if err != nil {
			return nil, err
		}
		message, err := e.protocol.FetchMessage(ctx, credential, ref, MailMessageFetchByteLimit)
		if err != nil {
			return nil, mailProtocolErr(err)
		}

		return message.MailMessage, nil
	case MailActionDownloadAttachment:
		ref, err := parseMailMessageRef(req.Input)
		if err != nil {
			return nil, err
		}
		attachmentID := mailInputString(req.Input, "attachmentId")
		if attachmentID == "" {
			return nil, contract.Errorf(contract.ErrInvalidInput, "download_attachment requires attachmentId.")
		}
		content, err := e.protocol.DownloadAttachment(ctx, credential, ref, attachmentID)
		if err != nil {
			return nil, mailProtocolErr(err)
		}
		if len(content.Body) == 0 {
			return nil, contract.Errorf(contract.ErrFileInvalid, "Mail attachment is empty and cannot be stored as a transit file.")
		}
		if req.Token == nil {
			return nil, contract.Errorf(contract.ErrPolicyDenied, "A runtime token is required to store a downloaded attachment.")
		}
		name := content.Filename
		if name == "" {
			name = "mail-attachment-" + content.AttachmentID
		}
		mimeType := content.ContentType
		if mimeType == "" {
			mimeType = "application/octet-stream"
		}
		record, err := e.uploadTransit(ctx, req.Token, name, content.Body, mimeType)
		if err != nil {
			return nil, err
		}
		size := len(content.Body)

		return MailDownloadResult{
			Folder: ref.Folder, UID: ref.UID, AttachmentID: content.AttachmentID, Size: &size,
			File: MailTransitFile{
				FileID: record.ID, DownloadURL: "/v1/files/" + strconv.FormatInt(record.ID, 10),
				Name: record.Filename, MimeType: mimeType, SizeBytes: record.Size,
			},
		}, nil
	case MailActionMarkEmailRead, MailActionMarkEmailUnread:
		ref, err := parseMailMessageRef(req.Input)
		if err != nil {
			return nil, err
		}
		seen := req.ActionID == MailActionMarkEmailRead
		if err := e.protocol.SetSeen(ctx, credential, ref, seen); err != nil {
			return nil, mailProtocolErr(err)
		}

		return map[string]any{"folder": ref.Folder, "uid": ref.UID, "read": seen}, nil
	case MailActionMoveEmail:
		ref, err := parseMailMessageRef(req.Input)
		if err != nil {
			return nil, err
		}
		target := mailInputString(req.Input, "targetFolder")
		if target == "" {
			return nil, contract.Errorf(contract.ErrInvalidInput, "move_email requires targetFolder.")
		}
		if err := e.protocol.MoveEmail(ctx, credential, ref, target); err != nil {
			return nil, mailProtocolErr(err)
		}

		return map[string]any{"folder": ref.Folder, "targetFolder": target, "uid": ref.UID, "moved": true}, nil
	case MailActionDeleteEmail:
		ref, err := parseMailMessageRef(req.Input)
		if err != nil {
			return nil, err
		}
		if err := e.protocol.DeleteEmail(ctx, credential, ref); err != nil {
			return nil, mailProtocolErr(err)
		}

		return map[string]any{"folder": ref.Folder, "uid": ref.UID, "deleted": true}, nil
	case MailActionGetFolderStatus:
		folder := mailInputFolder(req.Input)
		status, err := e.protocol.FolderStatus(ctx, credential, folder)
		if err != nil {
			return nil, mailProtocolErr(err)
		}

		return status, nil
	case MailActionReplyEmail:
		in, err := parseMailReplyInput(req.Input)
		if err != nil {
			return nil, err
		}
		original, err := e.protocol.FetchMessage(ctx, credential, MailMessageRef{Folder: in.Folder, UID: in.UID}, MailMessageFetchByteLimit)
		if err != nil {
			return nil, mailProtocolErr(err)
		}
		message, err := buildMailReply(credential, original, in)
		if err != nil {
			return nil, err
		}
		if err := e.protocol.ValidateSMTP(ctx, credential); err != nil {
			return nil, mailProtocolErr(err)
		}
		result, err := e.protocol.SendMail(ctx, credential, message)
		if err != nil {
			return nil, mailProtocolErr(err)
		}

		return result, nil
	case MailActionForwardEmail:
		in, err := parseMailForwardInput(req.Input)
		if err != nil {
			return nil, err
		}
		original, err := e.protocol.FetchMessage(ctx, credential, MailMessageRef{Folder: in.Folder, UID: in.UID}, MailMessageFetchByteLimit)
		if err != nil {
			return nil, mailProtocolErr(err)
		}
		message := buildMailForward(original, in)
		if err := e.protocol.ValidateSMTP(ctx, credential); err != nil {
			return nil, mailProtocolErr(err)
		}
		result, err := e.protocol.SendMail(ctx, credential, message)
		if err != nil {
			return nil, mailProtocolErr(err)
		}

		return result, nil
	case MailActionSendEmail:
		in, err := parseMailSendInput(req.Input)
		if err != nil {
			return nil, err
		}
		if err := e.protocol.ValidateSMTP(ctx, credential); err != nil {
			return nil, mailProtocolErr(err)
		}
		result, err := e.protocol.SendMail(ctx, credential, in)
		if err != nil {
			return nil, mailProtocolErr(err)
		}

		return result, nil
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s does not exist.", req.ActionID)
	}
}

func parseMailCredential(raw string) (MailCredential, error) {
	var credential MailCredential
	if strings.TrimSpace(raw) == "" {
		return credential, contract.Errorf(contract.ErrCredentialInvalid, "The mail Connection has no credential.")
	}
	if err := json.Unmarshal([]byte(raw), &credential); err != nil {
		return credential, contract.Errorf(contract.ErrCredentialInvalid, "The mail Connection credential is not valid JSON.")
	}
	credential.Email = strings.TrimSpace(credential.Email)
	credential.IMAPHost = strings.TrimSpace(credential.IMAPHost)
	credential.SMTPHost = strings.TrimSpace(credential.SMTPHost)
	if credential.Email == "" || credential.AuthorizationCode == "" {
		return credential, contract.Errorf(contract.ErrCredentialInvalid, "The mail Connection needs email and authorizationCode.")
	}
	address, err := mail.ParseAddress(credential.Email)
	if err != nil {
		return credential, contract.Errorf(contract.ErrCredentialInvalid, "The mail Connection email is invalid.")
	}
	credential.Email = address.Address

	return credential, nil
}

func parseMailSendInput(input map[string]any) (MailSendInput, error) {
	var in MailSendInput
	to, err := mailAddressList(input["to"])
	if err != nil || len(to) == 0 {
		return in, contract.Errorf(contract.ErrInvalidInput, "send_email requires a non-empty to list.")
	}
	in.To = to
	if in.Cc, err = optionalMailAddressList(input["cc"]); err != nil {
		return in, contract.Errorf(contract.ErrInvalidInput, "send_email cc must be a list of addresses.")
	}
	if in.Bcc, err = optionalMailAddressList(input["bcc"]); err != nil {
		return in, contract.Errorf(contract.ErrInvalidInput, "send_email bcc must be a list of addresses.")
	}
	if in.ReplyTo, err = optionalMailAddressList(input["replyTo"]); err != nil {
		return in, contract.Errorf(contract.ErrInvalidInput, "send_email replyTo must be a list of addresses.")
	}
	in.Subject, _ = input["subject"].(string)
	in.Text, _ = input["text"].(string)
	in.Html, _ = input["html"].(string)
	if strings.TrimSpace(in.Subject) == "" || (in.Text == "" && in.Html == "") {
		return in, contract.Errorf(contract.ErrInvalidInput, "send_email requires subject and text or html.")
	}

	return in, nil
}

func parseMailSearchInput(input map[string]any) (MailSearchInput, error) {
	in := MailSearchInput{Folder: mailInputFolder(input), Limit: MailDefaultSearchLimit}
	if value, ok := input["unseen"]; ok {
		unseen, ok := value.(bool)
		if !ok {
			return in, contract.Errorf(contract.ErrInvalidInput, "search_emails unseen must be a boolean.")
		}
		in.Unseen = &unseen
	}
	in.From = mailInputString(input, "from")
	in.To = mailInputString(input, "to")
	in.Subject = mailInputString(input, "subject")
	in.Text = mailInputString(input, "text")
	for _, key := range []string{"since", "before"} {
		value := mailInputString(input, key)
		if value == "" {
			continue
		}
		if _, err := time.Parse("2006-01-02", value); err != nil {
			return in, contract.Errorf(contract.ErrInvalidInput, "search_emails %s must be a YYYY-MM-DD date.", key)
		}
		if key == "since" {
			in.Since = value
		} else {
			in.Before = value
		}
	}
	if limit, ok, err := mailInputOptionalInt(input, "limit"); err != nil {
		return in, err
	} else if ok {
		if limit < 1 || limit > MailMaxSearchLimit {
			return in, contract.Errorf(contract.ErrInvalidInput, "search_emails limit must be between 1 and %d.", MailMaxSearchLimit)
		}
		in.Limit = limit
	}
	if before, ok, err := mailInputOptionalInt(input, "beforeUid"); err != nil {
		return in, err
	} else if ok {
		if before < 1 {
			return in, contract.Errorf(contract.ErrInvalidInput, "search_emails beforeUid must be positive.")
		}
		in.BeforeUID = before
	}

	return in, nil
}

func parseMailMessageRef(input map[string]any) (MailMessageRef, error) {
	uid, err := mailInputPositiveInt(input, "uid")
	if err != nil {
		return MailMessageRef{}, err
	}

	return MailMessageRef{Folder: mailInputFolder(input), UID: uid}, nil
}

func parseMailReplyInput(input map[string]any) (MailReplyInput, error) {
	ref, err := parseMailMessageRef(input)
	if err != nil {
		return MailReplyInput{}, err
	}
	in := MailReplyInput{Folder: ref.Folder, UID: ref.UID, ReplyAll: mailInputBool(input, "replyAll")}
	if value, ok := input["to"]; ok {
		if in.To, err = mailAddressList(value); err != nil {
			return in, contract.Errorf(contract.ErrInvalidInput, "reply_email to must be a list of addresses.")
		}
	}
	if in.Cc, err = optionalMailAddressList(input["cc"]); err != nil {
		return in, contract.Errorf(contract.ErrInvalidInput, "reply_email cc must be a list of addresses.")
	}
	if in.Bcc, err = optionalMailAddressList(input["bcc"]); err != nil {
		return in, contract.Errorf(contract.ErrInvalidInput, "reply_email bcc must be a list of addresses.")
	}
	in.Subject = mailInputString(input, "subject")
	in.Text = mailInputStringKeep(input, "text")
	in.Html = mailInputStringKeep(input, "html")
	if in.Text == "" && in.Html == "" {
		return in, contract.Errorf(contract.ErrInvalidInput, "reply_email requires text or html.")
	}

	return in, nil
}

func parseMailForwardInput(input map[string]any) (MailForwardInput, error) {
	ref, err := parseMailMessageRef(input)
	if err != nil {
		return MailForwardInput{}, err
	}
	in := MailForwardInput{Folder: ref.Folder, UID: ref.UID}
	if in.To, err = mailAddressList(input["to"]); err != nil || len(in.To) == 0 {
		return in, contract.Errorf(contract.ErrInvalidInput, "forward_email requires a non-empty to list.")
	}
	if in.Cc, err = optionalMailAddressList(input["cc"]); err != nil {
		return in, contract.Errorf(contract.ErrInvalidInput, "forward_email cc must be a list of addresses.")
	}
	if in.Bcc, err = optionalMailAddressList(input["bcc"]); err != nil {
		return in, contract.Errorf(contract.ErrInvalidInput, "forward_email bcc must be a list of addresses.")
	}
	in.Subject = mailInputString(input, "subject")
	in.Text = mailInputStringKeep(input, "text")
	in.Html = mailInputStringKeep(input, "html")

	return in, nil
}

func buildMailReply(credential MailCredential, original MailFetchedMessage, in MailReplyInput) (MailSendInput, error) {
	to := in.To
	if len(to) == 0 {
		to = mailReplyRecipients(credential, original, in.ReplyAll)
	}
	if len(to) == 0 {
		return MailSendInput{}, contract.Errorf(contract.ErrInvalidInput, "reply_email recipient is unavailable.")
	}
	cc := in.Cc
	if in.ReplyAll && cc == nil {
		cc = mailFilterRecipients(original.Cc, credential.Email)
	}
	subject := in.Subject
	if subject == "" {
		subject = mailPrefixSubject("Re:", original.Subject)
	}
	message := MailSendInput{
		To: to, Cc: cc, Bcc: in.Bcc, Subject: subject,
		InReplyTo: original.MessageID, References: mailReferenceChain(original),
	}
	if in.Text != "" {
		message.Text = mailReplyText(in.Text, original)
	}
	if in.Html != "" {
		message.Html = mailReplyHTML(in.Html, original)
	}

	return message, nil
}

func buildMailForward(original MailFetchedMessage, in MailForwardInput) MailSendInput {
	subject := in.Subject
	if subject == "" {
		subject = mailPrefixSubject("Fwd:", original.Subject)
	}

	return MailSendInput{
		To: in.To, Cc: in.Cc, Bcc: in.Bcc, Subject: subject,
		Text: mailForwardText(in.Text, original),
		Html: mailForwardHTML(in.Html, original),
	}
}

func mailReplyRecipients(credential MailCredential, original MailFetchedMessage, replyAll bool) []string {
	direct := original.ReplyTo
	if len(direct) == 0 && original.From != nil {
		direct = []MailAddress{*original.From}
	}
	addresses := append([]MailAddress{}, direct...)
	if replyAll {
		addresses = append(addresses, original.To...)
	}

	return mailFilterRecipients(addresses, credential.Email)
}

func mailFilterRecipients(addresses []MailAddress, connectedEmail string) []string {
	seen := make(map[string]bool, len(addresses))
	out := make([]string, 0, len(addresses))
	self := strings.ToLower(strings.TrimSpace(connectedEmail))
	for _, address := range addresses {
		email := strings.TrimSpace(address.Email)
		if email == "" {
			continue
		}
		key := strings.ToLower(email)
		if key == self || seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, email)
	}

	return out
}

func mailPrefixSubject(prefix, subject string) string {
	if strings.HasPrefix(strings.ToLower(subject), strings.ToLower(prefix)) {
		return subject
	}

	return strings.TrimSpace(prefix + " " + subject)
}

func mailReferenceChain(original MailFetchedMessage) string {
	chain := make([]string, 0, len(original.References)+1)
	for _, reference := range original.References {
		if reference != original.MessageID {
			chain = append(chain, reference)
		}
	}
	if original.MessageID != "" {
		chain = append(chain, original.MessageID)
	}

	return strings.Join(chain, " ")
}

func mailReplyText(reply string, original MailFetchedMessage) string {
	quote := mailQuotePlain(original.Text)
	if quote == "" {
		return reply
	}
	date := "an unknown date"
	if original.Date != nil {
		date = original.Date.Format(time.RFC1123Z)
	}

	return reply + "\n\nOn " + date + ", " + mailFormatAddress(original.From) + " wrote:\n" + quote
}

func mailReplyHTML(reply string, original MailFetchedMessage) string {
	quoted := original.Html
	if quoted == "" && original.Text != "" {
		quoted = "<pre>" + mailEscapeHTML(original.Text) + "</pre>"
	}
	if quoted == "" {
		return reply
	}

	return reply + "<br><br><blockquote>" + quoted + "</blockquote>"
}

func mailForwardText(prefix string, original MailFetchedMessage) string {
	header := strings.Join([]string{
		"---------- Forwarded message ---------",
		"From: " + mailFormatAddress(original.From),
		"Date: " + mailDateString(original.Date),
		"Subject: " + original.Subject,
		"To: " + mailFormatAddresses(original.To),
	}, "\n")
	parts := make([]string, 0, 2)
	if prefix != "" {
		parts = append(parts, prefix)
	}
	parts = append(parts, header+"\n\n"+original.Text)

	return strings.Join(parts, "\n\n")
}

func mailForwardHTML(prefix string, original MailFetchedMessage) string {
	originalHTML := original.Html
	if originalHTML == "" && original.Text != "" {
		originalHTML = "<pre>" + mailEscapeHTML(original.Text) + "</pre>"
	}
	header := "<p>---------- Forwarded message ---------<br>From: " + mailEscapeHTML(mailFormatAddress(original.From)) +
		"<br>Date: " + mailEscapeHTML(mailDateString(original.Date)) +
		"<br>Subject: " + mailEscapeHTML(original.Subject) +
		"<br>To: " + mailEscapeHTML(mailFormatAddresses(original.To)) + "</p>"
	parts := make([]string, 0, 2)
	if prefix != "" {
		parts = append(parts, prefix)
	}
	parts = append(parts, header+originalHTML)

	return strings.Join(parts, "<br><br>")
}

func mailQuotePlain(text string) string {
	if text == "" {
		return ""
	}
	lines := strings.Split(text, "\n")
	for i, line := range lines {
		lines[i] = "> " + line
	}

	return strings.Join(lines, "\n")
}

func mailFormatAddress(address *MailAddress) string {
	if address == nil {
		return ""
	}
	if address.Name != "" && address.Email != "" {
		return address.Name + " <" + address.Email + ">"
	}
	if address.Email != "" {
		return address.Email
	}

	return address.Name
}

func mailFormatAddresses(addresses []MailAddress) string {
	formatted := make([]string, 0, len(addresses))
	for i := range addresses {
		formatted = append(formatted, mailFormatAddress(&addresses[i]))
	}

	return strings.Join(formatted, ", ")
}

func mailDateString(date *time.Time) string {
	if date == nil {
		return ""
	}

	return date.Format(time.RFC3339)
}

func mailEscapeHTML(value string) string {
	return strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;", `"`, "&quot;").Replace(value)
}

// optionalMailAddressList parses a list that may be absent.
func optionalMailAddressList(value any) ([]string, error) {
	if value == nil {
		return nil, nil
	}

	return mailAddressList(value)
}

func mailAddressList(value any) ([]string, error) {
	items, ok := value.([]any)
	if !ok {
		return nil, fmt.Errorf("mail: expected an array")
	}
	out := make([]string, 0, len(items))
	for _, item := range items {
		address, ok := item.(string)
		if !ok || strings.TrimSpace(address) == "" {
			return nil, fmt.Errorf("mail: expected non-empty addresses")
		}
		parsed, err := mail.ParseAddress(strings.TrimSpace(address))
		if err != nil {
			return nil, fmt.Errorf("mail: invalid address")
		}
		out = append(out, parsed.Address)
	}

	return out, nil
}

func mailInputString(input map[string]any, key string) string {
	value, _ := input[key].(string)

	return strings.TrimSpace(value)
}

// mailInputStringKeep preserves leading whitespace for message bodies.
func mailInputStringKeep(input map[string]any, key string) string {
	value, _ := input[key].(string)

	return value
}

func mailInputBool(input map[string]any, key string) bool {
	value, _ := input[key].(bool)

	return value
}

func mailInputFolder(input map[string]any) string {
	if folder := mailInputString(input, "folder"); folder != "" {
		return folder
	}

	return MailDefaultFolder
}

func mailInputPositiveInt(input map[string]any, key string) (int, error) {
	value, ok, err := mailInputOptionalInt(input, key)
	if err != nil {
		return 0, err
	}
	if !ok || value < 1 {
		return 0, contract.Errorf(contract.ErrInvalidInput, "%s must be a positive integer.", key)
	}

	return value, nil
}

func mailInputOptionalInt(input map[string]any, key string) (int, bool, error) {
	value, ok := input[key]
	if !ok || value == nil {
		return 0, false, nil
	}
	switch number := value.(type) {
	case int:
		return number, true, nil
	case int64:
		return int(number), true, nil
	case float64:
		if number != math.Trunc(number) || number > math.MaxInt32 || number < math.MinInt32 {
			return 0, false, contract.Errorf(contract.ErrInvalidInput, "%s must be an integer.", key)
		}

		return int(number), true, nil
	case json.Number:
		parsed, err := strconv.Atoi(number.String())
		if err != nil {
			return 0, false, contract.Errorf(contract.ErrInvalidInput, "%s must be an integer.", key)
		}

		return parsed, true, nil
	default:
		return 0, false, contract.Errorf(contract.ErrInvalidInput, "%s must be an integer.", key)
	}
}

func mailProtocolErr(err error) error {
	var re *contract.RuntimeError
	if errors.As(err, &re) {
		return err
	}
	switch {
	case errors.Is(err, errMailFolderNotFound):
		return contract.Errorf(ErrMailFolderNotFound, "Mail folder does not exist.")
	case errors.Is(err, errMailUIDNotFound):
		return contract.Errorf(ErrMailUIDNotFound, "Mail message UID does not exist in the selected folder.")
	case errors.Is(err, errMailAttachmentNotFound):
		return contract.Errorf(ErrMailAttachmentNotFound, "Mail attachment does not exist in the message.")
	}

	return contract.Errorf(ErrMailProtocol, "Mail protocol error: %s", err)
}
