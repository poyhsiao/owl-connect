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

const plisioTestCredentials = `{"apiKey":"plisio-secret"}`

func newPlisioTestExecutor(t *testing.T, handler http.HandlerFunc) *plisioExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewPlisioExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestPlisioActions(t *testing.T) {
	t.Parallel()

	cases := []struct {
		action string
		input  map[string]any
		path   string
		key    string
		output string
	}{
		{"plisio.create_invoice", map[string]any{"order_name": "Order", "order_number": 42, "amount": float64(10)}, "/api/v1/invoices/new", "api_key=plisio-secret", `{"status":"success","data":{"txn_id":"inv1","invoice_url":"https://plisio.net/invoice/inv1"}}`},
		{"plisio.list_operations", map[string]any{"page": float64(2), "type": "cash_in"}, "/api/v1/operations", "api_key=plisio-secret&page=2&type=cash_in", `{"status":"success","data":{"operations":[{"id":"op1"}],"_meta":{"currentPage":2},"_links":{"self":{"href":"https://example.com"}}}}`},
		{"plisio.get_operation", map[string]any{"id": "op1"}, "/api/v1/operations/op1", "api_key=plisio-secret", `{"status":"success","data":{"id":"op1"}}`},
		{"plisio.get_balance", map[string]any{"psys_cid": "BTC"}, "/api/v1/balances/BTC", "api_key=plisio-secret", `{"status":"success","data":{"currency":"BTC","balance":"1.5"}}`},
	}

	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			var path, query string
			executor := newPlisioTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				path, query = r.URL.Path, r.URL.RawQuery
				_, _ = io.WriteString(w, tc.output)
			})
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Input: tc.input, Credentials: plisioTestCredentials,
			})
			if err != nil {
				t.Fatalf("execute: %v", err)
			}
			if path != tc.path || !strings.Contains(query, tc.key) || out == nil {
				t.Fatalf("path=%q query=%q out=%#v", path, query, out)
			}
		})
	}
}

func TestPlisioValidationAndErrors(t *testing.T) {
	t.Parallel()
	executor := newPlisioTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = io.WriteString(w, `{"status":"error","message":"plisio-secret rejected"}`)
	})

	for _, tc := range []struct {
		action string
		input  map[string]any
	}{
		{"plisio.create_invoice", map[string]any{"order_name": "Order"}},
		{"plisio.get_operation", map[string]any{}},
		{"plisio.get_balance", map[string]any{}},
		{"plisio.list_operations", map[string]any{"type": "unknown"}},
	} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: tc.action, Input: tc.input, Credentials: plisioTestCredentials,
		})
		providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)
	}
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "plisio.unknown", Credentials: plisioTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)

	for _, credentials := range []string{"", "bad", `{}`, `{"apiKey":" "}`} {
		_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "plisio.get_balance", Input: map[string]any{"psys_cid": "BTC"}, Credentials: credentials,
		})
		providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)
	}

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "plisio.get_balance", Input: map[string]any{"psys_cid": "BTC"}, Credentials: plisioTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, "provider_error")
	if !strings.Contains(err.Error(), "[REDACTED]") || strings.Contains(err.Error(), "plisio-secret") {
		t.Fatalf("secret leaked: %v", err)
	}

	limited := newPlisioTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = io.WriteString(w, `{"status":"error","message":"rate limited"}`)
	})
	_, err = limited.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "plisio.get_balance", Input: map[string]any{"psys_cid": "BTC"}, Credentials: plisioTestCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)
}
