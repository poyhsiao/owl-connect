package finance

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

func btcpayTestExecutor(t *testing.T, handler http.HandlerFunc) (*btcpayServerExecutor, string) {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewBtcpayServerExecutor()
	executor.client = server.Client()

	return executor, fmt.Sprintf(`{"apiKey":"test-key","baseUrl":%q}`, server.URL)
}

func btcpayExecute(executor *btcpayServerExecutor, action string, input map[string]any, credentials string) (any, error) {
	ctx := contract.WithNetworkPolicy(context.Background(), contract.NetworkPolicy{AllowPrivateNetwork: true})
	return executor.Execute(ctx, contract.ExecuteRequest{
		ActionID:    action,
		Input:       input,
		Credentials: credentials,
	})
}

func TestBtcpayServerActions(t *testing.T) {
	t.Parallel()
	var lastPath, lastAuth, lastMethod string
	var lastQuery url.Values
	var lastBody map[string]any
	executor, credentials := btcpayTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		lastPath, lastQuery, lastAuth, lastMethod = r.URL.Path, r.URL.Query(), r.Header.Get("Authorization"), r.Method
		lastBody = nil
		if r.Body != nil {
			raw, _ := io.ReadAll(r.Body)
			if len(raw) > 0 {
				_ = json.Unmarshal(raw, &lastBody)
			}
		}
		switch r.URL.Path {
		case "/api/v1/stores":
			_, _ = io.WriteString(w, `[{"id":"s1","name":"Shop","defaultCurrency":"USD"}]`)
		case "/api/v1/stores/s1":
			_, _ = io.WriteString(w, `{"id":"s1","name":"Shop","website":"https://shop.example.com"}`)
		case "/api/v1/stores/s1/invoices":
			if r.Method == http.MethodPost {
				_, _ = io.WriteString(w, `{"id":"i2","storeId":"s1","amount":"10.00","currency":"USD","status":"New"}`)
				return
			}
			_, _ = io.WriteString(w, `[{"id":"i1","storeId":"s1","amount":"5.00","currency":"USD","status":"Settled"}]`)
		case "/api/v1/stores/s1/invoices/i1":
			if r.Method == http.MethodPut {
				_, _ = io.WriteString(w, `{"id":"i1","metadata":{"orderId":"o2"}}`)
				return
			}
			_, _ = io.WriteString(w, `{"id":"i1","storeId":"s1","status":"New"}`)
		case "/api/v1/stores/s1/invoices/i1/status":
			_, _ = io.WriteString(w, `{"id":"i1","status":"Settled"}`)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	})

	out, err := btcpayExecute(executor, "btcpay_server.list_stores", map[string]any{}, credentials)
	if err != nil {
		t.Fatalf("list_stores: %v", err)
	}
	if lastPath != "/api/v1/stores" || lastAuth != "token test-key" {
		t.Fatalf("request = %s auth=%q", lastPath, lastAuth)
	}
	if out.(map[string]any)["stores"].([]any)[0].(map[string]any)["name"] != "Shop" {
		t.Fatalf("out = %#v", out)
	}

	out, err = btcpayExecute(executor, "btcpay_server.get_store", map[string]any{"storeId": "s1"}, credentials)
	if err != nil {
		t.Fatalf("get_store: %v", err)
	}
	if lastPath != "/api/v1/stores/s1" || out.(map[string]any)["store"].(map[string]any)["website"] != "https://shop.example.com" {
		t.Fatalf("path=%s out=%#v", lastPath, out)
	}

	out, err = btcpayExecute(executor, "btcpay_server.list_invoices", map[string]any{
		"storeId":               "s1",
		"orderIds":              []any{"o1", "o2"},
		"textSearch":            "coffee",
		"status":                "Settled",
		"startDate":             float64(1700000000),
		"endDate":               float64(1700000100),
		"includePaymentMethods": true,
		"take":                  float64(20),
		"skip":                  float64(5),
	}, credentials)
	if err != nil {
		t.Fatalf("list_invoices: %v", err)
	}
	if len(lastQuery["orderId"]) != 2 || lastQuery.Get("textSearch") != "coffee" || lastQuery.Get("status") != "Settled" ||
		lastQuery.Get("startDate") != "1700000000" || lastQuery.Get("endDate") != "1700000100" ||
		lastQuery.Get("includePaymentMethods") != "true" || lastQuery.Get("take") != "20" || lastQuery.Get("skip") != "5" {
		t.Fatalf("query = %v", lastQuery)
	}
	if out.(map[string]any)["invoices"].([]any)[0].(map[string]any)["id"] != "i1" {
		t.Fatalf("out = %#v", out)
	}

	out, err = btcpayExecute(executor, "btcpay_server.get_invoice", map[string]any{"storeId": "s1", "invoiceId": "i1"}, credentials)
	if err != nil {
		t.Fatalf("get_invoice: %v", err)
	}
	if lastPath != "/api/v1/stores/s1/invoices/i1" || out.(map[string]any)["invoice"].(map[string]any)["id"] != "i1" {
		t.Fatalf("path=%s out=%#v", lastPath, out)
	}

	out, err = btcpayExecute(executor, "btcpay_server.create_invoice", map[string]any{
		"storeId":               "s1",
		"amount":                "10.00",
		"currency":              "USD",
		"metadata":              map[string]any{"orderId": "o2"},
		"additionalSearchTerms": []any{"term-1"},
	}, credentials)
	if err != nil {
		t.Fatalf("create_invoice: %v", err)
	}
	if lastMethod != http.MethodPost || lastBody["amount"] != "10.00" || lastBody["currency"] != "USD" ||
		lastBody["metadata"].(map[string]any)["orderId"] != "o2" || lastBody["additionalSearchTerms"].([]any)[0] != "term-1" {
		t.Fatalf("method=%s body=%#v", lastMethod, lastBody)
	}
	if out.(map[string]any)["invoice"].(map[string]any)["id"] != "i2" {
		t.Fatalf("out = %#v", out)
	}

	out, err = btcpayExecute(executor, "btcpay_server.update_invoice_metadata", map[string]any{
		"storeId":   "s1",
		"invoiceId": "i1",
		"metadata":  map[string]any{"orderId": "o2"},
	}, credentials)
	if err != nil {
		t.Fatalf("update_invoice_metadata: %v", err)
	}
	if lastMethod != http.MethodPut || lastBody["metadata"].(map[string]any)["orderId"] != "o2" {
		t.Fatalf("method=%s body=%#v", lastMethod, lastBody)
	}
	if out.(map[string]any)["invoice"].(map[string]any)["id"] != "i1" {
		t.Fatalf("out = %#v", out)
	}

	out, err = btcpayExecute(executor, "btcpay_server.mark_invoice_status", map[string]any{
		"storeId":   "s1",
		"invoiceId": "i1",
		"status":    "Settled",
	}, credentials)
	if err != nil {
		t.Fatalf("mark_invoice_status: %v", err)
	}
	if lastMethod != http.MethodPost || lastPath != "/api/v1/stores/s1/invoices/i1/status" || lastBody["status"] != "Settled" {
		t.Fatalf("method=%s path=%s body=%#v", lastMethod, lastPath, lastBody)
	}
	if out.(map[string]any)["invoice"].(map[string]any)["status"] != "Settled" {
		t.Fatalf("out = %#v", out)
	}
}

