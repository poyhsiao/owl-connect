package comms

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const sendgridTestCredentials = `{"apiKey":"sendgrid-secret"}`

func newSendgridTestExecutor(t *testing.T, handler http.HandlerFunc) *sendgridExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewSendgridExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestSendgridActions(t *testing.T) {
	t.Parallel()

	executor := newSendgridTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if got := r.Header.Get("Authorization"); got != "Bearer sendgrid-secret" {
			t.Errorf("authorization = %q", got)
		}
		switch r.URL.Path {
		case "/v3/user/account":
			_, _ = w.Write([]byte(`{"type":"free","reputation":99.5}`))
		case "/v3/scopes":
			_, _ = w.Write([]byte(`{"scopes":["mail.send"]}`))
		case "/v3/templates":
			if got := r.URL.Query().Get("page_size"); got != "20" {
				t.Errorf("page_size = %q", got)
			}
			_, _ = w.Write([]byte(`{"result":[{"id":"T1","name":"Welcome","generation":"dynamic","updated_at":"2026-01-01","versions":[{"id":"V1","active":1,"editor":"code"}]}],"_metadata":{"count":1,"next":"/v3/templates?page_token=next-tok"}}`))
		case "/v3/mail/send":
			var body map[string]any
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				t.Errorf("decode body: %v", err)
			}
			personalizations := body["personalizations"].([]any)[0].(map[string]any)
			if len(personalizations["to"].([]any)) != 1 {
				t.Errorf("personalizations = %#v", personalizations)
			}
			if content := body["content"].([]any); len(content) != 1 || content[0].(map[string]any)["type"] != "text/plain" {
				t.Errorf("content = %#v", content)
			}
			w.Header().Set("x-message-id", "msg-1")
			w.WriteHeader(http.StatusAccepted)
		default:
			t.Errorf("unexpected request %s %s", r.Method, r.URL.RequestURI())
			w.WriteHeader(http.StatusNotFound)
		}
	})

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "sendgrid.get_account_info", Credentials: sendgridTestCredentials})
	if err != nil {
		t.Fatalf("get_account_info: %v", err)
	}
	if out.(map[string]any)["accountType"] != "free" {
		t.Fatalf("output = %#v", out)
	}

	out, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "sendgrid.get_user_scopes", Credentials: sendgridTestCredentials})
	if err != nil {
		t.Fatalf("get_user_scopes: %v", err)
	}
	if len(out.(map[string]any)["scopes"].([]any)) != 1 {
		t.Fatalf("output = %#v", out)
	}

	out, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "sendgrid.list_transactional_templates", Credentials: sendgridTestCredentials})
	if err != nil {
		t.Fatalf("list_transactional_templates: %v", err)
	}
	if out.(map[string]any)["nextPageToken"] != "next-tok" || out.(map[string]any)["count"] != 1 {
		t.Fatalf("output = %#v", out)
	}

	out, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "sendgrid.send_email", Credentials: sendgridTestCredentials,
		Input: map[string]any{
			"from":        map[string]any{"email": "from@example.com"},
			"to":          []any{map[string]any{"email": "to@example.com"}},
			"subject":     "Hello",
			"textContent": "hi",
		},
	})
	if err != nil {
		t.Fatalf("send_email: %v", err)
	}
	if out.(map[string]any)["accepted"] != true || out.(map[string]any)["messageId"] != "msg-1" {
		t.Fatalf("output = %#v", out)
	}
}

func TestSendgridValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newSendgridTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"errors":[{"message":"sendgrid-secret rejected"}]}`))
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "sendgrid.get_user_scopes", Credentials: `bad`})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "sendgrid.get_user_scopes", Credentials: sendgridTestCredentials})
	if err == nil || strings.Contains(err.Error(), "sendgrid-secret") || !strings.Contains(err.Error(), "[REDACTED]") {
		t.Fatalf("error = %v, want redacted upstream error", err)
	}

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "sendgrid.unknown", Credentials: sendgridTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)

	limited := newSendgridTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"message":"slow down"}`))
	})
	_, err = limited.Execute(context.Background(), contract.ExecuteRequest{ActionID: "sendgrid.get_user_scopes", Credentials: sendgridTestCredentials})
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)
}
