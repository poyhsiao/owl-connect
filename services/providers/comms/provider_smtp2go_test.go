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

const smtp2goTestCredentials = `{"apiKey":"smtp2go-secret"}`

func newSmtp2goTestExecutor(t *testing.T, handler http.HandlerFunc) *smtp2goExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewSmtp2goExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestSmtp2goActions(t *testing.T) {
	t.Parallel()

	cases := []struct {
		action   string
		input    map[string]any
		wantPath string
		wantKey  string
		response string
	}{
		{action: "smtp2go.send_email", input: map[string]any{"sender": "a@example.com", "to": []any{"b@example.com"}, "subject": "Hi", "text_body": "Hello"},
			wantPath: "/email/send", wantKey: "succeeded", response: `{"request_id":"r1","data":{"succeeded":1,"failed":0,"failures":[],"email_id":"e1"}}`},
		{action: "smtp2go.search_activity", wantPath: "/activity/search", wantKey: "events",
			response: `{"request_id":"r2","data":{"events":[{"id":1}],"total_events":1}}`},
		{action: "smtp2go.get_email_summary", wantPath: "/stats/email_summary", wantKey: "summary", response: `{"data":{"total":5}}`},
		{action: "smtp2go.view_api_key_permissions", wantPath: "/api_keys/permissions", wantKey: "permissions",
			response: `{"data":["email/send","domain/view"]}`},
		{action: "smtp2go.list_sender_domains", wantPath: "/domain/view", wantKey: "domains", response: `{"data":{"domains":[{"domain":"example.com"}]}}`},
		{action: "smtp2go.list_single_sender_emails", wantPath: "/single_sender_emails/view", wantKey: "senders",
			response: `{"data":{"senders":[{"email_address":"a@example.com"}]}}`},
		{action: "smtp2go.search_email_templates", wantPath: "/template/search", wantKey: "templates",
			response: `{"data":{"templates":[{"id":"1"}],"total_count":1}}`},
		{action: "smtp2go.get_email_template", input: map[string]any{"id": "1"}, wantPath: "/template/view", wantKey: "template",
			response: `{"data":{"id":"1","template":"Hi"}}`},
	}

	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			t.Parallel()
			executor := newSmtp2goTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method != http.MethodPost || r.URL.Path != tc.wantPath {
					t.Errorf("request = %s %s, want POST %s", r.Method, r.URL.Path, tc.wantPath)
				}
				if got := r.Header.Get("X-Smtp2go-Api-Key"); got != "smtp2go-secret" {
					t.Errorf("api key header = %q", got)
				}
				var body map[string]any
				if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
					t.Errorf("decode body: %v", err)
				}
				_, _ = w.Write([]byte(tc.response))
			})
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Credentials: smtp2goTestCredentials, Input: tc.input,
			})
			if err != nil {
				t.Fatalf("Execute: %v", err)
			}
			result, ok := out.(map[string]any)
			if !ok {
				t.Fatalf("output = %T, want object", out)
			}
			if _, ok := result[tc.wantKey]; !ok {
				t.Fatalf("missing %q in %#v", tc.wantKey, result)
			}
		})
	}
}

func TestSmtp2goValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newSmtp2goTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusBadRequest)
		_, _ = w.Write([]byte(`{"error":"invalid smtp2go-secret"}`))
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "smtp2go.view_api_key_permissions", Credentials: `bad`})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "smtp2go.send_email", Credentials: smtp2goTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "smtp2go.get_email_template", Credentials: smtp2goTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "smtp2go.unknown", Credentials: smtp2goTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "smtp2go.view_api_key_permissions", Credentials: smtp2goTestCredentials})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadRequest)
	if strings.Contains(err.Error(), "smtp2go-secret") || !strings.Contains(err.Error(), "[REDACTED]") {
		t.Fatalf("secret leaked: %v", err)
	}

	limited := newSmtp2goTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"error":"slow down"}`))
	})
	_, err = limited.Execute(context.Background(), contract.ExecuteRequest{ActionID: "smtp2go.view_api_key_permissions", Credentials: smtp2goTestCredentials})
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)
}
