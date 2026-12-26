package productivity

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

func TestKustomerExecutor(t *testing.T) {
	t.Parallel()

	type recorded struct {
		method, path, query, authorization, body string
	}
	var last recorded
	server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		last = recorded{r.Method, r.URL.Path, r.URL.RawQuery, r.Header.Get("Authorization"), string(raw)}
		w.Header().Set("content-type", "application/json")
		_, _ = io.WriteString(w, `{"data":{"id":"c1","type":"customer"},"included":[]}`)
	})
	executor := NewKustomerExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	credentials := `{"apiKey":"kus-secret"}`

	for _, tc := range []struct {
		action, method, path, query, bodyField string
		input                                  map[string]any
	}{
		{"kustomer.list_customers", http.MethodGet, "/customers", "page=1&pageSize=10", "", map[string]any{"page": float64(1), "pageSize": float64(10)}},
		{"kustomer.get_customer", http.MethodGet, "/customers/c1", "include=orders", "", map[string]any{"id": "c1", "include": "orders"}},
		{"kustomer.get_customer_by_email", http.MethodGet, "/customers/email=a@example.com", "", "", map[string]any{"email": "a@example.com"}},
		{"kustomer.get_customer_by_external_id", http.MethodGet, "/customers/externalId=ext1", "", "", map[string]any{"externalId": "ext1"}},
		{"kustomer.get_customer_by_phone", http.MethodGet, "/customers/phone=13800000000", "", "", map[string]any{"phone": "13800000000"}},
		{"kustomer.search_customers", http.MethodPost, "/customers/search", "pageSize=5", "query", map[string]any{"pageSize": float64(5), "query": map[string]any{"query": "acme"}}},
		{"kustomer.create_customer", http.MethodPost, "/customers", "", "name", map[string]any{"customer": map[string]any{"name": "Acme"}}},
		{"kustomer.update_customer", http.MethodPut, "/customers/c1", "replace=true", "name", map[string]any{"id": "c1", "replace": true, "customer": map[string]any{"name": "Acme"}}},
	} {
		last = recorded{}
		out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: tc.action, Credentials: credentials, Input: tc.input,
		})
		if err != nil {
			t.Fatalf("%s: %v", tc.action, err)
		}
		if last.method != tc.method || last.path != tc.path || last.query != tc.query || last.authorization != "Bearer kus-secret" {
			t.Fatalf("%s request = %#v", tc.action, last)
		}
		if tc.bodyField != "" {
			var body map[string]any
			_ = json.Unmarshal([]byte(last.body), &body)
			if body[tc.bodyField] == nil {
				t.Fatalf("%s body = %s", tc.action, last.body)
			}
		}
		if out.(map[string]any)["data"] == nil {
			t.Fatalf("%s out = %#v", tc.action, out)
		}
	}

	for _, tc := range []struct {
		action string
		input  map[string]any
	}{
		{"kustomer.get_customer", nil},
		{"kustomer.get_customer_by_email", nil},
		{"kustomer.get_customer_by_external_id", nil},
		{"kustomer.get_customer_by_phone", nil},
		{"kustomer.search_customers", nil},
		{"kustomer.create_customer", nil},
		{"kustomer.update_customer", map[string]any{"id": "c1"}},
	} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: tc.action, Credentials: credentials, Input: tc.input,
		})
		providertest.AssertRuntimeCode(t, err, "invalid_input")
	}

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "kustomer.list_customers"})
	providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "kustomer.unknown", Credentials: credentials,
	})
	providertest.AssertRuntimeCode(t, err, "action_not_found")

	errorServer := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = io.WriteString(w, `{"message":"bad kus-secret"}`)
	})
	executor.client, executor.baseURL = errorServer.Client(), errorServer.URL
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "kustomer.list_customers", Credentials: credentials,
	})
	if err == nil || strings.Contains(err.Error(), "kus-secret") {
		t.Fatalf("expected redacted error, got %v", err)
	}
}
