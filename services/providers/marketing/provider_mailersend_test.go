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

const mailersendCredentials = `{"apiKey":"send-secret"}`

func newMailersendTestExecutor(t *testing.T, handler http.HandlerFunc) *mailersendExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewMailersendExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	return executor
}

func TestMailersendActions(t *testing.T) {
	t.Parallel()

	var authorization string
	var calls []string
	var sendBody map[string]any
	executor := newMailersendTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		authorization = r.Header.Get("Authorization")
		calls = append(calls, r.Method+" "+r.URL.RequestURI())
		if r.URL.Path == "/v1/email" {
			w.Header().Set("x-message-id", "msg-1")
			_ = json.NewDecoder(r.Body).Decode(&sendBody)
			_, _ = io.WriteString(w, `{}`)
			return
		}
		_, _ = io.WriteString(w, `{"data":[]}`)
	})
	cases := []struct {
		action string
		input  map[string]any
	}{
		{"mailersend.send_email", map[string]any{"from": map[string]any{"email": "a@b.com"}, "to": []any{}, "text": "hi"}},
		{"mailersend.list_messages", map[string]any{"limit": 10}},
		{"mailersend.get_message", map[string]any{"message_id": "m1"}},
		{"mailersend.list_domains", map[string]any{"name": "example.com"}},
		{"mailersend.get_domain", map[string]any{"domain_id": "d1"}},
		{"mailersend.list_domain_recipients", map[string]any{"domain_id": "d1"}},
		{"mailersend.get_domain_dns_records", map[string]any{"domain_id": "d1"}},
		{"mailersend.get_domain_verification_status", map[string]any{"domain_id": "d1"}},
		{"mailersend.list_templates", nil},
		{"mailersend.get_template", map[string]any{"template_id": "t1"}},
		{"mailersend.list_sender_identities", map[string]any{"domain_id": "d1"}},
		{"mailersend.get_sender_identity", map[string]any{"identity_id": "i1"}},
	}
	for _, tc := range cases {
		out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: tc.action, Input: tc.input, Credentials: mailersendCredentials,
		})
		if err != nil {
			t.Fatalf("%s: %v", tc.action, err)
		}
		if out == nil {
			t.Fatalf("%s: nil output", tc.action)
		}
	}
	if authorization != "Bearer send-secret" {
		t.Fatalf("authorization = %q", authorization)
	}
	if sendBody["text"] != "hi" {
		t.Fatalf("send body = %#v", sendBody)
	}
	if calls[0] != "POST /v1/email" || calls[2] != "GET /v1/messages/m1" || calls[7] != "GET /v1/domains/d1/verify" {
		t.Fatalf("calls = %#v", calls)
	}
}

func TestMailersendValidationAndCredentialErrors(t *testing.T) {
	t.Parallel()

	executor := newMailersendTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
	})
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "mailersend.send_email", Credentials: mailersendCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "invalid_input", http.StatusUnprocessableEntity)
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "mailersend.get_domain", Credentials: mailersendCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "invalid_input", http.StatusUnprocessableEntity)
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "mailersend.unknown", Credentials: mailersendCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "action_not_found", http.StatusNotFound)
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "mailersend.list_domains"})
	providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
}

func TestMailersendUpstreamErrorsAndRedaction(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		name   string
		status int
		body   string
		code   string
		want   int
	}{
		{"bad request", http.StatusBadRequest, `{"message":"invalid"}`, "invalid_input", http.StatusUnprocessableEntity},
		{"rate limited", http.StatusTooManyRequests, `{"message":"slow"}`, "rate_limited", http.StatusTooManyRequests},
		{"unauthorized", http.StatusUnauthorized, `{"message":"Bearer send-secret rejected"}`, "provider_error", http.StatusBadGateway},
		{"server", http.StatusInternalServerError, ``, "provider_error", http.StatusBadGateway},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			executor := newMailersendTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(tc.status)
				_, _ = io.WriteString(w, tc.body)
			})
			_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: "mailersend.list_domains", Credentials: mailersendCredentials,
			})
			providertest.RequireRuntimeStatus(t, err, tc.code, tc.want)
			if strings.Contains(err.Error(), "send-secret") {
				t.Fatalf("credential leaked in error: %v", err)
			}
		})
	}
}
