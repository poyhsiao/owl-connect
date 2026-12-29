package productivity

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const productlaneTestCredentials = `{"apiKey":"lane-secret"}`

func newProductlaneTestExecutor(t *testing.T, handler http.HandlerFunc) *productlaneExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewProductlaneExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestProductlaneActions(t *testing.T) {
	t.Parallel()

	cases := []struct {
		action string
		input  map[string]any
		method string
		path   string
		query  string
	}{
		{"productlane.get_authenticated_identity", map[string]any{}, http.MethodGet, "/me", ""},
		{"productlane.list_companies", map[string]any{"limit": 10, "name_contains": "acme"}, http.MethodGet, "/companies", "limit=10&name_contains=acme"},
		{"productlane.create_company", map[string]any{"name": "Acme"}, http.MethodPost, "/companies", ""},
		{"productlane.get_company", map[string]any{"id": "c/1"}, http.MethodGet, "/companies/c%2F1", ""},
		{"productlane.update_company", map[string]any{"id": "c1", "name": "New"}, http.MethodPatch, "/companies/c1", ""},
		{"productlane.delete_company", map[string]any{"id": "c1"}, http.MethodDelete, "/companies/c1", ""},
		{"productlane.list_contacts", map[string]any{"email": "a@example.com"}, http.MethodGet, "/contacts", "email=a%40example.com"},
		{"productlane.create_contact", map[string]any{"email": "a@example.com"}, http.MethodPost, "/contacts", ""},
		{"productlane.get_contact", map[string]any{"id": "ct1"}, http.MethodGet, "/contacts/ct1", ""},
		{"productlane.update_contact", map[string]any{"id": "ct1", "name": "Ada"}, http.MethodPatch, "/contacts/ct1", ""},
		{"productlane.delete_contact", map[string]any{"id": "ct1"}, http.MethodDelete, "/contacts/ct1", ""},
	}
	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			called := false
			executor := newProductlaneTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				called = true
				if r.Method != tc.method || r.URL.EscapedPath() != tc.path || r.URL.RawQuery != tc.query || r.Header.Get("Authorization") != "Bearer lane-secret" {
					t.Errorf("%s %s?%s auth=%q, want %s %s?%s", r.Method, r.URL.EscapedPath(), r.URL.RawQuery, r.Header.Get("Authorization"), tc.method, tc.path, tc.query)
				}
				w.Header().Set("Content-Type", "application/json")
				_, _ = w.Write([]byte(`{"id":"x"}`))
			})
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Input: tc.input, Credentials: productlaneTestCredentials,
			})
			if err != nil || !called || out == nil {
				t.Fatalf("Execute: out=%v err=%v called=%v", out, err, called)
			}
		})
	}
}

func TestProductlaneValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newProductlaneTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"message":"lane-secret rejected"}`))
	})
	for _, tc := range []struct {
		action string
		input  map[string]any
	}{
		{"productlane.create_company", map[string]any{}},
		{"productlane.create_contact", map[string]any{}},
		{"productlane.get_company", map[string]any{}},
		{"productlane.create_contact", map[string]any{"email": "a@example.com", "company_id": "c1", "company_name": "Acme"}},
	} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: tc.action, Input: tc.input, Credentials: productlaneTestCredentials,
		})
		providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)
	}
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "productlane.get_authenticated_identity", Credentials: `bad`,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "productlane.get_authenticated_identity", Credentials: productlaneTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, "provider_error")
	if !strings.Contains(err.Error(), "[REDACTED]") || strings.Contains(err.Error(), "lane-secret") {
		t.Fatalf("secret leaked: %v", err)
	}
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "productlane.unknown", Credentials: productlaneTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)
	limited := newProductlaneTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"message":"slow down"}`))
	})
	_, err = limited.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "productlane.get_authenticated_identity", Credentials: productlaneTestCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)
}
