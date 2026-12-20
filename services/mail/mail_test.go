package services_test

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	"app/services"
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

	out, err := provider.Executor.Execute(context.Background(), services.ExecuteRequest{ActionID: "mail.list_folders", Credentials: credentials})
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

// The provider only exposes sending as its own action, so a workspace policy
// can block it without blocking mailbox reads.
func TestMailProviderSendEmailIsItsOwnAction(t *testing.T) {
	provider := services.MailProvider(services.MailProviderOptions{Protocol: &fakeMailProtocol{}})
	if action := findAction(t, provider, "mail.send_email"); action.OperationType != "write" {
		t.Fatalf("send_email operation = %q, want write", action.OperationType)
	}
	if action := findAction(t, provider, "mail.list_folders"); action.OperationType != "read" {
		t.Fatalf("list_folders operation = %q, want read", action.OperationType)
	}
}

// Missing credentials never reach the protocol.
func TestMailProviderRejectsMissingCredential(t *testing.T) {
	provider := services.MailProvider(services.MailProviderOptions{Protocol: &fakeMailProtocol{}})

	_, err := provider.Executor.Execute(context.Background(), services.ExecuteRequest{ActionID: "mail.list_folders"})
	var re *services.RuntimeError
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

	out, err := provider.Executor.Execute(context.Background(), services.ExecuteRequest{ActionID: "mail.send_email", Credentials: credentials, Input: map[string]any{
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

	_, err := provider.Executor.Execute(context.Background(), services.ExecuteRequest{ActionID: "mail.list_folders", Credentials: "not-json"})
	var re *services.RuntimeError
	if !errors.As(err, &re) || re.Code != "connection_credential_invalid" {
		t.Fatalf("err = %v, want connection_credential_invalid", err)
	}
}

// Transport failures (bad credentials, unreachable hosts) map to the mail
// protocol error and never echo the credential.
func TestMailProviderMapsTransportError(t *testing.T) {
	provider := services.MailProvider(services.MailProviderOptions{Protocol: &fakeMailProtocol{
		onValidateIMAP: func(services.MailCredential) error {
			return errors.New("imap: a1 NO [AUTHENTICATIONFAILED] Invalid credentials")
		},
	}})
	credentials := `{"email":"agent@example.com","authorizationCode":"imap-secret","imapHost":"imap.example.com"}`

	_, err := provider.Executor.Execute(context.Background(), services.ExecuteRequest{ActionID: "mail.list_folders", Credentials: credentials})
	var re *services.RuntimeError
	if !errors.As(err, &re) || re.Code != "mail_protocol_error" || re.Status != 502 {
		t.Fatalf("err = %v, want mail_protocol_error/502", err)
	}
	if strings.Contains(err.Error(), "imap-secret") {
		t.Fatalf("err = %v leaked the credential", err)
	}
}

// A protocol error that is already a RuntimeError keeps its own code and
// status instead of being flattened into mail_protocol_error.
func TestMailProviderKeepsProtocolRuntimeError(t *testing.T) {
	provider := services.MailProvider(services.MailProviderOptions{Protocol: &fakeMailProtocol{
		onValidateIMAP: func(services.MailCredential) error {
			return &services.RuntimeError{Code: "connection_credential_invalid", Status: 422, Message: "bad host"}
		},
	}})
	credentials := `{"email":"agent@example.com","authorizationCode":"imap-secret","imapHost":"imap.example.com"}`

	_, err := provider.Executor.Execute(context.Background(), services.ExecuteRequest{ActionID: "mail.list_folders", Credentials: credentials})
	var re *services.RuntimeError
	if !errors.As(err, &re) || re.Code != "connection_credential_invalid" || re.Status != 422 {
		t.Fatalf("err = %v, want the protocol's connection_credential_invalid/422", err)
	}
}

// A credential without imapHost fails before any network I/O.
func TestMailProviderRejectsMissingIMAPHost(t *testing.T) {
	provider := services.MailProvider(services.MailProviderOptions{})
	credentials := `{"email":"agent@example.com","authorizationCode":"imap-secret"}`

	_, err := provider.Executor.Execute(context.Background(), services.ExecuteRequest{ActionID: "mail.list_folders", Credentials: credentials})
	var re *services.RuntimeError
	if !errors.As(err, &re) || re.Code != "connection_credential_invalid" || re.Status != 422 {
		t.Fatalf("err = %v, want connection_credential_invalid/422", err)
	}
}

func findAction(t *testing.T, provider *services.Provider, id string) services.ActionDefinition {
	t.Helper()
	for _, action := range provider.Actions {
		if action.ID == id {
			return action
		}
	}
	t.Fatalf("action %s not found in %+v", id, provider.Actions)
	return services.ActionDefinition{}
}

type fakeMailProtocol struct {
	onValidateIMAP func(credential services.MailCredential) error
	onSend         func(credential services.MailCredential, in services.MailSendInput) (services.MailSendResult, error)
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
