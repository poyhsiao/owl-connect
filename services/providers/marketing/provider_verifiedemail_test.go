package marketing

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const verifiedemailTestCredentials = `{"apiKey":"verifiedemail-secret"}`

func newVerifiedemailTestExecutor(t *testing.T, handler http.HandlerFunc) *verifiedemailExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewVerifiedemailExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestVerifiedemailActions(t *testing.T) {
	t.Parallel()

	cases := []struct {
		action, path, wantQuery string
		input                   map[string]any
	}{
		{action: "verifiedemail.get_entitlements", path: "/v1/entitlements"},
		{action: "verifiedemail.verify_emails", path: "/v1/verifications", wantQuery: "email=a%40b.c%2Cc%40d.e",
			input: map[string]any{"emails": []any{"a@b.c", "c@d.e"}}},
		{action: "verifiedemail.list_lists", path: "/v1/lists", wantQuery: "limit=10",
			input: map[string]any{"limit": 10, "sortField": "created"}},
		{action: "verifiedemail.get_list", path: "/v1/lists/l1", input: map[string]any{"id": "l1"}},
		{action: "verifiedemail.list_downloads", path: "/v1/downloads", input: map[string]any{"offset": 5}},
		{action: "verifiedemail.get_download", path: "/v1/downloads/d1", input: map[string]any{"id": "d1"}},
	}

	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			t.Parallel()
			executor := newVerifiedemailTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method != http.MethodGet || r.URL.Path != tc.path {
					t.Errorf("request = %s %s, want GET %s", r.Method, r.URL.Path, tc.path)
				}
				if got := r.Header.Get("Authorization"); got != "Bearer verifiedemail-secret" {
					t.Errorf("Authorization = %q", got)
				}
				if tc.wantQuery != "" && !strings.Contains(r.URL.RawQuery, tc.wantQuery) {
					t.Errorf("query = %q, want %q", r.URL.RawQuery, tc.wantQuery)
				}
				_, _ = w.Write([]byte(`{"data":[]}`))
			})
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Credentials: verifiedemailTestCredentials, Input: tc.input,
			})
			if err != nil {
				t.Fatalf("Execute: %v", err)
			}
			if _, ok := out.(map[string]any); !ok {
				t.Fatalf("output = %T, want object", out)
			}
		})
	}
}

func TestVerifiedemailValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newVerifiedemailTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"error":{"code":401,"message":"invalid verifiedemail-secret"}}`))
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "verifiedemail.get_entitlements", Credentials: `bad`})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "verifiedemail.verify_emails", Credentials: verifiedemailTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "verifiedemail.get_list", Credentials: verifiedemailTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "verifiedemail.unknown", Credentials: verifiedemailTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "verifiedemail.get_entitlements", Credentials: verifiedemailTestCredentials})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
	if strings.Contains(err.Error(), "verifiedemail-secret") || !strings.Contains(err.Error(), "[REDACTED]") {
		t.Fatalf("secret leaked: %v", err)
	}

	limited := newVerifiedemailTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"error":{"code":429,"message":"slow down"}}`))
	})
	_, err = limited.Execute(context.Background(), contract.ExecuteRequest{ActionID: "verifiedemail.get_entitlements", Credentials: verifiedemailTestCredentials})
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)
}
