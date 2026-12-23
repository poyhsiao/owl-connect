package productivity

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const baselinkerTestCredentials = `{"apiKey":"token-1"}`

func baselinkerTestExecutor(server *httptest.Server) *baselinkerExecutor {
	return &baselinkerExecutor{client: server.Client(), baseURL: server.URL}
}

func baselinkerExecute(executor *baselinkerExecutor, action string, input map[string]any, credentials string) (any, error) {
	return executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    action,
		Input:       input,
		Credentials: credentials,
	})
}

func TestBaselinkerActions(t *testing.T) {
	t.Parallel()
	var method, token, apiMethod string
	var parameters map[string]any
	response := `{"status":"SUCCESS","statuses":[{"id":1,"name":"New"}]}`
	server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		method, token = r.Method, r.Header.Get("X-BLToken")
		raw, _ := io.ReadAll(r.Body)
		form, _ := url.ParseQuery(string(raw))
		apiMethod = form.Get("method")
		_ = json.Unmarshal([]byte(form.Get("parameters")), &parameters)
		_, _ = io.WriteString(w, response)
	})
	executor := baselinkerTestExecutor(server)

	out, err := baselinkerExecute(executor, "baselinker.list_order_statuses", map[string]any{}, baselinkerTestCredentials)
	if err != nil {
		t.Fatalf("list statuses: %v", err)
	}
	if method != http.MethodPost || token != "token-1" || apiMethod != "getOrderStatusList" {
		t.Fatalf("request = %s token=%s method=%s", method, token, apiMethod)
	}
	record := out.(map[string]any)
	if _, ok := record["status"]; ok {
		t.Fatalf("status was not stripped: %#v", record)
	}
	if statuses, _ := record["statuses"].([]any); len(statuses) != 1 {
		t.Fatalf("out = %#v", record)
	}

	response = `{"status":"SUCCESS","products":{"1":{"id":1}}}`
	_, err = baselinkerExecute(executor, "baselinker.list_inventory_products", map[string]any{
		"inventory_id": float64(7), "page": float64(2), "filter_sort": "id ASC",
	}, baselinkerTestCredentials)
	if err != nil {
		t.Fatalf("list products: %v", err)
	}
	if apiMethod != "getInventoryProductsList" || parameters["inventory_id"] != float64(7) ||
		parameters["page"] != float64(2) || parameters["filter_sort"] != "id ASC" {
		t.Fatalf("method = %s parameters = %#v", apiMethod, parameters)
	}
}

func TestBaselinkerIdentity(t *testing.T) {
	t.Parallel()
	server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, `{"status":"SUCCESS","statuses":[]}`)
	})
	executor := baselinkerTestExecutor(server)
	identity, err := executor.QueryIdentity(context.Background(), baselinkerTestCredentials)
	if err != nil || identity != "baselinker" {
		t.Fatalf("identity = %q err = %v", identity, err)
	}

	server = providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, `{"status":"ERROR","error_code":"ERROR_TOKEN","error_message":"invalid token"}`)
	})
	executor = baselinkerTestExecutor(server)
	_, err = executor.QueryIdentity(context.Background(), baselinkerTestCredentials)
	providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
}

func TestBaselinkerInvalidInput(t *testing.T) {
	t.Parallel()
	executor := baselinkerTestExecutor(providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected upstream call")
	}))
	for _, test := range []struct {
		action string
		input  map[string]any
	}{
		{"baselinker.list_inventory_products", map[string]any{}},
		{"baselinker.list_inventory_products", map[string]any{"inventory_id": float64(0)}},
		{"baselinker.list_inventory_products", map[string]any{"inventory_id": "7"}},
	} {
		_, err := baselinkerExecute(executor, test.action, test.input, baselinkerTestCredentials)
		providertest.AssertRuntimeCode(t, err, "invalid_input")
	}

	_, err := baselinkerExecute(executor, "baselinker.unknown", map[string]any{}, baselinkerTestCredentials)
	providertest.AssertRuntimeCode(t, err, "action_not_found")
}

func TestBaselinkerUpstreamErrors(t *testing.T) {
	t.Parallel()
	status := http.StatusOK
	response := `{"status":"ERROR","error_code":"ERROR","error_message":"boom"}`
	server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(status)
		_, _ = io.WriteString(w, response)
	})
	executor := baselinkerTestExecutor(server)

	_, err := baselinkerExecute(executor, "baselinker.list_orders", map[string]any{}, baselinkerTestCredentials)
	providertest.AssertRuntimeCode(t, err, "provider_error")

	response = `{"status":"ERROR","error_code":"ERROR_LIMIT","error_message":"too many requests"}`
	_, err = baselinkerExecute(executor, "baselinker.list_orders", map[string]any{}, baselinkerTestCredentials)
	providertest.AssertRuntimeCode(t, err, "rate_limited")

	response = `{"status":"ERROR","error_code":"ERROR_PARAM","error_message":"bad parameter"}`
	_, err = baselinkerExecute(executor, "baselinker.list_orders", map[string]any{}, baselinkerTestCredentials)
	providertest.AssertRuntimeCode(t, err, "invalid_input")

	status = http.StatusInternalServerError
	response = `{"status":"SUCCESS"}`
	_, err = baselinkerExecute(executor, "baselinker.list_orders", map[string]any{}, baselinkerTestCredentials)
	providertest.AssertRuntimeCode(t, err, "provider_error")

	status = http.StatusOK
	response = `not json`
	_, err = baselinkerExecute(executor, "baselinker.list_orders", map[string]any{}, baselinkerTestCredentials)
	providertest.AssertRuntimeCode(t, err, "provider_error")
}

func TestBaselinkerCredentialErrors(t *testing.T) {
	t.Parallel()
	executor := baselinkerTestExecutor(providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected upstream call")
	}))
	for _, credentials := range []string{"", "not-json", `{}`, `{"apiKey":" "}`} {
		_, err := baselinkerExecute(executor, "baselinker.list_order_statuses", map[string]any{}, credentials)
		providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
	}
}
