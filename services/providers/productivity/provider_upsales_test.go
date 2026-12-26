package productivity

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const upsalesTestCredentials = `{"apiKey":"upsales-secret"}`

func newUpsalesTestExecutor(t *testing.T, handler http.HandlerFunc) *upsalesExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewUpsalesExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestUpsalesActions(t *testing.T) {
	t.Parallel()

	cases := []struct {
		action, method, path, wantKey, response string
		input                                   map[string]any
	}{
		{action: "upsales.get_current_user", method: http.MethodGet, path: "/self", wantKey: "user", response: `{"data":{"id":7}}`},
		{action: "upsales.list_users", method: http.MethodGet, path: "/users", wantKey: "users", response: `{"data":[{"id":7}]}`,
			input: map[string]any{"limit": 10, "filters": map[string]any{"name": "Ada"}}},
		{action: "upsales.get_user", method: http.MethodGet, path: "/master/users/7", wantKey: "user", response: `{"data":{"id":7}}`,
			input: map[string]any{"id": 7}},
		{action: "upsales.list_companies", method: http.MethodGet, path: "/accounts/", wantKey: "companies", response: `{"data":[{"id":1}]}`},
		{action: "upsales.get_company", method: http.MethodGet, path: "/accounts/3", wantKey: "company", response: `{"data":{"id":3}}`,
			input: map[string]any{"id": 3}},
		{action: "upsales.create_company", method: http.MethodPost, path: "/accounts/", wantKey: "company", response: `{"data":{"id":4}}`,
			input: map[string]any{"company": map[string]any{"name": "Acme"}}},
		{action: "upsales.update_company", method: http.MethodPut, path: "/accounts/3/", wantKey: "company", response: `{"data":{"id":3}}`,
			input: map[string]any{"id": 3, "company": map[string]any{"name": "Acme"}}},
		{action: "upsales.delete_company", method: http.MethodDelete, path: "/accounts/3/", wantKey: "success", response: `{"data":null}`,
			input: map[string]any{"id": 3}},
		{action: "upsales.list_contacts", method: http.MethodGet, path: "/contacts/", wantKey: "contacts", response: `{"data":[{"id":9}]}`},
		{action: "upsales.get_contact", method: http.MethodGet, path: "/contacts/9", wantKey: "contact", response: `{"data":{"id":9}}`,
			input: map[string]any{"id": 9}},
		{action: "upsales.create_contact", method: http.MethodPost, path: "/contacts/", wantKey: "contact", response: `{"data":{"id":10}}`,
			input: map[string]any{"contact": map[string]any{"firstName": "Ada"}, "usingFirstnameLastname": true}},
		{action: "upsales.update_contact", method: http.MethodPut, path: "/contacts/9", wantKey: "contact", response: `{"data":{"id":9}}`,
			input: map[string]any{"id": 9, "contact": map[string]any{"firstName": "Ada"}}},
		{action: "upsales.delete_contact", method: http.MethodDelete, path: "/contacts/9", wantKey: "success", response: `{"data":null}`,
			input: map[string]any{"id": 9}},
	}

	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			t.Parallel()
			executor := newUpsalesTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method != tc.method || r.URL.Path != tc.path {
					t.Errorf("request = %s %s, want %s %s", r.Method, r.URL.Path, tc.method, tc.path)
				}
				if got := r.URL.Query().Get("token"); got != "upsales-secret" {
					t.Errorf("token = %q", got)
				}
				_, _ = w.Write([]byte(tc.response))
			})
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Credentials: upsalesTestCredentials, Input: tc.input,
			})
			if err != nil {
				t.Fatalf("Execute: %v", err)
			}
			result, ok := out.(map[string]any)
			if !ok {
				t.Fatalf("output = %T, want object", out)
			}
			if _, ok := result[tc.wantKey]; !ok {
				t.Fatalf("missing %q in %#v", tc.wantKey, result)
			}
		})
	}
}

func TestUpsalesValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newUpsalesTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusBadRequest)
		_, _ = w.Write([]byte(`{"message":"invalid upsales-secret"}`))
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "upsales.get_current_user", Credentials: `bad`})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "upsales.get_company", Credentials: upsalesTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "upsales.list_users", Credentials: upsalesTestCredentials,
		Input: map[string]any{"filters": map[string]any{"token": "override"}}})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "upsales.unknown", Credentials: upsalesTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "upsales.get_current_user", Credentials: upsalesTestCredentials})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadRequest)
	if strings.Contains(err.Error(), "upsales-secret") || !strings.Contains(err.Error(), "[REDACTED]") {
		t.Fatalf("secret leaked: %v", err)
	}

	limited := newUpsalesTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"message":"slow down"}`))
	})
	_, err = limited.Execute(context.Background(), contract.ExecuteRequest{ActionID: "upsales.get_current_user", Credentials: upsalesTestCredentials})
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)
}
