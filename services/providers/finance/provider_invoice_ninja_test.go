package finance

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

func TestInvoiceNinjaExecutorActions(t *testing.T) {
	t.Parallel()
	var calls []string
	var token string
	var lastBody map[string]any
	executor := NewInvoiceNinjaExecutor()
	server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		calls = append(calls, r.Method+" "+r.URL.Path+"?"+r.URL.RawQuery)
		token = r.Header.Get("X-API-TOKEN")
		if r.Body != nil {
			lastBody = nil
			_ = json.NewDecoder(r.Body).Decode(&lastBody)
		}
		if r.Method == http.MethodGet && (r.URL.Path == "/api/v1/clients" || r.URL.Path == "/api/v1/invoices" || r.URL.Path == "/api/v1/payments") {
			_, _ = io.WriteString(w, `{"data":[{"id":"1"}],"meta":{"pagination":{"total":1,"count":1,"per_page":1,"current_page":1}}}`)
			return
		}
		_, _ = io.WriteString(w, `{"data":{"id":"1"}}`)
	})
	executor.client = server.Client()
	executor.baseURL = server.URL + "/api/v1"

	creds := `{"apiKey":"secret","instanceUrl":"https://invoicing.example.com"}`
	for _, test := range []struct {
		action string
		input  map[string]any
	}{
		{"invoice_ninja.list_clients", map[string]any{"page": float64(1)}},
		{"invoice_ninja.get_client", map[string]any{"clientId": "c1"}},
		{"invoice_ninja.create_client", map[string]any{"name": "Acme", "contacts": []any{map[string]any{"firstName": "Jane"}}}},
		{"invoice_ninja.update_client", map[string]any{"clientId": "c1", "contacts": []any{}}},
		{"invoice_ninja.list_invoices", map[string]any{"clientId": "c1"}},
		{"invoice_ninja.get_invoice", map[string]any{"invoiceId": "i1"}},
		{"invoice_ninja.create_invoice", map[string]any{"clientId": "c1", "lineItems": []any{map[string]any{"quantity": float64(2)}}}},
		{"invoice_ninja.update_invoice", map[string]any{"invoiceId": "i1", "paid": true}},
		{"invoice_ninja.list_payments", map[string]any{}},
		{"invoice_ninja.get_payment", map[string]any{"paymentId": "p1"}},
		{"invoice_ninja.create_payment", map[string]any{"clientId": "c1", "amount": float64(10)}},
	} {
		if _, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: test.action, Input: test.input, Credentials: creds,
		}); err != nil {
			t.Fatalf("%s: %v", test.action, err)
		}
	}
	if token != "secret" || len(calls) != 11 || !strings.Contains(calls[0], "page=1") {
		t.Fatalf("calls=%#v token=%q", calls, token)
	}
	if lastBody["amount"] != float64(10) {
		t.Fatalf("body = %#v", lastBody)
	}
}

func TestInvoiceNinjaExecutorValidationAndCredentialErrors(t *testing.T) {
	t.Parallel()
	executor := NewInvoiceNinjaExecutor()
	executor.client = providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected upstream call")
	}).Client()

	for _, credentials := range []string{
		"", "not-json", `{}`,
		`{"apiKey":"secret","instanceUrl":"http://invoicing.example.com"}`,
		`{"apiKey":"secret","instanceUrl":"https://invoicing.example.com/other"}`,
		`{"apiKey":"secret","instanceUrl":"https://user:pass@invoicing.example.com"}`,
	} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "invoice_ninja.list_clients", Credentials: credentials,
		})
		providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
	}
	creds := `{"apiKey":"secret"}`
	for _, test := range []struct {
		action string
		input  map[string]any
	}{
		{"invoice_ninja.get_client", map[string]any{}},
		{"invoice_ninja.update_invoice", map[string]any{"invoiceId": "i1"}},
		{"invoice_ninja.unknown", map[string]any{}},
	} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: test.action, Input: test.input, Credentials: creds,
		})
		if strings.HasSuffix(test.action, "unknown") {
			providertest.AssertRuntimeCode(t, err, "action_not_found")
		} else {
			providertest.AssertRuntimeCode(t, err, "invalid_input")
		}
	}
}

func TestInvoiceNinjaExecutorUpstreamErrorRedactsSecret(t *testing.T) {
	t.Parallel()
	executor := NewInvoiceNinjaExecutor()
	server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = io.WriteString(w, `{"message":"invalid token secret"}`)
	})
	executor.client = server.Client()
	executor.baseURL = server.URL + "/api/v1"

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "invoice_ninja.list_clients", Credentials: `{"apiKey":"secret"}`,
	})
	providertest.AssertRuntimeCode(t, err, "provider_error")
	if strings.Contains(err.Error(), "secret") {
		t.Fatalf("secret leaked: %v", err)
	}
}