func TestBtcpayServerInputErrors(t *testing.T) {
	t.Parallel()
	executor, credentials := btcpayTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected upstream call")
	})

	for _, test := range []struct {
		action string
		input  map[string]any
	}{
		{"btcpay_server.get_store", map[string]any{}},
		{"btcpay_server.get_invoice", map[string]any{"storeId": "s1"}},
		{"btcpay_server.list_invoices", map[string]any{"storeId": "s1", "orderIds": "o1"}},
		{"btcpay_server.list_invoices", map[string]any{"storeId": "s1", "take": "ten"}},
		{"btcpay_server.create_invoice", map[string]any{"storeId": "s1", "additionalSearchTerms": []any{""}}},
		{"btcpay_server.mark_invoice_status", map[string]any{"storeId": "s1", "invoiceId": "i1"}},
	} {
		_, err := btcpayExecute(executor, test.action, test.input, credentials)
		providertest.AssertRuntimeCode(t, err, "invalid_input")
	}

	_, err := btcpayExecute(executor, "btcpay_server.unknown", map[string]any{}, credentials)
	providertest.AssertRuntimeCode(t, err, "action_not_found")
}

func TestBtcpayServerUpstreamErrors(t *testing.T) {
	t.Parallel()
	tests := []struct {
		action string
		status int
		body   string
		code   string
	}{
		{"btcpay_server.list_stores", http.StatusTooManyRequests, `{"message":"slow down"}`, "rate_limited"},
		{"btcpay_server.list_stores", http.StatusUnauthorized, `{"message":"denied"}`, "provider_error"},
		{"btcpay_server.list_stores", http.StatusForbidden, `{"message":"forbidden"}`, "provider_error"},
		{"btcpay_server.list_stores", http.StatusBadRequest, `{"message":"bad"}`, "provider_error"},
		{"btcpay_server.get_store", http.StatusNotFound, `{"message":"missing"}`, "provider_error"},
		{"btcpay_server.list_stores", http.StatusUnprocessableEntity, `{"message":"unprocessable"}`, "provider_error"},
		{"btcpay_server.list_stores", http.StatusInternalServerError, `{"message":"boom"}`, "provider_error"},
		{"btcpay_server.list_stores", http.StatusOK, `{"not":"an array"}`, "provider_error"},
	}
	for _, test := range tests {
		executor, credentials := btcpayTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(test.status)
			_, _ = io.WriteString(w, test.body)
		})

		_, err := btcpayExecute(executor, test.action, map[string]any{"storeId": "s1"}, credentials)
		providertest.AssertRuntimeCode(t, err, test.code)
	}
}

