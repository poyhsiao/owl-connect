package finance

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const chargeblastTestCredentials = `{"apiKey":"test-key"}`

func chargeblastTestExecutor(t *testing.T, handler http.HandlerFunc) *chargeblastExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewChargeblastExecutor()
	executor.client = server.Client()
	executor.baseURL = server.URL

	return executor
}

func chargeblastExecute(executor *chargeblastExecutor, action string, input map[string]any, credentials string) (any, error) {
	return executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    action,
		Input:       input,
		Credentials: credentials,
	})
}

func TestChargeblastActions(t *testing.T) {
	t.Parallel()
	var lastPath, lastMethod, lastKey string
	var lastQuery url.Values
	var lastBody map[string]any
	executor := chargeblastTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		lastPath, lastMethod, lastQuery, lastKey = r.URL.Path, r.Method, r.URL.Query(), r.Header.Get("x-api-key")
		lastBody = nil
		if r.Body != nil {
			raw, _ := io.ReadAll(r.Body)
			if len(raw) > 0 {
				_ = json.Unmarshal(raw, &lastBody)
			}
		}
		switch r.URL.Path {
		case "/api/v2/alerts":
			_, _ = io.WriteString(w, `{"alerts":[{"id":"a1","alertType":"FRAUD","amount":12.5}],"page":0,"per":10,"total":1}`)
		case "/api/v2/alert/a1":
			_, _ = io.WriteString(w, `{"alert":{"id":"a1","cardBrand":"visa"}}`)
		case "/api/v2/alerts/update/a1":
			_, _ = io.WriteString(w, `{"updated":true}`)
		case "/api/v2/credit-request/create":
			_, _ = io.WriteString(w, `{"created":true}`)
		case "/api/v2/merchants":
			_, _ = io.WriteString(w, `{"merchants":[{"id":"m1","name":"Shop"}],"page":1,"total":1}`)
		case "/api/v2/orders":
			_, _ = io.WriteString(w, `{"orders":["o1",2],"page":0,"per":10,"total":2}`)
		case "/api/v2/orders/o1":
			_, _ = io.WriteString(w, `{"id":"o1","status":"paid"}`)
		case "/api/v3/deflections/logs":
			_, _ = io.WriteString(w, `{"logs":[{"request":{"a":1},"response":{"b":2}}],"page":0,"per":5,"total":1}`)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	})

	out, err := chargeblastExecute(executor, "chargeblast.list_alerts", map[string]any{
		"filter": "RDR",
		"page":   float64(0),
		"per":    float64(10),
	}, chargeblastTestCredentials)
	if err != nil {
		t.Fatalf("list_alerts: %v", err)
	}
	if lastPath != "/api/v2/alerts" || lastKey != "test-key" || lastQuery.Get("filter") != "RDR" || lastQuery.Get("per") != "10" {
		t.Fatalf("path=%s key=%s query=%v", lastPath, lastKey, lastQuery)
	}
	alerts := out.(map[string]any)
	if len(alerts["alerts"].([]any)) != 1 || alerts["total"] != float64(1) || alerts["page"] != float64(0) {
		t.Fatalf("out = %#v", out)
	}

	out, err = chargeblastExecute(executor, "chargeblast.get_alert", map[string]any{"id": "a1"}, chargeblastTestCredentials)
	if err != nil {
		t.Fatalf("get_alert: %v", err)
	}
	alert := out.(map[string]any)["alert"].(map[string]any)
	if alert["id"] != "a1" || alert["cardBrand"] != "visa" || alert["amount"] != nil {
		t.Fatalf("alert = %#v", alert)
	}

	if _, err := chargeblastExecute(executor, "chargeblast.update_alert", map[string]any{
		"id":                 "a1",
		"result":             "Resolved",
		"actionAtExpiration": true,
	}, chargeblastTestCredentials); err != nil {
		t.Fatalf("update_alert: %v", err)
	}
	if lastMethod != http.MethodPost || lastBody["result"] != "Resolved" || lastBody["action_at_expiration"] != true {
		t.Fatalf("method=%s body=%v", lastMethod, lastBody)
	}

	if _, err := chargeblastExecute(executor, "chargeblast.create_credit_request", map[string]any{
		"alertId":  "a1",
		"comments": "please",
	}, chargeblastTestCredentials); err != nil {
		t.Fatalf("create_credit_request: %v", err)
	}
	if lastBody["alert_id"] != "a1" || lastBody["comments"] != "please" {
		t.Fatalf("body = %v", lastBody)
	}

	if _, err := chargeblastExecute(executor, "chargeblast.list_merchants", map[string]any{"page": float64(1)}, chargeblastTestCredentials); err != nil {
		t.Fatalf("list_merchants: %v", err)
	}
	if lastQuery.Get("page") != "1" {
		t.Fatalf("query = %v", lastQuery)
	}

	if _, err := chargeblastExecute(executor, "chargeblast.list_orders", map[string]any{}, chargeblastTestCredentials); err != nil {
		t.Fatalf("list_orders: %v", err)
	}
	if _, err := chargeblastExecute(executor, "chargeblast.get_order", map[string]any{"id": "o1"}, chargeblastTestCredentials); err != nil {
		t.Fatalf("get_order: %v", err)
	}
	if lastPath != "/api/v2/orders/o1" {
		t.Fatalf("path = %q", lastPath)
	}

	if _, err := chargeblastExecute(executor, "chargeblast.list_deflection_logs", map[string]any{
		"filter": map[string]any{"status": "matched", "gateway": "", "startDate": "2026-01-01T00:00:00Z"},
	}, chargeblastTestCredentials); err != nil {
		t.Fatalf("list_deflection_logs: %v", err)
	}
	if lastMethod != http.MethodGet || lastBody != nil {
		t.Fatalf("method=%s body=%v", lastMethod, lastBody)
	}
	if lastQuery.Get("filter[status]") != "matched" || lastQuery.Get("filter[startDate]") != "2026-01-01T00:00:00Z" || lastQuery.Has("filter[gateway]") {
		t.Fatalf("query = %v", lastQuery)
	}
}

