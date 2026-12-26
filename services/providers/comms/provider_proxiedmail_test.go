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

const proxiedmailTestCredentials = `{"apiKey":"proxiedmail-secret"}`

func newProxiedmailTestExecutor(t *testing.T, handler http.HandlerFunc) *proxiedmailExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewProxiedmailExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestProxiedmailActions(t *testing.T) {
	t.Parallel()

	cases := []struct {
		action string
		input  map[string]any
		method string
		path   string
		check  func(*testing.T, map[string]any)
	}{
		{
			"proxiedmail.list_proxy_bindings", map[string]any{}, http.MethodGet, "/proxy-bindings", nil,
		},
		{
			"proxiedmail.create_proxy_binding",
			map[string]any{"realAddresses": []any{"a@example.com"}, "proxyAddress": "p@example.com", "isBrowsable": true},
			http.MethodPost, "/proxy-bindings",
			func(t *testing.T, body map[string]any) {
				data, _ := body["data"].(map[string]any)
				attrs, _ := data["attributes"].(map[string]any)
				if attrs["real_addresses"] == nil || attrs["proxy_address"] != "p@example.com" || attrs["is_browsable"] != true {
					t.Errorf("attributes = %v", attrs)
				}
			},
		},
		{
			"proxiedmail.update_proxy_binding",
			map[string]any{"proxyBindingId": "pb/1", "description": "updated"},
			http.MethodPatch, "/proxy-bindings/pb%2F1",
			func(t *testing.T, body map[string]any) {
				data, _ := body["data"].(map[string]any)
				attrs, _ := data["attributes"].(map[string]any)
				if attrs["description"] != "updated" || data["id"] != "pb/1" {
					t.Errorf("body = %v", body)
				}
			},
		},
		{"proxiedmail.list_received_email_links", map[string]any{"proxyBindingId": "pb1"}, http.MethodGet, "/received-emails-links/pb1", nil},
		{"proxiedmail.get_received_email", map[string]any{"receivedEmailId": "re1"}, http.MethodGet, "/received-emails/re1", nil},
	}

	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			called := false
			executor := newProxiedmailTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				called = true
				if r.Method != tc.method || r.URL.EscapedPath() != tc.path || r.Header.Get("Token") != "proxiedmail-secret" {
					t.Errorf("%s %s Token=%q", r.Method, r.URL.EscapedPath(), r.Header.Get("Token"))
				}
				if tc.check != nil {
					var body map[string]any
					_ = json.NewDecoder(r.Body).Decode(&body)
					tc.check(t, body)
				}
				w.Header().Set("Content-Type", "application/json")
				_, _ = w.Write([]byte(`{"data":[],"meta":{}}`))
			})
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Input: tc.input, Credentials: proxiedmailTestCredentials,
			})
			if err != nil || !called || out == nil {
				t.Fatalf("Execute: out=%v err=%v called=%v", out, err, called)
			}
		})
	}
}

func TestProxiedmailValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newProxiedmailTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"message":"proxiedmail-secret rejected"}`))
	})
	for _, tc := range []struct {
		action string
		input  map[string]any
	}{
		{"proxiedmail.create_proxy_binding", map[string]any{"realAddresses": "not-an-array"}},
		{"proxiedmail.update_proxy_binding", map[string]any{"proxyBindingId": "pb1"}},
		{"proxiedmail.get_received_email", map[string]any{}},
		{"proxiedmail.list_received_email_links", map[string]any{}},
	} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: tc.action, Input: tc.input, Credentials: proxiedmailTestCredentials,
		})
		providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)
	}
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "proxiedmail.list_proxy_bindings", Credentials: `bad`,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "proxiedmail.list_proxy_bindings", Credentials: proxiedmailTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, "provider_error")
	if !strings.Contains(err.Error(), "[REDACTED]") || strings.Contains(err.Error(), "proxiedmail-secret") {
		t.Fatalf("secret leaked: %v", err)
	}
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "proxiedmail.unknown", Credentials: proxiedmailTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)
	limited := newProxiedmailTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"message":"slow down"}`))
	})
	_, err = limited.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "proxiedmail.list_proxy_bindings", Credentials: proxiedmailTestCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)
}