func TestBtcpayServerCredentialErrors(t *testing.T) {
	t.Parallel()
	executor := NewBtcpayServerExecutor()
	executor.client = http.DefaultClient
	ctx := contract.WithNetworkPolicy(context.Background(), contract.NetworkPolicy{AllowPrivateNetwork: false})

	for _, credentials := range []string{
		"",
		"not-json",
		`{"apiKey":"key"}`,
		`{"apiKey":"key","baseUrl":"ftp://example.com"}`,
		`{"apiKey":"key","baseUrl":"https://10.0.0.5"}`,
		`{"apiKey":"key","baseUrl":"https://169.254.169.254"}`,
		`{"apiKey":"key","baseUrl":"http://[::1]/"}`,
		`{"apiKey":"key","baseUrl":"https://localhost"}`,
	} {
		_, err := executor.Execute(ctx, contract.ExecuteRequest{
			ActionID: "btcpay_server.list_stores", Input: map[string]any{}, Credentials: credentials,
		})
		providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
	}
}

func TestBtcpayServerRedirectClientRechecksTargets(t *testing.T) {
	t.Parallel()

	executor := NewBtcpayServerExecutor()
	blockedCtx := contract.WithNetworkPolicy(context.Background(), contract.NetworkPolicy{AllowPrivateNetwork: false})
	client := executor.redirectClient(blockedCtx)
	private := httptest.NewRequest(http.MethodGet, "http://127.0.0.1/internal", nil)
	if err := client.CheckRedirect(private, nil); err == nil {
		t.Fatal("redirect to private address was allowed")
	}
	public := httptest.NewRequest(http.MethodGet, "http://93.184.216.34/api/v1/stores", nil)
	if err := client.CheckRedirect(public, nil); err != nil {
		t.Fatalf("redirect to public address failed: %v", err)
	}
	allowedCtx := contract.WithNetworkPolicy(context.Background(), contract.NetworkPolicy{AllowPrivateNetwork: true})
	if err := executor.redirectClient(allowedCtx).CheckRedirect(private, nil); err != nil {
		t.Fatalf("private network redirect should be allowed: %v", err)
	}
}

func TestBtcpayServerNormalizeBaseURL(t *testing.T) {
	t.Parallel()
	executor := NewBtcpayServerExecutor()
	blockedCtx := contract.WithNetworkPolicy(context.Background(), contract.NetworkPolicy{AllowPrivateNetwork: false})
	allowedCtx := contract.WithNetworkPolicy(context.Background(), contract.NetworkPolicy{AllowPrivateNetwork: true})

	if got, err := executor.normalizeBaseURL(blockedCtx, "https://8.8.8.8/api/v1/"); err != nil || got != "https://8.8.8.8" {
		t.Fatalf("normalize = %q, %v", got, err)
	}
	if _, err := executor.normalizeBaseURL(blockedCtx, "https://10.0.0.5"); err == nil {
		t.Fatal("expected a private-address error without the opt-in")
	}

	if got, err := executor.normalizeBaseURL(allowedCtx, "https://10.0.0.5/api/v1"); err != nil || got != "https://10.0.0.5" {
		t.Fatalf("normalize = %q, %v", got, err)
	}
	for _, value := range []string{"https://169.254.169.254", "http://[::ffff:169.254.169.254]/", "https://metadata.google.internal", "https://localhost"} {
		if _, err := executor.normalizeBaseURL(allowedCtx, value); err == nil {
			t.Fatalf("expected %q to be rejected", value)
		}
	}
}
