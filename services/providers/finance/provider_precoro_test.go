package finance

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const precoroTestCredentials = `{"apiKey":"precoro-secret","email":"user@example.com","region":"com"}`

func newPrecoroTestExecutor(t *testing.T, handler http.HandlerFunc) *precoroExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewPrecoroExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestPrecoroActions(t *testing.T) {
	t.Parallel()

	cases := []struct {
		action string
		input  map[string]any
		path   string
		query  string
	}{
		{"precoro.list_purchase_orders", map[string]any{"per_page": float64(10), "statuses": []any{"approved"}, "logicTypes": []any{"AND"}}, "/purchaseorders", "logicType%5B%5D=AND&per_page=10&status%5B%5D=approved"},
		{"precoro.get_purchase_order", map[string]any{"idn": "PO-1"}, "/purchaseorders/PO-1", ""},
		{"precoro.list_suppliers", map[string]any{"externalIds": []any{"e1"}}, "/suppliers", "external_id%5B%5D=e1"},
		{"precoro.get_supplier", map[string]any{"id": float64(3)}, "/suppliers/3", ""},
		{"precoro.list_items", map[string]any{"modifiedSince": "2026-01-01"}, "/items", "modifiedSince=2026-01-01"},
		{"precoro.get_item", map[string]any{"id": float64(7)}, "/items/7", ""},
		{"precoro.list_users", map[string]any{}, "/users", ""},
		{"precoro.list_warehouses", map[string]any{}, "/warehouses", ""},
	}

	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			var path, query, token, email string
			executor := newPrecoroTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				path, query, token, email = r.URL.Path, r.URL.RawQuery, r.Header.Get("x-auth-token"), r.Header.Get("email")
				_, _ = io.WriteString(w, `{"data":[{"id":1}],"meta":{"pagination":{"page":1}}}`)
			})
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Input: tc.input, Credentials: precoroTestCredentials,
			})
			if err != nil {
				t.Fatalf("execute: %v", err)
			}
			if path != tc.path || query != tc.query || token != "precoro-secret" || email != "user@example.com" || out == nil {
				t.Fatalf("%s?%s token=%q email=%q out=%#v", path, query, token, email, out)
			}
		})
	}
}

func TestPrecoroValidationAndErrors(t *testing.T) {
	t.Parallel()
	executor := newPrecoroTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = io.WriteString(w, `{"message":"precoro-secret rejected"}`)
	})

	for _, tc := range []struct {
		action string
		input  map[string]any
	}{
		{"precoro.get_purchase_order", map[string]any{}},
		{"precoro.get_supplier", map[string]any{}},
		{"precoro.get_item", map[string]any{}},
	} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: tc.action, Input: tc.input, Credentials: precoroTestCredentials,
		})
		providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)
	}
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "precoro.unknown", Credentials: precoroTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)

	for _, credentials := range []string{"", "bad", `{}`, `{"apiKey":"precoro-secret"}`, `{"apiKey":"precoro-secret","email":" "}`} {
		_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "precoro.list_users", Credentials: credentials,
		})
		providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)
	}
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "precoro.list_users", Credentials: precoroTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, "provider_error")
	if !strings.Contains(err.Error(), "[REDACTED]") || strings.Contains(err.Error(), "precoro-secret") {
		t.Fatalf("secret leaked: %v", err)
	}

	limited := newPrecoroTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = io.WriteString(w, `{"message":"slow down"}`)
	})
	_, err = limited.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "precoro.list_users", Credentials: precoroTestCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)
}
