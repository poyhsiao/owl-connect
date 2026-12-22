package finance

import (
	"context"
	"io"
	"net/http"
	"net/url"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const adyenTestCredentials = `{"apiKey":"test-key","environment":"test"}`

func adyenTestExecutor(t *testing.T, handler http.HandlerFunc) *adyenExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewAdyenExecutor()
	executor.client = server.Client()
	executor.testURL = server.URL + "/v3"
	executor.liveURL = server.URL + "/v3"

	return executor
}

func adyenExecute(executor *adyenExecutor, action string, input map[string]any, credentials string) (any, error) {
	return executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    action,
		Input:       input,
		Credentials: credentials,
	})
}

func TestAdyenActions(t *testing.T) {
	t.Parallel()
	var lastPath, lastKey string
	var lastQuery url.Values
	executor := adyenTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		lastPath, lastQuery, lastKey = r.URL.Path, r.URL.Query(), r.Header.Get("x-api-key")
		switch r.URL.Path {
		case "/v3/me":
			_, _ = io.WriteString(w, `{"id":"cred-1","username":"user@example.com","active":true,"companyName":"Acme","roles":["Management API—Account read"]}`)
		case "/v3/companies":
			_, _ = io.WriteString(w, `{"data":[{"id":"c1","name":"Acme","status":"Active"}],"itemsTotal":1,"pagesTotal":1,"_links":{"next":"/v3/companies?pageNumber=2"}}`)
		case "/v3/companies/c1":
			_, _ = io.WriteString(w, `{"id":"c1","name":"Acme","status":"Active","reference":"ref"}`)
		case "/v3/companies/c1/merchants":
			_, _ = io.WriteString(w, `{"data":[{"id":"m1","name":"Shop","companyId":"c1"}],"itemsTotal":1,"pagesTotal":1}`)
		case "/v3/merchants":
			_, _ = io.WriteString(w, `{"data":[{"id":"m1","name":"Shop","companyId":"c1"}],"itemsTotal":1,"pagesTotal":1}`)
		case "/v3/merchants/m1":
			_, _ = io.WriteString(w, `{"id":"m1","name":"Shop","companyId":"c1","status":"Active"}`)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	})

	out, err := adyenExecute(executor, "adyen.get_api_credential", map[string]any{}, adyenTestCredentials)
	if err != nil {
		t.Fatalf("get_api_credential: %v", err)
	}
	if lastPath != "/v3/me" || lastKey != "test-key" {
		t.Fatalf("request = %s key=%q", lastPath, lastKey)
	}
	credential := out.(map[string]any)["credential"].(map[string]any)
	if credential["companyName"] != "Acme" || len(credential["roles"].([]string)) != 1 {
		t.Fatalf("credential = %#v", credential)
	}

	out, err = adyenExecute(executor, "adyen.list_companies", map[string]any{
		"pageNumber": float64(1),
		"pageSize":   float64(10),
	}, adyenTestCredentials)
	if err != nil {
		t.Fatalf("list_companies: %v", err)
	}
	if lastQuery.Get("pageNumber") != "1" || lastQuery.Get("pageSize") != "10" {
		t.Fatalf("query = %v", lastQuery)
	}
	companies := out.(map[string]any)["companies"].([]any)
	pagination := out.(map[string]any)["pagination"].(map[string]any)
	if len(companies) != 1 || pagination["itemsTotal"] != 1 || pagination["links"].(map[string]any)["next"] == nil {
		t.Fatalf("out = %#v", out)
	}

	if _, err := adyenExecute(executor, "adyen.get_company", map[string]any{"companyId": "c1"}, adyenTestCredentials); err != nil {
		t.Fatalf("get_company: %v", err)
	}
	if lastPath != "/v3/companies/c1" {
		t.Fatalf("path = %q", lastPath)
	}

	if _, err := adyenExecute(executor, "adyen.list_company_merchants", map[string]any{"companyId": "c1"}, adyenTestCredentials); err != nil {
		t.Fatalf("list_company_merchants: %v", err)
	}
	if _, err := adyenExecute(executor, "adyen.list_merchants", map[string]any{}, adyenTestCredentials); err != nil {
		t.Fatalf("list_merchants: %v", err)
	}
	out, err = adyenExecute(executor, "adyen.get_merchant", map[string]any{"merchantId": "m1"}, adyenTestCredentials)
	if err != nil {
		t.Fatalf("get_merchant: %v", err)
	}
	if out.(map[string]any)["merchant"].(map[string]any)["id"] != "m1" {
		t.Fatalf("out = %#v", out)
	}
}

func TestAdyenInputErrors(t *testing.T) {
	t.Parallel()
	executor := adyenTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected upstream call")
	})

	for _, test := range []struct {
		action string
		input  map[string]any
	}{
		{"adyen.get_company", map[string]any{}},
		{"adyen.get_merchant", map[string]any{"merchantId": "  "}},
		{"adyen.list_merchants", map[string]any{"pageNumber": "one"}},
	} {
		_, err := adyenExecute(executor, test.action, test.input, adyenTestCredentials)
		providertest.AssertRuntimeCode(t, err, "invalid_input")
	}

	_, err := adyenExecute(executor, "adyen.unknown", map[string]any{}, adyenTestCredentials)
	providertest.AssertRuntimeCode(t, err, "action_not_found")
}

func TestAdyenUpstreamErrors(t *testing.T) {
	t.Parallel()
	tests := []struct {
		status int
		body   string
		code   string
	}{
		{http.StatusTooManyRequests, `{"detail":"slow down"}`, "rate_limited"},
		{http.StatusUnauthorized, `{"detail":"denied"}`, "provider_error"},
		{http.StatusForbidden, `{"detail":"forbidden"}`, "provider_error"},
		{http.StatusBadRequest, `{"detail":"bad"}`, "provider_error"},
		{http.StatusNotFound, `{"detail":"missing"}`, "provider_error"},
		{http.StatusInternalServerError, `{"detail":"boom"}`, "provider_error"},
		{http.StatusOK, `{"data":"not-an-array"}`, "provider_error"},
		{http.StatusOK, `not json`, "provider_error"},
	}
	for _, test := range tests {
		executor := adyenTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(test.status)
			_, _ = io.WriteString(w, test.body)
		})

		_, err := adyenExecute(executor, "adyen.list_companies", map[string]any{}, adyenTestCredentials)
		providertest.AssertRuntimeCode(t, err, test.code)
	}
}

func TestAdyenCredentialErrors(t *testing.T) {
	t.Parallel()
	executor := adyenTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected upstream call")
	})

	for _, credentials := range []string{"", "not-json", `{}`, `{"apiKey":"key","environment":"prod"}`} {
		_, err := adyenExecute(executor, "adyen.get_api_credential", map[string]any{}, credentials)
		providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
	}
}
