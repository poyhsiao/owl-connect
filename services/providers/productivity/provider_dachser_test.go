package productivity

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

func dachserTestExecutor(t *testing.T, handler http.HandlerFunc) *dachserExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewDachserExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	return executor
}

func dachserExecute(executor *dachserExecutor, action string, input map[string]any, credentials string) (any, error) {
	return executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    action,
		Input:       input,
		Credentials: credentials,
	})
}

func TestDachserExecutorReads(t *testing.T) {
	t.Parallel()
	var requests []string
	var apiKey, language string
	executor := dachserTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		requests = append(requests, r.Method+" "+r.URL.RequestURI())
		apiKey, language = r.Header.Get("X-API-Key"), r.Header.Get("Accept-Language")
		if r.URL.Path == "/rest/v2/shipmentstatus" {
			w.WriteHeader(http.StatusPartialContent)
			_, _ = io.WriteString(w, `{"status":"in_transit"}`)
			return
		}
		_, _ = io.WriteString(w, `{"items":[]}`)
	})
	credentials := `{"apiKey":"secret"}`

	out, err := dachserExecute(executor, "dachser.get_shipment_status", map[string]any{
		"trackingNumber": "123", "customerId": "c1", "acceptLanguage": "en",
	}, credentials)
	if err != nil {
		t.Fatalf("status: %v", err)
	}
	if out.(map[string]any)["status"] != "in_transit" {
		t.Fatalf("output = %#v", out)
	}
	if apiKey != "secret" || language != "en" {
		t.Fatalf("apiKey=%q language=%q", apiKey, language)
	}
	if _, err := dachserExecute(executor, "dachser.get_shipment_history", map[string]any{
		"trackingNumber": "123",
	}, credentials); err != nil {
		t.Fatalf("history: %v", err)
	}
	if _, err := dachserExecute(executor, "dachser.get_delivery_order_status", map[string]any{
		"referenceNumber1": "ref-1", "eventCode": "D",
	}, credentials); err != nil {
		t.Fatalf("delivery order: %v", err)
	}
	want := "GET /rest/v2/shipmentstatus?customer-id=c1&tracking-number=123," +
		"GET /rest/v2/shipmenthistory?tracking-number=123," +
		"GET /rest/v2/deliveryorderstatus?event-code=D&reference-number1=ref-1"
	if strings.Join(requests, ",") != want {
		t.Fatalf("requests = %q", strings.Join(requests, ","))
	}
}

func TestDachserExecutorInputValidation(t *testing.T) {
	t.Parallel()
	executor := dachserTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected upstream call")
	})
	credentials := `{"apiKey":"secret"}`
	for _, c := range []struct {
		action string
		input  map[string]any
	}{
		{"dachser.get_shipment_status", map[string]any{}},
		{"dachser.get_shipment_history", map[string]any{}},
		{"dachser.get_delivery_order_status", map[string]any{}},
		{"dachser.get_delivery_order_status", map[string]any{"eventCode": "D"}},
		{"dachser.unknown", nil},
	} {
		_, err := dachserExecute(executor, c.action, c.input, credentials)
		code := "invalid_input"
		if c.action == "dachser.unknown" {
			code = "action_not_found"
		}
		providertest.AssertRuntimeCode(t, err, code)
	}
}

func TestDachserExecutorCredentialValidation(t *testing.T) {
	t.Parallel()
	executor := dachserTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected upstream call")
	})
	for _, credentials := range []string{"", "not-json", `{}`, `{"apiKey":" "}`} {
		_, err := dachserExecute(executor, "dachser.get_shipment_status", map[string]any{"trackingNumber": "123"}, credentials)
		providertest.RequireRuntimeStatus(t, err, "connection_credential_invalid", http.StatusUnprocessableEntity)
	}
}

func TestDachserExecutorUpstreamErrorsAndRedaction(t *testing.T) {
	t.Parallel()
	for _, test := range []struct {
		status int
		body   string
		code   string
	}{
		{http.StatusTooManyRequests, `{"message":"slow secret"}`, "rate_limited"},
		{http.StatusUnauthorized, `{"message":"bad secret"}`, "provider_error"},
		{http.StatusBadRequest, `{"message":"invalid","details":["detail secret"]}`, "provider_error"},
		{http.StatusInternalServerError, `{}`, "provider_error"},
		{http.StatusOK, `not json`, "provider_error"},
	} {
		executor := dachserTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(test.status)
			_, _ = io.WriteString(w, test.body)
		})
		_, err := dachserExecute(executor, "dachser.get_shipment_status", map[string]any{"trackingNumber": "123"}, `{"apiKey":"secret"}`)
		providertest.AssertRuntimeCode(t, err, test.code)
		if strings.Contains(err.Error(), "secret") {
			t.Fatalf("secret leaked in error: %v", err)
		}
	}
}
