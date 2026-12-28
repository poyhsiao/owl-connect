package security

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const zorusTestCredentials = `{"apiKey":"zorus-secret"}`

func newZorusTestExecutor(t *testing.T, handler http.HandlerFunc) *zorusExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewZorusExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestZorusActions(t *testing.T) {
	t.Parallel()
	cases := []struct {
		action   string
		wantPath string
	}{
		{"zorus.search_customers", "/api/customers/search"},
		{"zorus.search_endpoints", "/api/endpoints/search"},
		{"zorus.search_groups", "/api/groups/search"},
		{"zorus.search_policies", "/api/policies/search"},
		{"zorus.search_active_unblock_requests", "/api/unblock-requests/active/search"},
	}
	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			t.Parallel()
			executor := newZorusTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method != http.MethodPost || r.URL.Path != tc.wantPath {
					t.Errorf("request = %s %s, want POST %s", r.Method, r.URL.Path, tc.wantPath)
				}
				if got := r.Header.Get("Authorization"); got != "Impersonation zorus-secret" {
					t.Errorf("Authorization = %q", got)
				}
				if got := r.Header.Get("Zorus-Api-Version"); got != "1.0" {
					t.Errorf("Zorus-Api-Version = %q", got)
				}
				_, _ = w.Write([]byte(`[{"uuid":"c1"}]`))
			})
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID:    tc.action,
				Credentials: zorusTestCredentials,
				Input:       map[string]any{"page": 1, "pageSize": 10, "nameContains": "acme"},
			})
			if err != nil {
				t.Fatalf("Execute: %v", err)
			}
			result, ok := out.(map[string]any)
			if !ok {
				t.Fatalf("output = %T, want object", out)
			}
			items, ok := result["items"].([]any)
			if !ok || len(items) != 1 {
				t.Fatalf("items = %v, want one result", result["items"])
			}
		})
	}
}

func TestZorusValidationAndErrors(t *testing.T) {
	t.Parallel()
	executor := newZorusTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusBadRequest)
		_, _ = w.Write([]byte(`{"message":"zorus-secret rejected"}`))
	})
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "zorus.search_customers", Credentials: "bad"})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "zorus.search_customers", Credentials: zorusTestCredentials, Input: map[string]any{"page": 0}})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "zorus.search_customers", Credentials: zorusTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)
	if !strings.Contains(err.Error(), "[REDACTED]") || strings.Contains(err.Error(), "zorus-secret") {
		t.Fatalf("secret leaked: %v", err)
	}
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "zorus.unknown", Credentials: zorusTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)
}
