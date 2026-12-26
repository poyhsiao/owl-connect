package marketing

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const simlaTestCredentials = `{"apiKey":"simla-secret","apiBaseUrl":"https://demo.simla.com/api/v5/"}`

func newSimlaTestExecutor(t *testing.T, handler http.HandlerFunc) *simlaExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	return &simlaExecutor{client: server.Client(), baseURL: server.URL}
}

func TestSimlaCredentialNormalization(t *testing.T) {
	t.Parallel()
	cred, secret, err := simlaResolveCredential(simlaTestCredentials)
	if err != nil {
		t.Fatalf("resolve: %v", err)
	}
	if secret != "simla-secret" || cred.baseURL != "https://demo.simla.com" {
		t.Fatalf("credential = %#v", cred)
	}
	for _, credentials := range []string{"", "not-json", `{"apiKey":"k"}`, `{"apiKey":"k","apiBaseUrl":"http://demo.simla.com"}`} {
		if _, _, err := simlaResolveCredential(credentials); err == nil {
			t.Fatalf("expected credential error for %s", credentials)
		}
	}
}

func TestSimlaActions(t *testing.T) {
	t.Parallel()
	var gotMethod, gotPath, gotKey, gotQuery, gotBody, gotContentType string
	executor := newSimlaTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		gotMethod, gotPath, gotKey, gotQuery, gotContentType = r.Method, r.URL.Path, r.Header.Get("X-API-KEY"), r.URL.RawQuery, r.Header.Get("Content-Type")
		raw, _ := io.ReadAll(r.Body)
		gotBody = string(raw)
		_, _ = w.Write([]byte(`{"success":true,"id":42,"orders":[{"id":1}],"customers":[{"id":2}],"order":{"id":1},"customer":{"id":2},"pagination":{"page":1}}`))
	})

	for _, tc := range []struct {
		action, method, path string
		input                map[string]any
	}{
		{"simla.list_orders", http.MethodGet, "/api/v5/orders", map[string]any{"limit": float64(10), "filter": map[string]any{"status": "new"}}},
		{"simla.list_customers", http.MethodGet, "/api/v5/customers", nil},
		{"simla.get_order", http.MethodGet, "/api/v5/orders/o1", map[string]any{"id": "o1", "by": "externalId"}},
		{"simla.get_customer", http.MethodGet, "/api/v5/customers/c1", map[string]any{"id": "c1"}},
		{"simla.get_order_statuses", http.MethodGet, "/api/v5/orders/statuses", map[string]any{"ids": []any{"1", "2"}}},
		{"simla.create_order", http.MethodPost, "/api/v5/orders/create", map[string]any{"order": map[string]any{"number": "1"}, "site": "main"}},
		{"simla.create_customer", http.MethodPost, "/api/v5/customers/create", map[string]any{"customer": map[string]any{"email": "a@example.com"}}},
		{"simla.edit_order", http.MethodPost, "/api/v5/orders/o1/edit", map[string]any{"id": "o1", "order": map[string]any{"status": "done"}}},
		{"simla.edit_customer", http.MethodPost, "/api/v5/customers/c1/edit", map[string]any{"id": "c1", "customer": map[string]any{"name": "A"}}},
	} {
		out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: tc.action, Input: tc.input, Credentials: simlaTestCredentials,
		})
		if err != nil {
			t.Fatalf("%s: %v", tc.action, err)
		}
		if gotMethod != tc.method || gotPath != tc.path || gotKey != "simla-secret" {
			t.Fatalf("%s got %s %s key=%s", tc.action, gotMethod, gotPath, gotKey)
		}
		if _, ok := out.(map[string]any)["raw"]; !ok {
			t.Fatalf("%s out=%#v", tc.action, out)
		}
		if tc.action == "simla.list_orders" && !strings.Contains(gotQuery, "filter%5Bstatus%5D=new") {
			t.Fatalf("query = %s", gotQuery)
		}
		if tc.action == "simla.create_order" && (!strings.Contains(gotContentType, "application/x-www-form-urlencoded") || !strings.Contains(gotBody, "order=")) {
			t.Fatalf("content-type=%s body=%s", gotContentType, gotBody)
		}
	}
}

func TestSimlaValidationAndErrors(t *testing.T) {
	t.Parallel()
	executor := newSimlaTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"errorMsg":"bad key simla-secret"}`))
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "simla.get_order_statuses", Credentials: simlaTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, "invalid_input")
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "simla.get_order", Credentials: simlaTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, "invalid_input")
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "simla.list_orders", Credentials: simlaTestCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
	if strings.Contains(err.Error(), "simla-secret") || !strings.Contains(err.Error(), "[REDACTED]") {
		t.Fatalf("secret leaked: %v", err)
	}
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "simla.unknown", Credentials: simlaTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, "action_not_found")
}
