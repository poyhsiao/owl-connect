package marketing

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const mailsSoCredentials = `{"apiKey":"mails-secret"}`

const mailsSoValidationResponse = `{"data":{"id":"v1","email":"a@b.com","score":90,"isv_format":true,"isv_domain":true,"isv_mx":true,"isv_noblock":true,"isv_nocatchall":true,"isv_nogeneric":true,"is_free":false,"result":"deliverable","reason":"accepted_email"}}`

const mailsSoBatchResponse = `{"id":"b1","created_at":"2026-01-01T00:00:00Z","updated_at":"2026-01-01T00:00:00Z","user_id":"u1","size":1,"emails":[{"id":"v1","email":"a@b.com","score":90,"isv_format":true,"isv_domain":true,"isv_mx":null,"isv_noblock":true,"isv_nocatchall":true,"isv_nogeneric":true,"is_free":false,"result":"deliverable","reason":"accepted_email"}]}`

func newMailsSoTestExecutor(t *testing.T, handler http.HandlerFunc) *mailsSoExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewMailsSoExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	return executor
}

func TestMailsSoActions(t *testing.T) {
	t.Parallel()

	var apiKey string
	var batchBody map[string]any
	executor := newMailsSoTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		apiKey = r.Header.Get("x-mails-api-key")
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/v1/validate":
			_, _ = io.WriteString(w, mailsSoValidationResponse)
		case r.Method == http.MethodPost && r.URL.Path == "/v1/batch":
			_ = json.NewDecoder(r.Body).Decode(&batchBody)
			_, _ = io.WriteString(w, mailsSoBatchResponse)
		case r.Method == http.MethodGet && r.URL.Path == "/v1/batch/b1":
			_, _ = io.WriteString(w, mailsSoBatchResponse)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	})
	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "mails_so.validate_email", Input: map[string]any{"email": "a@b.com"}, Credentials: mailsSoCredentials,
	})
	if err != nil {
		t.Fatalf("validate_email: %v", err)
	}
	if out.(map[string]any)["result"] != "deliverable" || out.(map[string]any)["isValidFormat"] != true {
		t.Fatalf("validation output = %#v", out)
	}
	out, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "mails_so.create_validation_batch", Input: map[string]any{"emails": []any{"a@b.com"}}, Credentials: mailsSoCredentials,
	})
	if err != nil {
		t.Fatalf("create_validation_batch: %v", err)
	}
	if out.(map[string]any)["id"] != "b1" {
		t.Fatalf("batch output = %#v", out)
	}
	if batchBody["emails"].([]any)[0] != "a@b.com" {
		t.Fatalf("batch body = %#v", batchBody)
	}
	out, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "mails_so.get_validation_batch", Input: map[string]any{"batchId": "b1"}, Credentials: mailsSoCredentials,
	})
	if err != nil {
		t.Fatalf("get_validation_batch: %v", err)
	}
	if len(out.(map[string]any)["emails"].([]any)) != 1 {
		t.Fatalf("batch emails = %#v", out)
	}
	if apiKey != "mails-secret" {
		t.Fatalf("api key header = %q", apiKey)
	}
}

func TestMailsSoValidationAndCredentialErrors(t *testing.T) {
	t.Parallel()

	executor := newMailsSoTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
	})
	for _, request := range []contract.ExecuteRequest{
		{ActionID: "mails_so.validate_email"},
		{ActionID: "mails_so.create_validation_batch"},
		{ActionID: "mails_so.create_validation_batch", Input: map[string]any{"emails": []any{}}},
		{ActionID: "mails_so.get_validation_batch"},
	} {
		request.Credentials = mailsSoCredentials
		_, err := executor.Execute(context.Background(), request)
		providertest.RequireRuntimeStatus(t, err, "invalid_input", http.StatusUnprocessableEntity)
	}
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "mails_so.unknown", Credentials: mailsSoCredentials})
	providertest.RequireRuntimeStatus(t, err, "action_not_found", http.StatusNotFound)
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "mails_so.validate_email"})
	providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
}

func TestMailsSoUpstreamErrorsAndRedaction(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		name   string
		status int
		body   string
		code   string
		want   int
	}{
		{"bad request", http.StatusBadRequest, `{"error":"invalid email"}`, "invalid_input", http.StatusUnprocessableEntity},
		{"rate limited", http.StatusTooManyRequests, `{"message":"slow"}`, "rate_limited", http.StatusTooManyRequests},
		{"unauthorized", http.StatusUnauthorized, `{"message":"mails-secret rejected"}`, "provider_error", http.StatusBadGateway},
		{"server", http.StatusInternalServerError, `{"message":"boom"}`, "provider_error", http.StatusBadGateway},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			executor := newMailsSoTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(tc.status)
				_, _ = io.WriteString(w, tc.body)
			})
			_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: "mails_so.validate_email", Input: map[string]any{"email": "a@b.com"}, Credentials: mailsSoCredentials,
			})
			providertest.RequireRuntimeStatus(t, err, tc.code, tc.want)
			if strings.Contains(err.Error(), "mails-secret") {
				t.Fatalf("credential leaked in error: %v", err)
			}
		})
	}
}
