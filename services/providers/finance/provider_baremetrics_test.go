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

const baremetricsTestCredentials = `{"apiKey":"secret"}`

func TestBaremetricsExecutorActions(t *testing.T) {
	t.Parallel()

	var lastRequest *http.Request
	var lastBody []byte
	status := http.StatusOK
	body := "{}"
	server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		lastRequest = r
		lastBody, _ = io.ReadAll(r.Body)
		w.WriteHeader(status)
		_, _ = io.WriteString(w, body)
	})

	executor := NewBaremetricsExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	execute := func(action string, input map[string]any) map[string]any {
		t.Helper()
		out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID:    action,
			Input:       input,
			Credentials: baremetricsTestCredentials,
		})
		if err != nil {
			t.Fatalf("%s: %v", action, err)
		}
		result, ok := out.(map[string]any)
		if !ok {
			t.Fatalf("%s output = %#v", action, out)
		}
		if got := lastRequest.Header.Get("Authorization"); got != "Bearer secret" {
			t.Fatalf("%s Authorization = %q", action, got)
		}

		return result
	}
	requestBody := func() map[string]any {
		t.Helper()
		var payload map[string]any
		if err := json.Unmarshal(lastBody, &payload); err != nil {
			t.Fatalf("request body = %q: %v", lastBody, err)
		}

		return payload
	}

	status, body = http.StatusOK, `{"sources":[{"id":"src-1","provider":"stripe"}],"extra":1}`
	result := execute("baremetrics.list_sources", map[string]any{})
	if lastRequest.Method != http.MethodGet || lastRequest.URL.Path != "/v1/sources" {
		t.Fatalf("list_sources request = %s %s", lastRequest.Method, lastRequest.URL.Path)
	}
	if sources, _ := result["sources"].([]any); len(sources) != 1 {
		t.Fatalf("sources = %#v", result["sources"])
	}
	if raw, _ := result["raw"].(map[string]any); raw["extra"] != float64(1) {
		t.Fatalf("list_sources raw = %#v", result["raw"])
	}

	status, body = http.StatusOK, `{"customers":[{"oid":"cus-1"}]}`
	result = execute("baremetrics.list_customers", map[string]any{
		"sourceId": "src 1",
		"search":   "ada",
		"sort":     "ltv",
		"order":    "desc",
	})
	if lastRequest.URL.EscapedPath() != "/v1/src%201/customers" {
		t.Fatalf("list_customers path = %s", lastRequest.URL.EscapedPath())
	}
	wantQuery := url.Values{"search": {"ada"}, "sort": {"ltv"}, "order": {"desc"}}
	if lastRequest.URL.Query().Encode() != wantQuery.Encode() {
		t.Fatalf("list_customers query = %s", lastRequest.URL.Query().Encode())
	}
	if customers, _ := result["customers"].([]any); len(customers) != 1 {
		t.Fatalf("customers = %#v", result["customers"])
	}

	status, body = http.StatusOK, `{"customer":{"oid":"cus-1"},"meta":1}`
	result = execute("baremetrics.create_customer", map[string]any{
		"sourceId": "src-1",
		"oid":      "cus-1",
		"name":     "Ada",
		"email":    "ada@example.com",
	})
	if lastRequest.Method != http.MethodPost || lastRequest.URL.Path != "/v1/src-1/customers" {
		t.Fatalf("create_customer request = %s %s", lastRequest.Method, lastRequest.URL.Path)
	}
	payload := requestBody()
	if payload["oid"] != "cus-1" || payload["name"] != "Ada" || payload["email"] != "ada@example.com" {
		t.Fatalf("create_customer body = %#v", payload)
	}
	if _, ok := payload["notes"]; ok {
		t.Fatalf("create_customer sent notes: %#v", payload)
	}
	if customer, _ := result["customer"].(map[string]any); customer["oid"] != "cus-1" {
		t.Fatalf("create_customer = %#v", result)
	}

	status, body = http.StatusOK, `{"customer":null}`
	result = execute("baremetrics.update_customer", map[string]any{"sourceId": "src-1", "customerOid": "cus-1", "notes": "vip"})
	if lastRequest.Method != http.MethodPut || lastRequest.URL.Path != "/v1/src-1/customers/cus-1" {
		t.Fatalf("update_customer request = %s %s", lastRequest.Method, lastRequest.URL.Path)
	}
	if payload := requestBody(); payload["notes"] != "vip" {
		t.Fatalf("update_customer body = %#v", payload)
	}
	if result["customer"] != nil {
		t.Fatalf("update_customer customer = %#v", result["customer"])
	}

	status, body = http.StatusOK, `{"plans":[{"oid":"plan-1"}]}`
	result = execute("baremetrics.list_plans", map[string]any{"sourceId": "src-1", "search": "pro"})
	if lastRequest.URL.Path != "/v1/src-1/plans" || lastRequest.URL.Query().Get("search") != "pro" {
		t.Fatalf("list_plans request = %s?%s", lastRequest.URL.Path, lastRequest.URL.Query().Encode())
	}
	if plans, _ := result["plans"].([]any); len(plans) != 1 {
		t.Fatalf("plans = %#v", result["plans"])
	}

	status, body = http.StatusOK, `{"plan":{"oid":"plan-1"}}`
	execute("baremetrics.create_plan", map[string]any{
		"sourceId":      "src-1",
		"oid":           "plan-1",
		"name":          "Pro",
		"currency":      "usd",
		"amount":        1000,
		"interval":      "month",
		"intervalCount": 1,
		"trialDuration": 14,
	})
	if lastRequest.Method != http.MethodPost || lastRequest.URL.Path != "/v1/src-1/plans" {
		t.Fatalf("create_plan request = %s %s", lastRequest.Method, lastRequest.URL.Path)
	}
	if payload := requestBody(); payload["interval_count"] != float64(1) || payload["trial_duration"] != float64(14) {
		t.Fatalf("create_plan body = %#v", payload)
	}

	status, body = http.StatusOK, `{"plan":{"oid":"plan-1"}}`
	execute("baremetrics.update_plan", map[string]any{"sourceId": "src-1", "planOid": "plan-1", "name": "Pro 2"})
	if lastRequest.Method != http.MethodPut || lastRequest.URL.Path != "/v1/src-1/plans/plan-1" {
		t.Fatalf("update_plan request = %s %s", lastRequest.Method, lastRequest.URL.Path)
	}

	status, body = http.StatusOK, `{"subscriptions":[{"oid":"sub-1"}]}`
	result = execute("baremetrics.list_subscriptions", map[string]any{"sourceId": "src-1", "customerOid": "cus-1", "order": "asc"})
	if got := lastRequest.URL.Query(); got.Get("customer_oid") != "cus-1" || got.Get("order") != "asc" {
		t.Fatalf("list_subscriptions query = %s", got.Encode())
	}
	if subscriptions, _ := result["subscriptions"].([]any); len(subscriptions) != 1 {
		t.Fatalf("subscriptions = %#v", result["subscriptions"])
	}

	status, body = http.StatusOK, `{"subscription":{"oid":"sub-1"},"event":{"id":"evt-1"}}`
	result = execute("baremetrics.create_subscription", map[string]any{
		"sourceId":    "src-1",
		"oid":         "sub-1",
		"startedAt":   "1700000000",
		"planOid":     "plan-1",
		"customerOid": "cus-1",
		"quantity":    2,
		"addons":      []any{map[string]any{"oid": "addon-1", "amount": 100, "quantity": 1}},
	})
	if lastRequest.Method != http.MethodPost || lastRequest.URL.Path != "/v1/src-1/subscriptions" {
		t.Fatalf("create_subscription request = %s %s", lastRequest.Method, lastRequest.URL.Path)
	}
	if payload := requestBody(); payload["started_at"] != "1700000000" || payload["plan_oid"] != "plan-1" || payload["quantity"] != float64(2) {
		t.Fatalf("create_subscription body = %#v", payload)
	}
	if subscription, _ := result["subscription"].(map[string]any); subscription["oid"] != "sub-1" {
		t.Fatalf("create_subscription = %#v", result)
	}
	if event, _ := result["event"].(map[string]any); event["id"] != "evt-1" {
		t.Fatalf("create_subscription event = %#v", result["event"])
	}

	status, body = http.StatusOK, `{}`
	result = execute("baremetrics.update_subscription", map[string]any{
		"sourceId":        "src-1",
		"subscriptionOid": "sub-1",
		"planOid":         "plan-2",
		"occurredAt":      "1700000001",
	})
	if lastRequest.Method != http.MethodPut || lastRequest.URL.Path != "/v1/src-1/subscriptions/sub-1" {
		t.Fatalf("update_subscription request = %s %s", lastRequest.Method, lastRequest.URL.Path)
	}
	if payload := requestBody(); payload["occurred_at"] != "1700000001" {
		t.Fatalf("update_subscription body = %#v", payload)
	}
	if result["subscription"] != nil || result["event"] != nil {
		t.Fatalf("update_subscription = %#v", result)
	}

	status, body = http.StatusOK, `{"subscription":{"oid":"sub-1"}}`
	execute("baremetrics.cancel_subscription", map[string]any{
		"sourceId":        "src-1",
		"subscriptionOid": "sub-1",
		"canceledAt":      "1700000002",
	})
	if lastRequest.Method != http.MethodPut || lastRequest.URL.Path != "/v1/src-1/subscriptions/sub-1/cancel" {
		t.Fatalf("cancel_subscription request = %s %s", lastRequest.Method, lastRequest.URL.Path)
	}
	if payload := requestBody(); payload["canceled_at"] != "1700000002" {
		t.Fatalf("cancel_subscription body = %#v", payload)
	}

	status, body = http.StatusOK, `{"charges":[{"id":"ch-1"}]}`
	result = execute("baremetrics.list_charges", map[string]any{
		"sourceId":        "src-1",
		"start":           "1",
		"end":             "2",
		"subscriptionOid": "sub-1",
		"customerOid":     "cus-1",
	})
	wantQuery = url.Values{"start": {"1"}, "end": {"2"}, "subscription_oid": {"sub-1"}, "customer_oid": {"cus-1"}}
	if lastRequest.URL.Query().Encode() != wantQuery.Encode() {
		t.Fatalf("list_charges query = %s", lastRequest.URL.Query().Encode())
	}
	if charges, _ := result["charges"].([]any); len(charges) != 1 {
		t.Fatalf("charges = %#v", result["charges"])
	}
}

