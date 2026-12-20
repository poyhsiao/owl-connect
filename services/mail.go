package services

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"app/models"
)

// MailService is the provider service name for IMAP/SMTP mailbox actions.
const MailService = "mail"

// Mail action ids. Sending is its own action so a workspace policy can block
// it without blocking mailbox reads.
const (
	MailActionSendEmail   = "mail.send_email"
	MailActionListFolders = "mail.list_folders"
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

// MailSendInput is one outgoing message.
type MailSendInput struct {
	To      []string `json:"to"`
	Cc      []string `json:"cc,omitempty"`
	Bcc     []string `json:"bcc,omitempty"`
	ReplyTo []string `json:"replyTo,omitempty"`
	Subject string   `json:"subject"`
	Text    string   `json:"text,omitempty"`
	Html    string   `json:"html,omitempty"`
}

// MailSendResult is what the SMTP server reported.
type MailSendResult struct {
	MessageID string   `json:"messageId,omitempty"`
	Accepted  []string `json:"accepted,omitempty"`
	Rejected  []string `json:"rejected,omitempty"`
	Response  string   `json:"response,omitempty"`
}

// MailProtocol is the mailbox transport: production uses SMTP over TLS and an
// IMAP client, tests substitute a fake.
type MailProtocol interface {
	ValidateIMAP(ctx context.Context, credential MailCredential) error
	ValidateSMTP(ctx context.Context, credential MailCredential) error
	ListFolders(ctx context.Context, credential MailCredential) ([]MailFolder, error)
	SendMail(ctx context.Context, credential MailCredential, in MailSendInput) (MailSendResult, error)
}

// MailProviderOptions configures the mail provider.
type MailProviderOptions struct {
	Protocol MailProtocol
}

// MailProvider registers the mail actions on top of a mailbox transport.
func MailProvider(opts MailProviderOptions) *Provider {
	if opts.Protocol == nil {
		opts.Protocol = NewIMAPSMTPProtocol()
	}

	return &Provider{
		Service:     MailService,
		DisplayName: "Mail",
		Description: "Read and send mail over IMAP/SMTP with a workspace Connection.",
		AuthTypes:   []models.ConnectionAuthType{models.AuthCustomCredential},
		Actions: []ActionDefinition{
			{
				ID: MailActionListFolders, Service: MailService, Name: "list_folders",
				Description: "List the mailbox folders.", OperationType: "read",
				InputSchema:  map[string]any{"type": "object", "properties": map[string]any{}},
				OutputSchema: map[string]any{"type": "object", "properties": map[string]any{"folders": map[string]any{"type": "array"}}},
			},
			{
				ID: MailActionSendEmail, Service: MailService, Name: "send_email",
				Description: "Send an email over SMTP.", OperationType: "write",
				InputSchema: map[string]any{
					"type": "object",
					"properties": map[string]any{
						"to":      map[string]any{"type": "array", "items": map[string]any{"type": "string"}},
						"cc":      map[string]any{"type": "array", "items": map[string]any{"type": "string"}},
						"bcc":     map[string]any{"type": "array", "items": map[string]any{"type": "string"}},
						"replyTo": map[string]any{"type": "array", "items": map[string]any{"type": "string"}},
						"subject": map[string]any{"type": "string"},
						"text":    map[string]any{"type": "string"},
						"html":    map[string]any{"type": "string"},
					},
					"required": []any{"to", "subject"},
				},
				OutputSchema: map[string]any{"type": "object"},
			},
		},
		Executor: &mailExecutor{protocol: opts.Protocol},
	}
}

type mailExecutor struct {
	protocol MailProtocol
}

// Execute reads the Connection credential and dispatches by action. The
// credential is never included in the result.
func (e *mailExecutor) Execute(ctx context.Context, req ExecuteRequest) (any, error) {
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
		return nil, runtimeErr(ErrActionNotFound, "Action %s does not exist.", req.ActionID)
	}
}

func parseMailCredential(raw string) (MailCredential, error) {
	var credential MailCredential
	if strings.TrimSpace(raw) == "" {
		return credential, runtimeErr(ErrCredentialInvalid, "The mail Connection has no credential.")
	}
	if err := json.Unmarshal([]byte(raw), &credential); err != nil {
		return credential, runtimeErr(ErrCredentialInvalid, "The mail Connection credential is not valid JSON.")
	}
	credential.Email = strings.TrimSpace(credential.Email)
	credential.IMAPHost = strings.TrimSpace(credential.IMAPHost)
	credential.SMTPHost = strings.TrimSpace(credential.SMTPHost)
	if credential.Email == "" || credential.AuthorizationCode == "" {
		return credential, runtimeErr(ErrCredentialInvalid, "The mail Connection needs email and authorizationCode.")
	}

	return credential, nil
}

func parseMailSendInput(input map[string]any) (MailSendInput, error) {
	var in MailSendInput
	to, err := mailAddressList(input["to"])
	if err != nil || len(to) == 0 {
		return in, runtimeErr(ErrInvalidInput, "send_email requires a non-empty to list.")
	}
	in.To = to
	if in.Cc, err = optionalMailAddressList(input["cc"]); err != nil {
		return in, runtimeErr(ErrInvalidInput, "send_email cc must be a list of addresses.")
	}
	if in.Bcc, err = optionalMailAddressList(input["bcc"]); err != nil {
		return in, runtimeErr(ErrInvalidInput, "send_email bcc must be a list of addresses.")
	}
	if in.ReplyTo, err = optionalMailAddressList(input["replyTo"]); err != nil {
		return in, runtimeErr(ErrInvalidInput, "send_email replyTo must be a list of addresses.")
	}
	in.Subject, _ = input["subject"].(string)
	in.Text, _ = input["text"].(string)
	in.Html, _ = input["html"].(string)
	if strings.TrimSpace(in.Subject) == "" || (in.Text == "" && in.Html == "") {
		return in, runtimeErr(ErrInvalidInput, "send_email requires subject and text or html.")
	}

	return in, nil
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
		out = append(out, strings.TrimSpace(address))
	}

	return out, nil
}

func mailProtocolErr(err error) error {
	var re *RuntimeError
	if errors.As(err, &re) {
		return err
	}

	return runtimeErr(ErrMailProtocol, "Mail protocol error: %s", err)
}
