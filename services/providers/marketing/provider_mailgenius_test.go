package marketing

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const mailgeniusCredentials = `{"apiKey":"mg-secret"}`

func newMailgeniusTestExecutor(t *testing.T, handler http.HandlerFunc) *mailgeniusExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewMailgeniusExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	return executor
}

func TestMailgeniusActions(t *testing.T) {
	t.Parallel()

	var paths []string
	var authorization string
	executor := newMailgeniusTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		paths = append(paths, r.URL.RequestURI())
		authorization = r.Header.Get("Authorization")
		_, _ = io.WriteString(w, `{"daily_limit":100,"test_emails":[{"id":1}],"id":7}`)
	})
	for _, tc := range []struct {
		action string
		input  map[string]any
		key    string
	}{
		{"mailgenius.get_daily_limit", nil, "dailyLimit"},
		{"mailgenius.create_email_audit", nil, "audit"},
		{"mailgenius.get_email_result", map[string]any{"slug": "abc-123"}, "result"},
		{"mailgenius.list_email_audits", map[string]any{"fromTimestamp": 10, "perPage": 5, "used": true}, "testEmails"},
	} {
		out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: tc.action, Input: tc.input, Credentials: mailgeniusCredentials,
		})
		if err != nil {
			t.Fatalf("%s: %v", tc.action, err)
		}
		if _, ok := out.(map[string]any)[tc.key]; !ok {
			t.Fatalf("%s: missing %s in %#v", tc.action, tc.key, out)
		}
	}
	if authorization != "Bearer mg-secret" {
		t.Fatalf("authorization = %q", authorization)
	}
	if paths[2] != "/external/api/email-result/abc-123" {
		t.Fatalf("result path = %q", paths[2])
	}
	if !strings.Contains(paths[3], "per_page=5") || !strings.Contains(paths[3], "used=true") {
		t.Fatalf("audit query = %q", paths[3])
	}
}

func TestMailgeniusValidationAndCredentialErrors(t *testing.T) {
	t.Parallel()

	executor := newMailgeniusTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
	})
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "mailgenius.get_email_result", Credentials: mailgeniusCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "invalid_input", http.StatusUnprocessableEntity)
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "mailgenius.list_email_audits", Input: map[string]any{"used": "yes"}, Credentials: mailgeniusCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "invalid_input", http.StatusUnprocessableEntity)
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "mailgenius.unknown", Credentials: mailgeniusCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "action_not_found", http.StatusNotFound)
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "mailgenius.get_daily_limit"})
	providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
}

func TestMailgeniusUpstreamErrorsAndRedaction(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		name   string
		status int
		body   string
		code   string
		want   int
	}{
		{"bad request", http.StatusBadRequest, `{"error":"mg-secret invalid"}`, "invalid_input", http.StatusUnprocessableEntity},
		{"rate limited", http.StatusTooManyRequests, `{"message":"limit"}`, "rate_limited", http.StatusTooManyRequests},
		{"unauthorized", http.StatusUnauthorized, `{"message":"bad mg-secret"}`, "provider_error", http.StatusBadGateway},
		{"server", http.StatusInternalServerError, ``, "provider_error", http.StatusBadGateway},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			executor := newMailgeniusTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(tc.status)
				_, _ = io.WriteString(w, tc.body)
			})
			_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: "mailgenius.get_daily_limit", Credentials: mailgeniusCredentials,
			})
			providertest.RequireRuntimeStatus(t, err, tc.code, tc.want)
			if strings.Contains(err.Error(), "mg-secret") {
				t.Fatalf("credential leaked in error: %v", err)
			}
		})
	}
}