func TestChargeblastInputErrors(t *testing.T) {
	t.Parallel()
	executor := chargeblastTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected upstream call")
	})

	for _, test := range []struct {
		action string
		input  map[string]any
	}{
		{"chargeblast.get_alert", map[string]any{}},
		{"chargeblast.get_order", map[string]any{"id": "  "}},
		{"chargeblast.update_alert", map[string]any{"id": "a1"}},
		{"chargeblast.create_credit_request", map[string]any{}},
		{"chargeblast.list_alerts", map[string]any{"page": "first"}},
	} {
		_, err := chargeblastExecute(executor, test.action, test.input, chargeblastTestCredentials)
		providertest.AssertRuntimeCode(t, err, "invalid_input")
	}

	_, err := chargeblastExecute(executor, "chargeblast.unknown", map[string]any{}, chargeblastTestCredentials)
	providertest.AssertRuntimeCode(t, err, "action_not_found")
}

func TestChargeblastUpstreamErrors(t *testing.T) {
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
		{http.StatusOK, `{"alerts":[]}`, "provider_error"},
		{http.StatusOK, `not json`, "provider_error"},
	}
	for _, test := range tests {
		executor := chargeblastTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(test.status)
			_, _ = io.WriteString(w, test.body)
		})

		_, err := chargeblastExecute(executor, "chargeblast.list_alerts", map[string]any{}, chargeblastTestCredentials)
		providertest.AssertRuntimeCode(t, err, test.code)
	}
}

func TestChargeblastCredentialErrors(t *testing.T) {
	t.Parallel()
	executor := chargeblastTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected upstream call")
	})

	for _, credentials := range []string{"", "not-json", `{}`, `{"apiKey":"  "}`} {
		_, err := chargeblastExecute(executor, "chargeblast.list_alerts", map[string]any{}, credentials)
		providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
	}
}
