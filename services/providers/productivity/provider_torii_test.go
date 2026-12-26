package productivity

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const toriiTestCredentials = `{"apiKey":"torii-secret"}`

func newToriiTestExecutor(t *testing.T, handler http.HandlerFunc) *toriiExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewToriiExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestToriiActions(t *testing.T) {
	t.Parallel()

	cases := []struct {
		action   string
		input    map[string]any
		wantPath string
		wantKey  string
		array    bool
	}{
		{action: "torii.get_organization", wantPath: "/orgs/my", wantKey: "organization"},
		{action: "torii.list_apps", wantPath: "/apps", wantKey: "apps", array: true},
		{action: "torii.get_app", input: map[string]any{"appId": 10}, wantPath: "/apps/10", wantKey: "app"},
		{action: "torii.list_users", wantPath: "/users", wantKey: "users", array: true},
		{action: "torii.get_user", input: map[string]any{"userId": 20}, wantPath: "/users/20", wantKey: "user"},
		{action: "torii.list_contracts", input: map[string]any{"filterFields": map[string]any{"status": "active"}, "apiVersion": "2024-01-01"}, wantPath: "/contracts", wantKey: "contracts", array: true},
		{action: "torii.get_contract", input: map[string]any{"contractId": 30}, wantPath: "/contracts/30", wantKey: "contract"},
		{action: "torii.list_transactions", wantPath: "/transactions", wantKey: "transactions", array: true},
		{action: "torii.list_workflows", wantPath: "/workflows", wantKey: "workflows", array: true},
	}

	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			t.Parallel()
			executor := newToriiTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method != http.MethodGet || r.URL.Path != tc.wantPath {
					t.Errorf("request = %s %s, want GET %s", r.Method, r.URL.Path, tc.wantPath)
				}
				if got := r.Header.Get("Authorization"); got != "Bearer torii-secret" {
					t.Errorf("authorization = %q", got)
				}
				if tc.action == "torii.list_contracts" {
					if got := r.Header.Get("x-api-version"); got != "2024-01-01" {
						t.Errorf("x-api-version = %q", got)
					}
					if got := r.URL.Query().Get("status"); got != "active" {
						t.Errorf("status = %q", got)
					}
				}
				if tc.array {
					_, _ = w.Write([]byte(`{"` + tc.wantKey + `":[{"id":1}],"count":1,"total":1,"nextCursor":"cur"}`))
				} else if tc.action == "torii.get_organization" {
					_, _ = w.Write([]byte(`{"org":{"id":1}}`))
				} else {
					_, _ = w.Write([]byte(`{"` + tc.wantKey + `":{"id":1}}`))
				}
			})
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Credentials: toriiTestCredentials, Input: tc.input,
			})
			if err != nil {
				t.Fatalf("Execute: %v", err)
			}
			record, ok := out.(map[string]any)
			if !ok {
				t.Fatalf("output = %T, want object", out)
			}
			if _, ok := record[tc.wantKey]; !ok {
				t.Errorf("missing %q in %v", tc.wantKey, record)
			}
		})
	}
}

func TestToriiValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newToriiTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"message":"torii-secret rejected"}`))
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "torii.get_organization", Credentials: "bad"})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "torii.get_app", Credentials: toriiTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "torii.get_organization", Credentials: toriiTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrProviderRequest.Code)
	if !strings.Contains(err.Error(), "[REDACTED]") || strings.Contains(err.Error(), "torii-secret") {
		t.Fatalf("secret leaked: %v", err)
	}

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "torii.unknown", Credentials: toriiTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)
}
