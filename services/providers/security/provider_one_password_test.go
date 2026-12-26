package security

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const onePasswordTestCredentials = `{"apiKey":"onepassword-secret","baseUrl":"https://93.184.216.34"}`

func newOnePasswordTestExecutor(t *testing.T, handler http.HandlerFunc) *onePasswordExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewOnePasswordExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestOnePasswordActions(t *testing.T) {
	t.Parallel()

	cases := []struct {
		action string
		input  map[string]any
		path   string
		query  string
		body   string
	}{
		{"one_password.get_health", nil, "/health", "", `{"status":"ok"}`},
		{"one_password.list_vaults", map[string]any{"filter": "team"}, "/v1/vaults", "filter=team", `[{"id":"v1","name":"Team"}]`},
		{"one_password.get_vault", map[string]any{"vaultId": "v1"}, "/v1/vaults/v1", "", `{"id":"v1"}`},
		{"one_password.list_items", map[string]any{"vaultId": "v1", "filter": "login"}, "/v1/vaults/v1/items", "filter=login", `[{"id":"i1"}]`},
		{"one_password.get_item", map[string]any{"vaultId": "v1", "itemId": "i1"}, "/v1/vaults/v1/items/i1", "", `{"id":"i1"}`},
		{"one_password.list_activity", map[string]any{"limit": 10, "offset": 2}, "/v1/activity", "limit=10&offset=2", `[{"id":"a1"}]`},
	}

	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			called := false
			executor := newOnePasswordTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				called = true
				if r.Method != http.MethodGet || r.URL.Path != tc.path || r.URL.RawQuery != tc.query {
					t.Errorf("got %s %s?%s, want GET %s?%s", r.Method, r.URL.Path, r.URL.RawQuery, tc.path, tc.query)
				}
				if r.Header.Get("authorization") != "Bearer onepassword-secret" {
					t.Errorf("authorization = %q", r.Header.Get("authorization"))
				}
				w.Header().Set("Content-Type", "application/json")
				_, _ = w.Write([]byte(tc.body))
			})
			result, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID:    tc.action,
				Credentials: onePasswordTestCredentials,
				Input:       tc.input,
			})
			if err != nil {
				t.Fatalf("Execute: %v", err)
			}
			if !called {
				t.Fatal("upstream was not called")
			}
			key := strings.TrimPrefix(tc.action, "one_password.")
			if result.(map[string]any)[key] == nil {
				t.Fatalf("result = %#v, missing %s", result, key)
			}
		})
	}
}

func TestOnePasswordValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newOnePasswordTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"message":"onepassword-secret denied"}`))
	})

	for _, tc := range []struct {
		action string
		input  map[string]any
	}{
		{"one_password.get_vault", nil},
		{"one_password.get_item", map[string]any{"vaultId": "v1"}},
		{"one_password.list_items", nil},
		{"one_password.list_activity", map[string]any{"limit": 0}},
		{"one_password.unknown", nil},
	} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID:    tc.action,
			Credentials: onePasswordTestCredentials,
			Input:       tc.input,
		})
		if tc.action == "one_password.unknown" {
			providertest.RequireRuntimeStatus(t, err, contract.ErrActionNotFound.Code, http.StatusNotFound)
			continue
		}
		providertest.RequireRuntimeStatus(t, err, contract.ErrInvalidInput.Code, http.StatusUnprocessableEntity)
	}

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "one_password.get_health",
		Credentials: `{}`,
	})
	providertest.RequireRuntimeStatus(t, err, contract.ErrCredentialInvalid.Code, http.StatusUnprocessableEntity)

	direct := NewOnePasswordExecutor()
	direct.client = executor.client
	_, err = direct.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "one_password.get_health",
		Credentials: `{"apiKey":"onepassword-secret","baseUrl":"http://127.0.0.1"}`,
	})
	providertest.RequireRuntimeStatus(t, err, contract.ErrInvalidInput.Code, http.StatusUnprocessableEntity)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "one_password.get_health",
		Credentials: onePasswordTestCredentials,
	})
	if err == nil || strings.Contains(err.Error(), "onepassword-secret") {
		t.Fatalf("expected redacted upstream error, got %v", err)
	}
	providertest.AssertRuntimeCode(t, err, "provider_error")
}
