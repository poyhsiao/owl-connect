package marketing

import (
	"app/services/contract"
	"app/services/providers/providertest"
	"context"
	"io"
	"net/http"
	"testing"
)

func mailboxValidatorTestExecutor(t *testing.T, handler http.HandlerFunc) *mailboxValidatorExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewMailboxValidatorExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	return executor
}

func TestMailboxValidatorExecutorValidation(t *testing.T) {
	t.Parallel()
	var lastPath string
	executor := mailboxValidatorTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		lastPath = r.URL.Path
		if r.URL.Query().Get("key") != "secret" || r.URL.Query().Get("format") != "json" || r.URL.Query().Get("email") != "a@b.co" {
			t.Errorf("query = %#v", r.URL.Query())
		}
		_, _ = io.WriteString(w, `{"email_address":"a@b.co","is_syntax":true,"status":true,"credits_available":100}`)
	})

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "mailbox_validator.validate_email",
		Input:       map[string]any{"email": "a@b.co"},
		Credentials: `{"apiKey":"secret"}`,
	})
	if err != nil {
		t.Fatalf("execute: %v", err)
	}
	if lastPath != "/v2/validation/single" {
		t.Fatalf("path = %q", lastPath)
	}
	if out.(map[string]any)["status"] != true {
		t.Fatalf("output = %#v", out)
	}
}

func TestMailboxValidatorExecutorPaths(t *testing.T) {
	t.Parallel()
	paths := make(map[string]bool)
	executor := mailboxValidatorTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		paths[r.URL.Path] = true
		_, _ = io.WriteString(w, `{"email_address":"a@b.co","is_disposable":false,"is_free":false,"credits_available":100}`)
	})

	for _, action := range []string{"mailbox_validator.check_disposable_email", "mailbox_validator.check_free_email"} {
		if _, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID:    action,
			Input:       map[string]any{"email": "a@b.co"},
			Credentials: `{"apiKey":"secret"}`,
		}); err != nil {
			t.Fatalf("%s: %v", action, err)
		}
	}
	if !paths["/v2/email/disposable"] || !paths["/v2/email/free"] {
		t.Fatalf("paths = %#v", paths)
	}
}

func TestMailboxValidatorExecutorInputValidation(t *testing.T) {
	t.Parallel()
	executor := mailboxValidatorTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected upstream call")
	})

	for _, input := range []map[string]any{{}, {"email": ""}, {"email": 42}} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID:    "mailbox_validator.validate_email",
			Input:       input,
			Credentials: `{"apiKey":"secret"}`,
		})
		providertest.AssertRuntimeCode(t, err, "invalid_input")
	}

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "mailbox_validator.unknown", Credentials: `{"apiKey":"secret"}`})
	providertest.AssertRuntimeCode(t, err, "action_not_found")
}

func TestMailboxValidatorExecutorUpstreamErrors(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		body string
		code string
	}{
		{"invalid email", `{"error":{"error_code":10001,"error_message":"invalid email"}}`, "provider_error"},
		{"credits", `{"error":{"error_code":10006,"error_message":"insufficient credits"}}`, "rate_limited"},
		{"unknown", `{"error":{"error_code":99999,"error_message":"boom"}}`, "provider_error"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			executor := mailboxValidatorTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				_, _ = io.WriteString(w, test.body)
			})

			_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID:    "mailbox_validator.validate_email",
				Input:       map[string]any{"email": "a@b.co"},
				Credentials: `{"apiKey":"secret"}`,
			})
			providertest.AssertRuntimeCode(t, err, test.code)
		})
	}
}

func TestMailboxValidatorExecutorCredentialValidation(t *testing.T) {
	t.Parallel()
	executor := mailboxValidatorTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected upstream call")
	})

	for _, credentials := range []string{"", "not-json", `{}`, `{"apiKey":" "}`} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID:    "mailbox_validator.validate_email",
			Input:       map[string]any{"email": "a@b.co"},
			Credentials: credentials,
		})
		providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
	}
}
