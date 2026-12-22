package finance

import (
	"context"
	"encoding/base64"
	"errors"
	"io"
	"net/http"
	"net/url"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const chartMogulTestCredentials = `{"apiKey":"secret"}`

func TestChartMogulExecutorActions(t *testing.T) {
	t.Parallel()

	var lastRequest *http.Request
	var lastQuery url.Values
	status := http.StatusOK
	body := "{}"
	server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		lastRequest = r
		lastQuery = r.URL.Query()
		w.WriteHeader(status)
		_, _ = io.WriteString(w, body)
	})

	executor := NewChartMogulExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	execute := func(action string, input map[string]any) map[string]any {
		t.Helper()
		out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID:    action,
			Input:       input,
			Credentials: chartMogulTestCredentials,
		})
		if err != nil {
			t.Fatalf("%s: %v", action, err)
		}
		result, ok := out.(map[string]any)
		if !ok {
			t.Fatalf("%s output = %#v", action, out)
		}
		if got, want := lastRequest.Header.Get("Authorization"), "Basic "+base64.StdEncoding.EncodeToString([]byte("secret:")); got != want {
			t.Fatalf("%s Authorization = %q, want %q", action, got, want)
		}

		return result
	}

	status, body = http.StatusOK, `{
		"chartmogul_account_uuid": "acc-1",
		"name": "Acme",
		"currency": "USD",
		"time_zone": "UTC",
		"week_start_on": "monday",
		"extra": 7
	}`
	result := execute("chartmogul.get_account", map[string]any{
		"include": []any{"churn_recognition", "refund_handling"},
	})
	if lastRequest.URL.Path != "/v1/account" || lastQuery.Get("include") != "churn_recognition,refund_handling" {
		t.Fatalf("get_account request = %s?%s", lastRequest.URL.Path, lastQuery.Encode())
	}
	account, _ := result["account"].(map[string]any)
	if account["uuid"] != "acc-1" || account["name"] != "Acme" || account["currency"] != "USD" ||
		account["timeZone"] != "UTC" || account["weekStartOn"] != "monday" {
		t.Fatalf("account = %#v", account)
	}
	if raw, _ := account["raw"].(map[string]any); raw["extra"] != float64(7) {
		t.Fatalf("account raw = %#v", account["raw"])
	}

	status, body = http.StatusOK, `{"data_sources":[
		{"uuid":"ds-1","name":"Stripe","system":"Stripe","created_at":"2020-01-01","status":"active"},
		{"uuid":"ds-2"}
	]}`
	result = execute("chartmogul.list_sources", map[string]any{"name": "Stripe", "system": "Stripe"})
	if lastRequest.URL.Path != "/v1/data_sources" || lastQuery.Get("name") != "Stripe" || lastQuery.Get("system") != "Stripe" {
		t.Fatalf("list_sources request = %s?%s", lastRequest.URL.Path, lastQuery.Encode())
	}
	sources, _ := result["dataSources"].([]any)
	if len(sources) != 2 {
		t.Fatalf("dataSources = %#v", result["dataSources"])
	}
	first, _ := sources[0].(map[string]any)
	if first["uuid"] != "ds-1" || first["name"] != "Stripe" || first["system"] != "Stripe" ||
		first["createdAt"] != "2020-01-01" || first["status"] != "active" {
		t.Fatalf("data source = %#v", first)
	}
	second, _ := sources[1].(map[string]any)
	if second["name"] != nil || second["system"] != nil {
		t.Fatalf("second data source = %#v", second)
	}

	status, body = http.StatusOK, `{
		"entries": [{
			"uuid": "cus-1",
			"external_id": "ext-1",
			"external_ids": ["ext-1", "ext-2"],
			"data_source_uuid": "ds-1",
			"data_source_uuids": ["ds-1"],
			"name": "Ada",
			"email": "ada@example.com",
			"status": "Active",
			"company": "Analytical Engines",
			"country": "GB",
			"state": "London",
			"city": "London",
			"customer-since": "2021-01-01T00:00:00Z",
			"mrr": 1234,
			"arr": 14808,
			"currency": "USD",
			"chartmogul-url": "https://app.chartmogul.com/cus-1",
			"billing-system-url": "https://billing.example.com/cus-1"
		}],
		"cursor": "next-page",
		"has_more": true
	}`
	result = execute("chartmogul.list_customers", map[string]any{
		"dataSourceUuid":       "ds-1",
		"externalId":           "ext-1",
		"email":                "ada@example.com",
		"withAssociatedEmails": true,
		"status":               "Active",
		"system":               "Stripe",
		"cursor":               "current-page",
		"perPage":              5,
	})
	wantQuery := url.Values{
		"data_source_uuid":       {"ds-1"},
		"external_id":            {"ext-1"},
		"email":                  {"ada@example.com"},
		"with_associated_emails": {"true"},
		"status":                 {"Active"},
		"system":                 {"Stripe"},
		"cursor":                 {"current-page"},
		"per_page":               {"5"},
	}
	if lastRequest.URL.Path != "/v1/customers" || lastQuery.Encode() != wantQuery.Encode() {
		t.Fatalf("list_customers query = %s, want %s", lastQuery.Encode(), wantQuery.Encode())
	}
	if result["cursor"] != "next-page" || result["hasMore"] != true {
		t.Fatalf("list_customers pagination = %#v", result)
	}
	customers, _ := result["customers"].([]any)
	if len(customers) != 1 {
		t.Fatalf("customers = %#v", result["customers"])
	}
	customer, _ := customers[0].(map[string]any)
	if customer["uuid"] != "cus-1" || customer["externalId"] != "ext-1" || customer["dataSourceUuid"] != "ds-1" ||
		customer["name"] != "Ada" || customer["email"] != "ada@example.com" || customer["status"] != "Active" ||
		customer["company"] != "Analytical Engines" || customer["country"] != "GB" || customer["state"] != "London" ||
		customer["city"] != "London" || customer["customerSince"] != "2021-01-01T00:00:00Z" ||
		customer["mrr"] != float64(1234) || customer["arr"] != float64(14808) || customer["currency"] != "USD" ||
		customer["chartmogulUrl"] != "https://app.chartmogul.com/cus-1" ||
		customer["billingSystemUrl"] != "https://billing.example.com/cus-1" {
		t.Fatalf("customer = %#v", customer)
	}
	if ids, _ := customer["externalIds"].([]string); len(ids) != 2 || ids[1] != "ext-2" {
		t.Fatalf("externalIds = %#v", customer["externalIds"])
	}
	if uuids, _ := customer["dataSourceUuids"].([]string); len(uuids) != 1 || uuids[0] != "ds-1" {
		t.Fatalf("dataSourceUuids = %#v", customer["dataSourceUuids"])
	}

	status, body = http.StatusOK, `{"uuid":"cus-1","external_id":"ext-1","mrr":10}`
	result = execute("chartmogul.get_customer", map[string]any{"customerUuid": "cus 1"})
	if lastRequest.URL.EscapedPath() != "/v1/customers/cus%201" {
		t.Fatalf("get_customer path = %s", lastRequest.URL.EscapedPath())
	}
	customer, _ = result["customer"].(map[string]any)
	if customer["uuid"] != "cus-1" || customer["mrr"] != float64(10) || customer["email"] != nil {
		t.Fatalf("get_customer = %#v", customer)
	}

	status, body = http.StatusOK, `{
		"entries": [{
			"uuid": "con-1",
			"customer_uuid": "cus-1",
			"customer_external_id": "ext-1",
			"data_source_uuid": "ds-1",
			"external_id": "cext-1",
			"first_name": "Ada",
			"last_name": "Lovelace",
			"title": "Engineer",
			"email": "ada@example.com",
			"phone": "+1",
			"linked_in": "https://linkedin.example/ada",
			"twitter": "https://x.example/ada",
			"position": 2
		}],
		"cursor": null,
		"has_more": false
	}`
	result = execute("chartmogul.list_contacts", map[string]any{
		"email":              "ada@example.com",
		"customerExternalId": "ext-1",
		"customerUuid":       "cus-1",
		"dataSourceUuid":     "ds-1",
		"perPage":            10,
	})
	for name, want := range map[string]string{
		"email":                "ada@example.com",
		"customer_external_id": "ext-1",
		"customer_uuid":        "cus-1",
		"data_source_uuid":     "ds-1",
		"per_page":             "10",
	} {
		if got := lastQuery.Get(name); got != want {
			t.Fatalf("list_contacts %s = %q, want %q", name, got, want)
		}
	}
	if lastQuery.Has("cursor") {
		t.Fatalf("list_contacts sent an empty cursor: %s", lastQuery.Encode())
	}
	if result["cursor"] != nil || result["hasMore"] != false {
		t.Fatalf("list_contacts pagination = %#v", result)
	}
	contacts, _ := result["contacts"].([]any)
	if len(contacts) != 1 {
		t.Fatalf("contacts = %#v", result["contacts"])
	}
	contact, _ := contacts[0].(map[string]any)
	if contact["uuid"] != "con-1" || contact["customerUuid"] != "cus-1" ||
		contact["customerExternalId"] != "ext-1" || contact["dataSourceUuid"] != "ds-1" ||
		contact["externalId"] != "cext-1" || contact["firstName"] != "Ada" || contact["lastName"] != "Lovelace" ||
		contact["title"] != "Engineer" || contact["email"] != "ada@example.com" || contact["phone"] != "+1" ||
		contact["linkedIn"] != "https://linkedin.example/ada" || contact["twitter"] != "https://x.example/ada" ||
		contact["position"] != 2 {
		t.Fatalf("contact = %#v", contact)
	}
}

