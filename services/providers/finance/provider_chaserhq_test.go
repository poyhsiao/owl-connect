package finance

import (
	"context"
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const chaserhqTestCredentials = `{"apiKey":"test-key","apiSecret":"test-secret"}`

func chaserhqTestExecutor(t *testing.T, handler http.HandlerFunc) *chaserhqExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewChaserhqExecutor()
	executor.client = server.Client()
	executor.baseURL = server.URL

	return executor
}

func chaserhqExecute(executor *chaserhqExecutor, action string, input map[string]any, credentials string) (any, error) {
	return executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    action,
		Input:       input,
		Credentials: credentials,
	})
}

func TestChaserhqActions(t *testing.T) {
	t.Parallel()
	var lastPath, lastAuth string
	var lastQuery url.Values
	executor := chaserhqTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		lastPath, lastQuery, lastAuth = r.URL.Path, r.URL.Query(), r.Header.Get("authorization")
		switch r.URL.Path {
		case "/status/":
			_, _ = io.WriteString(w, `{"status":"ok"}`)
		case "/v1/organisation":
			_, _ = io.WriteString(w, `{"data":{"id":"org1","name":"Acme"}}`)
		case "/v1/customers":
			_, _ = io.WriteString(w, `{"data":[{"id":"c1"}],"page_number":0,"page_size":10,"total_count":1}`)
		case "/v1/customers/c1":
			_, _ = io.WriteString(w, `{"data":{"id":"c1","name":"Ada"}}`)
		case "/v1/invoices":
			_, _ = io.WriteString(w, `{"data":[{"id":"i1"}],"pageNumber":1,"pageSize":5,"totalCount":1}`)
		case "/v1/invoices/i1":
			_, _ = io.WriteString(w, `{"data":{"id":"i1"}}`)
		case "/v1/invoices/history":
			_, _ = io.WriteString(w, `{"data":[{"id":"h1"}]}`)
		case "/v1/invoices/i1/history":
			_, _ = io.WriteString(w, `{"data":[{"id":"h1"}]}`)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	})

	out, err := chaserhqExecute(executor, "chaserhq.get_status", map[string]any{}, chaserhqTestCredentials)
	if err != nil {
		t.Fatalf("get_status: %v", err)
	}
	if lastPath != "/status/" || !strings.HasPrefix(lastAuth, "Basic ") || out.(map[string]any)["ok"] != true {
		t.Fatalf("path=%s auth=%s out=%#v", lastPath, lastAuth, out)
	}

	out, err = chaserhqExecute(executor, "chaserhq.get_organisation", map[string]any{}, chaserhqTestCredentials)
	if err != nil {
		t.Fatalf("get_organisation: %v", err)
	}
	if out.(map[string]any)["organisation"].(map[string]any)["id"] != "org1" {
		t.Fatalf("out = %#v", out)
	}

	out, err = chaserhqExecute(executor, "chaserhq.list_customers", map[string]any{
		"limit": float64(10),
		"page":  float64(0),
		"filters": map[string]any{
			"status": map[string]any{"eq": "active"},
		},
		"additionalFields": []any{"balance", "notes"},
	}, chaserhqTestCredentials)
	if err != nil {
		t.Fatalf("list_customers: %v", err)
	}
	if lastQuery.Get("limit") != "10" || lastQuery.Get("page") != "0" || lastQuery.Get("filter[status][eq]") != "active" || lastQuery.Get("additional_fields") != "balance,notes" {
		t.Fatalf("query = %v", lastQuery)
	}
	pagination := out.(map[string]any)["pagination"].(map[string]any)
	if pagination["pageNumber"] != float64(0) || pagination["totalCount"] != float64(1) {
		t.Fatalf("pagination = %#v", pagination)
	}

	if _, err := chaserhqExecute(executor, "chaserhq.get_customer", map[string]any{"customerId": "c1", "additionalFields": []any{"balance"}}, chaserhqTestCredentials); err != nil {
		t.Fatalf("get_customer: %v", err)
	}
	if lastPath != "/v1/customers/c1" || lastQuery.Get("additional_fields") != "balance" {
		t.Fatalf("path=%s query=%v", lastPath, lastQuery)
	}

	if _, err := chaserhqExecute(executor, "chaserhq.list_invoices", map[string]any{
		"filters": map[string]any{"amountDue": map[string]any{"gte": float64(5)}},
	}, chaserhqTestCredentials); err != nil {
		t.Fatalf("list_invoices: %v", err)
	}
	if lastQuery.Get("filter[amount_due][gte]") != "5" {
		t.Fatalf("query = %v", lastQuery)
	}
	if _, err := chaserhqExecute(executor, "chaserhq.get_invoice", map[string]any{"invoiceId": "i1"}, chaserhqTestCredentials); err != nil {
		t.Fatalf("get_invoice: %v", err)
	}
	if _, err := chaserhqExecute(executor, "chaserhq.list_invoice_history", map[string]any{}, chaserhqTestCredentials); err != nil {
		t.Fatalf("list_invoice_history: %v", err)
	}
	if _, err := chaserhqExecute(executor, "chaserhq.get_invoice_history", map[string]any{"invoiceId": "i1"}, chaserhqTestCredentials); err != nil {
		t.Fatalf("get_invoice_history: %v", err)
	}
}

func TestChaserhqInputErrors(t *testing.T) {
	t.Parallel()
	executor := chaserhqTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected upstream call")
	})

	for _, test := range []struct {
		action string
		input  map[string]any
	}{
		{"chaserhq.get_customer", map[string]any{}},
		{"chaserhq.get_invoice", map[string]any{"invoiceId": " "}},
		{"chaserhq.get_invoice_history", map[string]any{}},
		{"chaserhq.list_customers", map[string]any{"limit": "ten"}},
	} {
		_, err := chaserhqExecute(executor, test.action, test.input, chaserhqTestCredentials)
		providertest.AssertRuntimeCode(t, err, "invalid_input")
	}

	_, err := chaserhqExecute(executor, "chaserhq.unknown", map[string]any{}, chaserhqTestCredentials)
	providertest.AssertRuntimeCode(t, err, "action_not_found")
}

func TestChaserhqUpstreamErrors(t *testing.T) {
	t.Parallel()
	tests := []struct {
		status int
		body   string
		code   string
	}{
		{http.StatusTooManyRequests, `{"message":"slow down"}`, "rate_limited"},
		{http.StatusUnauthorized, `{"message":"denied"}`, "provider_error"},
		{http.StatusForbidden, `{"message":"forbidden"}`, "provider_error"},
		{http.StatusBadRequest, `{"error":"bad"}`, "provider_error"},
		{http.StatusInternalServerError, `{"message":"boom"}`, "provider_error"},
		{http.StatusOK, `not json`, "provider_error"},
	}
	for _, test := range tests {
		executor := chaserhqTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(test.status)
			_, _ = io.WriteString(w, test.body)
		})

		_, err := chaserhqExecute(executor, "chaserhq.list_customers", map[string]any{}, chaserhqTestCredentials)
		providertest.AssertRuntimeCode(t, err, test.code)
	}
}

func TestChaserhqCredentialErrors(t *testing.T) {
	t.Parallel()
	executor := chaserhqTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected upstream call")
	})

	for _, credentials := range []string{"", "not-json", `{}`, `{"apiKey":"key"}`, `{"apiKey":"key","apiSecret":"  "}`} {
		_, err := chaserhqExecute(executor, "chaserhq.get_status", map[string]any{}, credentials)
		providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
	}
}
