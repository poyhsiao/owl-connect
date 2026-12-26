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

const metronomeTestCredentials = `{"apiKey":"metro-secret"}`

func TestMetronomeExecutorActions(t *testing.T) {
	t.Parallel()

	var lastRequest *http.Request
	status := http.StatusOK
	body := `{}`
	server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		lastRequest = r
		_, _ = io.ReadAll(r.Body)
		w.WriteHeader(status)
		_, _ = io.WriteString(w, body)
	})

	executor := NewMetronomeExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	execute := func(action string, creds string, input map[string]any) (any, error) {
		t.Helper()

		return executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID:    action,
			Input:       input,
			Credentials: creds,
		})
	}

	status, body = http.StatusOK, `{"data":[{"id":"c1","name":"Acme"}],"next_page":"np1"}`
	out, err := execute("metronome.list_customers", metronomeTestCredentials, map[string]any{"limit": 5})
	if err != nil {
		t.Fatalf("list_customers: %v", err)
	}
	if lastRequest.URL.Path != "/v1/customers" || lastRequest.URL.Query().Get("limit") != "5" || lastRequest.Header.Get("Authorization") != "Bearer metro-secret" {
		t.Fatalf("list_customers = %s %s %s", lastRequest.Method, lastRequest.URL.Path, lastRequest.URL.RawQuery)
	}
	result, _ := out.(map[string]any)
	if result["nextPage"] != "np1" || len(result["customers"].([]any)) != 1 {
		t.Fatalf("list_customers = %#v", result)
	}

	status, body = http.StatusOK, `{"data":{"id":"c1","name":"Acme"}}`
	out, err = execute("metronome.get_customer", metronomeTestCredentials, map[string]any{"customerId": "c1"})
	if err != nil {
		t.Fatalf("get_customer: %v", err)
	}
	if lastRequest.URL.Path != "/v1/customers/c1" {
		t.Fatalf("get_customer path = %s", lastRequest.URL.Path)
	}
	if out.(map[string]any)["customer"].(map[string]any)["name"] != "Acme" {
		t.Fatalf("get_customer = %#v", out)
	}

	status, body = http.StatusOK, `{"data":[{"id":"m1","name":"API calls"}],"next_page":null}`
	out, err = execute("metronome.list_billable_metrics", metronomeTestCredentials, map[string]any{"includeArchived": false})
	if err != nil {
		t.Fatalf("list_billable_metrics: %v", err)
	}
	if lastRequest.URL.Path != "/v1/billable-metrics" {
		t.Fatalf("list_billable_metrics path = %s", lastRequest.URL.Path)
	}
	if len(out.(map[string]any)["billableMetrics"].([]any)) != 1 {
		t.Fatalf("list_billable_metrics = %#v", out)
	}

	status, body = http.StatusOK, `{"data":[{"id":"i1","status":"DRAFT"}],"next_page":null}`
	out, err = execute("metronome.list_invoices", metronomeTestCredentials, map[string]any{"customerId": "c1", "status": "DRAFT"})
	if err != nil {
		t.Fatalf("list_invoices: %v", err)
	}
	if lastRequest.URL.Path != "/v1/customers/c1/invoices" || lastRequest.URL.Query().Get("status") != "DRAFT" {
		t.Fatalf("list_invoices = %s %s", lastRequest.URL.Path, lastRequest.URL.RawQuery)
	}
	if len(out.(map[string]any)["invoices"].([]any)) != 1 {
		t.Fatalf("list_invoices = %#v", out)
	}

	status, body = http.StatusOK, `{"data":{"id":"i1","status":"DRAFT"}}`
	out, err = execute("metronome.get_invoice", metronomeTestCredentials, map[string]any{"customerId": "c1", "invoiceId": "i1"})
	if err != nil {
		t.Fatalf("get_invoice: %v", err)
	}
	if lastRequest.URL.Path != "/v1/customers/c1/invoices/i1" {
		t.Fatalf("get_invoice path = %s", lastRequest.URL.Path)
	}
	if out.(map[string]any)["invoice"].(map[string]any)["id"] != "i1" {
		t.Fatalf("get_invoice = %#v", out)
	}

	status, body = http.StatusUnauthorized, `{"message":"bad token metro-secret"}`
	_, err = execute("metronome.list_customers", metronomeTestCredentials, nil)
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
	if strings.Contains(err.Error(), "metro-secret") {
		t.Fatalf("secret leaked: %v", err)
	}
	status, body = http.StatusTooManyRequests, `{"message":"slow"}`
	_, err = execute("metronome.list_customers", metronomeTestCredentials, nil)
	providertest.AssertRuntimeCode(t, err, "rate_limited")
	_, err = execute("metronome.list_customers", `{}`, nil)
	providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
	_, err = execute("metronome.get_customer", metronomeTestCredentials, nil)
	providertest.AssertRuntimeCode(t, err, "invalid_input")
	_, err = execute("metronome.get_invoice", metronomeTestCredentials, map[string]any{"customerId": "c1"})
	providertest.AssertRuntimeCode(t, err, "invalid_input")
}