func TestBaremetricsExecutorInvalidInput(t *testing.T) {
	t.Parallel()

	server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, `{}`)
	})
	executor := NewBaremetricsExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	for _, test := range []struct {
		name   string
		action string
		input  map[string]any
	}{
		{"missing source", "baremetrics.list_customers", map[string]any{}},
		{"missing customer", "baremetrics.update_customer", map[string]any{"sourceId": "src-1"}},
		{"missing plan", "baremetrics.update_plan", map[string]any{"sourceId": "src-1"}},
		{"missing subscription", "baremetrics.cancel_subscription", map[string]any{"sourceId": "src-1"}},
		{"missing cancel time", "baremetrics.cancel_subscription", map[string]any{"sourceId": "src-1", "subscriptionOid": "sub-1"}},
		{"missing source for plan", "baremetrics.create_plan", map[string]any{"oid": "p"}},
	} {
		t.Run(test.name, func(t *testing.T) {
			_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID:    test.action,
				Input:       test.input,
				Credentials: baremetricsTestCredentials,
			})
			providertest.AssertRuntimeCode(t, err, "invalid_input")
		})
	}
}

func TestBaremetricsExecutorUpstreamErrors(t *testing.T) {
	t.Parallel()

	status := http.StatusOK
	body := "{}"
	server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(status)
		_, _ = io.WriteString(w, body)
	})
	executor := NewBaremetricsExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	for _, test := range []struct {
		status     int
		body       string
		code       string
		statusCode int
	}{
		{http.StatusInternalServerError, `{"error":"boom"}`, "provider_error", http.StatusBadGateway},
		{http.StatusTooManyRequests, `{"error":"slow down"}`, "rate_limited", http.StatusTooManyRequests},
		{http.StatusUnauthorized, `{"message":"bad key"}`, "provider_error", http.StatusBadGateway},
		{http.StatusBadRequest, `{"error":"bad request"}`, "provider_error", http.StatusBadRequest},
	} {
		status, body = test.status, test.body
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID:    "baremetrics.list_sources",
			Credentials: baremetricsTestCredentials,
		})
		providertest.RequireRuntimeStatus(t, err, test.code, test.statusCode)
	}
}

func TestBaremetricsExecutorCredentialErrors(t *testing.T) {
	t.Parallel()

	executor := NewBaremetricsExecutor()
	for _, credentials := range []string{"", "not-json", `{"apiKey":"  "}`} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID:    "baremetrics.list_sources",
			Credentials: credentials,
		})
		providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
	}
}