func TestChartMogulExecutorCredentialErrors(t *testing.T) {
	t.Parallel()

	executor := NewChartMogulExecutor()
	for name, credentials := range map[string]string{
		"missing":   "",
		"not json":  "secret",
		"empty key": `{"apiKey":"  "}`,
		"no key":    `{}`,
	} {
		t.Run(name, func(t *testing.T) {
			_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID:    "chartmogul.get_account",
				Credentials: credentials,
			})
			providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")

			var runtimeError *contract.RuntimeError
			if errors.As(err, &runtimeError) && runtimeError.Status != http.StatusUnprocessableEntity {
				t.Fatalf("status = %d, want 422", runtimeError.Status)
			}
		})
	}
}

func TestChartMogulExecutorInputValidation(t *testing.T) {
	t.Parallel()

	executor := NewChartMogulExecutor()
	cases := []struct {
		name   string
		action string
		input  map[string]any
	}{
		{"missing customer uuid", "chartmogul.get_customer", map[string]any{}},
		{"empty customer uuid", "chartmogul.get_customer", map[string]any{"customerUuid": "  "}},
		{"per page below range", "chartmogul.list_customers", map[string]any{"perPage": 0}},
		{"per page above range", "chartmogul.list_contacts", map[string]any{"perPage": 201}},
		{"per page not a number", "chartmogul.list_customers", map[string]any{"perPage": "5"}},
		{"include not an array", "chartmogul.get_account", map[string]any{"include": "churn_recognition"}},
		{"include empty array", "chartmogul.get_account", map[string]any{"include": []any{}}},
		{"include non-string", "chartmogul.get_account", map[string]any{"include": []any{1}}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID:    tc.action,
				Input:       tc.input,
				Credentials: chartMogulTestCredentials,
			})
			providertest.AssertRuntimeCode(t, err, "invalid_input")
		})
	}

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "chartmogul.unknown",
		Credentials: chartMogulTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, "action_not_found")
}

