package productivity

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const quipteamsTestCredentials = `{"apiKey":"quipteams-secret"}`

func newQuipteamsTestExecutor(t *testing.T, handler http.HandlerFunc) *quipteamsExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewQuipteamsExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestQuipteamsActions(t *testing.T) {
	t.Parallel()

	cases := []struct {
		action    string
		input     map[string]any
		wantPath  string
		resultKey string
	}{
		{action: "quipteams.list_quotes", input: map[string]any{"status": "open"}, wantPath: "/api/v1/quotes", resultKey: "quotes"},
		{action: "quipteams.get_quote", input: map[string]any{"id": "q1"}, wantPath: "/api/v1/quotes/q1", resultKey: "quote"},
		{action: "quipteams.list_assets", wantPath: "/api/v1/assets", resultKey: "assets"},
		{action: "quipteams.list_device_actions", wantPath: "/api/v1/device-actions", resultKey: "deviceActions"},
		{action: "quipteams.get_device_action", input: map[string]any{"id": "d1", "include_asset": true}, wantPath: "/api/v1/device-actions/d1", resultKey: "deviceAction"},
		{action: "quipteams.list_products", wantPath: "/api/v1/products", resultKey: "products"},
		{action: "quipteams.get_product", input: map[string]any{"id": "p1"}, wantPath: "/api/v1/products/p1", resultKey: "product"},
		{action: "quipteams.list_kits", wantPath: "/api/v1/kits", resultKey: "kits"},
		{action: "quipteams.get_kit", input: map[string]any{"id": "k1"}, wantPath: "/api/v1/kits/k1", resultKey: "kit"},
		{action: "quipteams.list_employees", wantPath: "/api/v1/employees", resultKey: "employees"},
		{action: "quipteams.get_employee", input: map[string]any{"id": "e1"}, wantPath: "/api/v1/employees/e1", resultKey: "employee"},
	}

	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			t.Parallel()
			executor := newQuipteamsTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method != http.MethodGet || r.URL.Path != tc.wantPath {
					t.Errorf("request = %s %s, want GET %s", r.Method, r.URL.Path, tc.wantPath)
				}
				if got := r.Header.Get("Authorization"); got != "Bearer quipteams-secret" {
					t.Errorf("authorization = %q", got)
				}
				if strings.HasPrefix(tc.action, "quipteams.list_") {
					_, _ = w.Write([]byte(`{"data":[{"id":"row-1"}],"meta":{"next_cursor":"cursor-2"}}`))
					return
				}
				_, _ = w.Write([]byte(`{"data":{"id":"obj-1"}}`))
			})
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Credentials: quipteamsTestCredentials, Input: tc.input,
			})
			if err != nil {
				t.Fatalf("Execute: %v", err)
			}
			result, ok := out.(map[string]any)
			if !ok {
				t.Fatalf("output = %T, want object", out)
			}
			if _, ok := result[tc.resultKey]; !ok {
				t.Fatalf("missing %q in %#v", tc.resultKey, result)
			}
		})
	}
}

func TestQuipteamsValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newQuipteamsTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"error":{"message":"quipteams-secret rejected"}}`))
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "quipteams.list_products", Credentials: `bad`})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "quipteams.get_quote", Credentials: quipteamsTestCredentials, Input: map[string]any{"id": "a/b"}})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "quipteams.list_products", Credentials: quipteamsTestCredentials})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
	if !strings.Contains(err.Error(), "[REDACTED]") || strings.Contains(err.Error(), "quipteams-secret") {
		t.Fatalf("secret leaked: %v", err)
	}

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "quipteams.unknown", Credentials: quipteamsTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)

	limited := newQuipteamsTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"message":"slow down"}`))
	})
	_, err = limited.Execute(context.Background(), contract.ExecuteRequest{ActionID: "quipteams.list_products", Credentials: quipteamsTestCredentials})
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)
}
