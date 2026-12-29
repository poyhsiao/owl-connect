package security

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

func fraudlabsproTestExecutor(t *testing.T, handler http.HandlerFunc) *fraudlabsproExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewFraudlabsproExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	return executor
}

func fraudlabsproExecute(executor *fraudlabsproExecutor, action string, input map[string]any, credentials string) (any, error) {
	return executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    action,
		Input:       input,
		Credentials: credentials,
	})
}

func TestFraudlabsproScreenOrder(t *testing.T) {
	t.Parallel()
	var method, path string
	var body []byte
	executor := fraudlabsproTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		method, path = r.Method, r.URL.Path
		body, _ = io.ReadAll(r.Body)
		_, _ = io.WriteString(w, `{"fraud_status":"APPROVE","device_id":"d1"}`)
	})

	out, err := fraudlabsproExecute(executor, "fraudlabspro.screen_order", map[string]any{
		"ip":          "203.0.113.1",
		"email":       "a@b.co",
		"userOrderId": "order-1",
		"amount":      float64(99),
	}, `{"apiKey":"secret"}`)
	if err != nil {
		t.Fatalf("execute: %v", err)
	}
	if method != http.MethodPost || path != "/order/screen" {
		t.Fatalf("request = %s %s", method, path)
	}
	if !strings.Contains(string(body), `"key":"secret"`) || !strings.Contains(string(body), `"user_order_id":"order-1"`) ||
		!strings.Contains(string(body), `"format":"json"`) {
		t.Fatalf("body = %s", body)
	}
	if out.(map[string]any)["fraud_status"] != "APPROVE" {
		t.Fatalf("output = %#v", out)
	}
}

func TestFraudlabsproGetOrderResult(t *testing.T) {
	t.Parallel()
	var query map[string][]string
	executor := fraudlabsproTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.URL.Path != "/order/result" {
			t.Errorf("request = %s %s", r.Method, r.URL.Path)
		}
		query = r.URL.Query()
		_, _ = io.WriteString(w, `{"fraud_status":"REVIEW"}`)
	})

	out, err := fraudlabsproExecute(executor, "fraudlabspro.get_order_result", map[string]any{"id": "FLP123"}, `{"apiKey":"secret"}`)
	if err != nil {
		t.Fatalf("execute: %v", err)
	}
	if query["id"][0] != "FLP123" || query["key"][0] != "secret" || query["format"][0] != "json" {
		t.Fatalf("query = %#v", query)
	}
	if out.(map[string]any)["fraud_status"] != "REVIEW" {
		t.Fatalf("output = %#v", out)
	}
}

func TestFraudlabsproFeedbackOrder(t *testing.T) {
	t.Parallel()
	var body []byte
	executor := fraudlabsproTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/order/feedback" {
			t.Errorf("request = %s %s", r.Method, r.URL.Path)
		}
		body, _ = io.ReadAll(r.Body)
		_, _ = io.WriteString(w, `{"result":"OK"}`)
	})

	_, err := fraudlabsproExecute(executor, "fraudlabspro.feedback_order", map[string]any{
		"id":     "FLP123",
		"action": "APPROVE",
	}, `{"apiKey":"secret"}`)
	if err != nil {
		t.Fatalf("execute: %v", err)
	}
	if !strings.Contains(string(body), `"id":"FLP123"`) || !strings.Contains(string(body), `"key":"secret"`) {
		t.Fatalf("body = %s", body)
	}
}

func TestFraudlabsproValidationAndErrors(t *testing.T) {
	t.Parallel()
	executor := fraudlabsproTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected upstream call")
	})
	for _, test := range []struct {
		action string
		input  map[string]any
	}{
		{"fraudlabspro.get_order_result", nil},
		{"fraudlabspro.feedback_order", map[string]any{"id": "1"}},
	} {
		_, err := fraudlabsproExecute(executor, test.action, test.input, `{"apiKey":"secret"}`)
		providertest.AssertRuntimeCode(t, err, "invalid_input")
	}
	_, err := fraudlabsproExecute(executor, "fraudlabspro.unknown", nil, `{"apiKey":"secret"}`)
	providertest.AssertRuntimeCode(t, err, "action_not_found")
	_, err = fraudlabsproExecute(executor, "fraudlabspro.get_order_result", map[string]any{"id": "1"}, `{}`)
	providertest.RequireRuntimeStatus(t, err, "connection_credential_invalid", http.StatusUnprocessableEntity)

	for _, test := range []struct {
		status int
		body   string
		code   string
	}{
		{http.StatusTooManyRequests, `{"error_message":"rate limit reached"}`, "rate_limited"},
		{http.StatusOK, `{"status":"ERROR","error_message":"invalid license key secret"}`, "invalid_input"},
		{http.StatusBadRequest, `{"error_message":"missing id"}`, "invalid_input"},
		{http.StatusOK, `not json`, "provider_error"},
	} {
		executor := fraudlabsproTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(test.status)
			_, _ = io.WriteString(w, test.body)
		})
		_, err := fraudlabsproExecute(executor, "fraudlabspro.get_order_result", map[string]any{"id": "1"}, `{"apiKey":"secret"}`)
		providertest.AssertRuntimeCode(t, err, test.code)
		if err != nil && strings.Contains(err.Error(), "secret") {
			t.Fatalf("secret leaked: %v", err)
		}
	}
}
