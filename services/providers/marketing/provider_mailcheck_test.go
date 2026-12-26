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

const mailcheckCredentials = `{"apiKey":"check-secret"}`

func newMailcheckTestExecutor(t *testing.T, handler http.HandlerFunc) *mailcheckExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewMailcheckExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	return executor
}

func TestMailcheckActions(t *testing.T) {
	t.Parallel()

	var paths []string
	var authorization string
	executor := newMailcheckTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		paths = append(paths, r.URL.Path)
		authorization = r.Header.Get("Authorization")
		_, _ = io.WriteString(w, `{"account":{"user":{"email":"a@b.com"}},"domain":"example.com","email":"a@b.com"}`)
	})
	for _, tc := range []struct {
		action string
		input  map[string]any
		key    string
	}{
		{"mailcheck.get_status", nil, "status"},
		{"mailcheck.verify_email", map[string]any{"email": "a@b.com"}, "email"},
		{"mailcheck.validate_domain", map[string]any{"domain": "example.com"}, "domain"},
	} {
		out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: tc.action, Input: tc.input, Credentials: mailcheckCredentials,
		})
		if err != nil {
			t.Fatalf("%s: %v", tc.action, err)
		}
		if _, ok := out.(map[string]any)[tc.key]; !ok {
			t.Fatalf("%s: missing %s in %#v", tc.action, tc.key, out)
		}
	}
	if authorization != "Bearer check-secret" {
		t.Fatalf("authorization = %q", authorization)
	}
	if strings.Join(paths, ",") != "/status,/email/a@b.com,/domain/example.com" {
		t.Fatalf("paths = %#v", paths)
	}
}

func TestMailcheckValidationAndCredentialErrors(t *testing.T) {
	t.Parallel()

	executor := newMailcheckTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
	})
	for _, request := range []contract.ExecuteRequest{
		{ActionID: "mailcheck.verify_email"},
		{ActionID: "mailcheck.validate_domain", Input: map[string]any{"domain": " "}},
	} {
		request.Credentials = mailcheckCredentials
		_, err := executor.Execute(context.Background(), request)
		providertest.RequireRuntimeStatus(t, err, "invalid_input", http.StatusUnprocessableEntity)
	}
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "mailcheck.unknown", Credentials: mailcheckCredentials})
	providertest.RequireRuntimeStatus(t, err, "action_not_found", http.StatusNotFound)
	for _, credentials := range []string{"", "not-json", `{"apiKey":""}`} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "mailcheck.get_status", Credentials: credentials})
		providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
	}
}

func TestMailcheckUpstreamErrorsAndRedaction(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		name   string
		status int
		body   string
		code   string
		want   int
	}{
		{"bad request", http.StatusBadRequest, `{"error":"invalid email"}`, "invalid_input", http.StatusUnprocessableEntity},
		{"rate limited", http.StatusTooManyRequests, `{"message":"slow down"}`, "rate_limited", http.StatusTooManyRequests},
		{"unauthorized", http.StatusUnauthorized, `{"message":"Bearer check-secret rejected"}`, "provider_error", http.StatusBadGateway},
		{"server", http.StatusInternalServerError, `{"error":"boom"}`, "provider_error", http.StatusBadGateway},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			executor := newMailcheckTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(tc.status)
				_, _ = io.WriteString(w, tc.body)
			})
			_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: "mailcheck.get_status", Credentials: mailcheckCredentials,
			})
			providertest.RequireRuntimeStatus(t, err, tc.code, tc.want)
			if strings.Contains(err.Error(), "check-secret") {
				t.Fatalf("credential leaked in error: %v", err)
			}
		})
	}
}
