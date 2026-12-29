package devtools

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const ngrokTestCredentials = `{"apiKey":"ngrok-secret"}`

func newNgrokTestExecutor(t *testing.T, handler http.HandlerFunc) *ngrokExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewNgrokExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestNgrokActions(t *testing.T) {
	t.Parallel()

	cases := []struct {
		action string
		input  map[string]any
		path   string
		query  string
		output string
	}{
		{"ngrok.list_endpoints", map[string]any{"limit": 5, "before_id": "ep0", "filter": "public_url.attr==\"a\""}, "/endpoints", "before_id=ep0&filter=public_url.attr%3D%3D%22a%22&limit=5", `{"endpoints":[]}`},
		{"ngrok.get_endpoint", map[string]any{"endpoint_id": "ep1"}, "/endpoints/ep1", "", `{"id":"ep1"}`},
		{"ngrok.list_tunnels", map[string]any{"limit": 2}, "/tunnels", "limit=2", `{"tunnels":[]}`},
		{"ngrok.list_tunnel_sessions", map[string]any{"filter": "status==\"online\""}, "/tunnel_sessions", "filter=status%3D%3D%22online%22", `{"tunnel_sessions":[]}`},
		{"ngrok.list_reserved_domains", map[string]any{}, "/reserved_domains", "", `{"reserved_domains":[]}`},
		{"ngrok.get_reserved_domain", map[string]any{"reserved_domain_id": "rd1"}, "/reserved_domains/rd1", "", `{"id":"rd1"}`},
	}

	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			called := false
			executor := newNgrokTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				called = true
				if r.Method != http.MethodGet || r.URL.Path != tc.path || r.URL.RawQuery != tc.query {
					t.Errorf("%s %s?%s, want GET %s?%s", r.Method, r.URL.Path, r.URL.RawQuery, tc.path, tc.query)
				}
				if r.Header.Get("Authorization") != "Bearer ngrok-secret" || r.Header.Get("ngrok-version") != "2" {
					t.Errorf("missing ngrok headers")
				}
				w.Header().Set("Content-Type", "application/json")
				_, _ = w.Write([]byte(tc.output))
			})
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Input: tc.input, Credentials: ngrokTestCredentials,
			})
			if err != nil {
				t.Fatalf("Execute: %v", err)
			}
			if !called || out == nil {
				t.Fatal("upstream not called or nil output")
			}
		})
	}
}

func TestNgrokValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newNgrokTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"msg":"ngrok-secret rejected"}`))
	})

	for _, tc := range []struct {
		action string
		input  map[string]any
	}{
		{"ngrok.get_endpoint", map[string]any{}},
		{"ngrok.get_reserved_domain", map[string]any{}},
	} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: tc.action, Input: tc.input, Credentials: ngrokTestCredentials,
		})
		providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)
	}

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "ngrok.list_endpoints", Credentials: `bad`,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "ngrok.list_endpoints", Credentials: ngrokTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, "provider_error")
	if !strings.Contains(err.Error(), "[REDACTED]") || strings.Contains(err.Error(), "ngrok-secret") {
		t.Fatalf("secret leaked: %v", err)
	}

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "ngrok.unknown", Credentials: ngrokTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)

	limited := newNgrokTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"msg":"slow down"}`))
	})
	_, err = limited.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "ngrok.list_endpoints", Credentials: ngrokTestCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)
}
