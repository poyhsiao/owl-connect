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

const markettimeTestCredentials = `{"apiKey":"mt-secret","accountId":"R123"}`

func TestMarkettimeExecutorActions(t *testing.T) {
	t.Parallel()

	var lastRequest *http.Request
	var lastBody string
	status := http.StatusOK
	body := "{}"
	server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		lastRequest = r
		raw, _ := io.ReadAll(r.Body)
		lastBody = string(raw)
		w.WriteHeader(status)
		_, _ = io.WriteString(w, body)
	})

	executor := NewMarkettimeExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	execute := func(action string, credentials string, input map[string]any) (any, error) {
		t.Helper()

		return executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID:    action,
			Input:       input,
			Credentials: credentials,
		})
	}

	status, body = http.StatusOK, `{"success":true,"response":[{"item":"shirt"}],"total":1,"timeStamp":"2026-01-01"}`
	out, err := execute("markettime.list_items", markettimeTestCredentials, map[string]any{
		"offset": 0, "recordSize": 50, "sort": "item", "sortType": 1,
	})
	if err != nil {
		t.Fatalf("list_items: %v", err)
	}
	if lastRequest.Method != http.MethodGet || lastRequest.URL.Path != "/mtpublic/api/v1/R123/items" {
		t.Fatalf("list_items request = %s %s", lastRequest.Method, lastRequest.URL.Path)
	}
	if got := lastRequest.Header.Get("x-api-key"); got != "mt-secret" {
		t.Fatalf("x-api-key = %q", got)
	}
	if got := lastRequest.URL.Query().Get("recordSize"); got != "50" {
		t.Fatalf("recordSize query = %q", got)
	}
	result, _ := out.(map[string]any)
	if result["total"] != float64(1) || result["timestamp"] != "2026-01-01" {
		t.Fatalf("list_items result = %#v", result)
	}

	status, body = http.StatusOK, `{"success":true,"response":[{"name":"acme"}],"total":1,"timeStamp":"2026-01-02"}`
	out, err = execute("markettime.list_manufacturers", markettimeTestCredentials, map[string]any{"size": 10, "active": 1})
	if err != nil {
		t.Fatalf("list_manufacturers: %v", err)
	}
	if lastRequest.URL.Path != "/mtpublic/api/v1/R123/manufacturers" {
		t.Fatalf("list_manufacturers path = %s", lastRequest.URL.Path)
	}
	result, _ = out.(map[string]any)
	if result["timestamp"] != "2026-01-02" {
		t.Fatalf("list_manufacturers result = %#v", result)
	}

	status, body = http.StatusOK, `{"success":true,"timeStamp":"2026-01-03","response":{"data":[{"order":7}],"currentPage":2,"pageSize":10,"totalNumberOfPages":5,"totalNumberOfRecords":42}}`
	out, err = execute("markettime.search_orders", markettimeTestCredentials, map[string]any{
		"includeTotalCount": true, "excludeOrderDetails": false,
		"filterRequests": []any{map[string]any{"filterField": "status", "filterOperation": "EQ", "filterValue": "open"}},
	})
	if err != nil {
		t.Fatalf("search_orders: %v", err)
	}
	if lastRequest.Method != http.MethodPost || lastRequest.URL.Path != "/mtpublic/api/v2/R123/orders/search" {
		t.Fatalf("search_orders request = %s %s", lastRequest.Method, lastRequest.URL.Path)
	}
	if lastRequest.URL.Query().Get("includeTotalCount") != "true" || strings.Contains(lastBody, "includeTotalCount") {
		t.Fatalf("search_orders query/body = %s / %s", lastRequest.URL.RawQuery, lastBody)
	}
	result, _ = out.(map[string]any)
	if result["totalNumberOfRecords"] != float64(42) || result["currentPage"] != float64(2) {
		t.Fatalf("search_orders result = %#v", result)
	}

	status, body = http.StatusUnauthorized, `{"error":{"message":"invalid x-api-key mt-secret"}}`
	_, err = execute("markettime.list_items", markettimeTestCredentials, nil)
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
	if strings.Contains(err.Error(), "mt-secret") {
		t.Fatalf("credential leaked in error: %v", err)
	}

	status, body = http.StatusTooManyRequests, `{"message":"slow down"}`
	_, err = execute("markettime.list_items", markettimeTestCredentials, nil)
	providertest.AssertRuntimeCode(t, err, "rate_limited")

	_, err = execute("markettime.list_items", `{}`, nil)
	providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")

	_, err = execute("markettime.list_items", `{"apiKey":"k","accountId":"R123/../evil"}`, nil)
	providertest.AssertRuntimeCode(t, err, "invalid_input")

	_, err = execute("markettime.list_items", markettimeTestCredentials, map[string]any{"recordSize": 999})
	providertest.AssertRuntimeCode(t, err, "invalid_input")

	_, err = execute("markettime.unknown", markettimeTestCredentials, nil)
	providertest.AssertRuntimeCode(t, err, "action_not_found")
}