func TestChartMogulExecutorUpstreamErrors(t *testing.T) {
	t.Parallel()

	status := http.StatusOK
	body := "{}"
	server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(status)
		_, _ = io.WriteString(w, body)
	})
	executor := NewChartMogulExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	cases := []struct {
		name        string
		action      string
		status      int
		body        string
		wantCode    string
		wantStatus  int
		wantMessage string
	}{
		{
			name:       "upstream server error",
			action:     "chartmogul.get_account",
			status:     http.StatusInternalServerError,
			body:       `{"message":"boom"}`,
			wantCode:   "provider_error",
			wantStatus: http.StatusBadGateway,
		},
		{
			name:       "rate limited",
			action:     "chartmogul.list_customers",
			status:     http.StatusTooManyRequests,
			body:       `{"message":"slow down"}`,
			wantCode:   "rate_limited",
			wantStatus: http.StatusTooManyRequests,
		},
		{
			name:       "upstream unauthorized",
			action:     "chartmogul.list_sources",
			status:     http.StatusUnauthorized,
			body:       `{"message":"bad key"}`,
			wantCode:   "provider_error",
			wantStatus: http.StatusBadGateway,
		},
		{
			name:       "customer not found is invalid input",
			action:     "chartmogul.get_customer",
			status:     http.StatusNotFound,
			body:       `{"message":"no such customer"}`,
			wantCode:   "invalid_input",
			wantStatus: http.StatusUnprocessableEntity,
		},
		{
			name:       "list not found stays a provider error",
			action:     "chartmogul.list_contacts",
			status:     http.StatusNotFound,
			body:       `{"message":"missing"}`,
			wantCode:   "provider_error",
			wantStatus: http.StatusNotFound,
		},
		{
			name:        "joined error list",
			action:      "chartmogul.list_customers",
			status:      http.StatusBadRequest,
			body:        `{"errors":["first","second"]}`,
			wantCode:    "provider_error",
			wantStatus:  http.StatusBadRequest,
			wantMessage: "first, second",
		},
		{
			name:        "plain text error",
			action:      "chartmogul.get_account",
			status:      http.StatusBadGateway,
			body:        "upstream exploded",
			wantCode:    "provider_error",
			wantStatus:  http.StatusBadGateway,
			wantMessage: "upstream exploded",
		},
		{
			name:       "invalid success json",
			action:     "chartmogul.get_account",
			status:     http.StatusOK,
			body:       "not json",
			wantCode:   "provider_error",
			wantStatus: http.StatusBadGateway,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			status, body = tc.status, tc.body
			input := map[string]any{}
			if tc.action == "chartmogul.get_customer" {
				input["customerUuid"] = "cus-1"
			}
			_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID:    tc.action,
				Input:       input,
				Credentials: chartMogulTestCredentials,
			})

			var runtimeError *contract.RuntimeError
			if !errors.As(err, &runtimeError) {
				t.Fatalf("error = %v, want contract.RuntimeError", err)
			}
			if runtimeError.Code != tc.wantCode || runtimeError.Status != tc.wantStatus {
				t.Fatalf("error = %#v, want code %q status %d", runtimeError, tc.wantCode, tc.wantStatus)
			}
			if tc.wantMessage != "" && runtimeError.Message != tc.wantMessage {
				t.Fatalf("message = %q, want %q", runtimeError.Message, tc.wantMessage)
			}
		})
	}
}
