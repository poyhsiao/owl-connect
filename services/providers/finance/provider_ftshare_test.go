package finance

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

func ftshareTestExecutor(t *testing.T, handler http.HandlerFunc) *ftshareExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewFtshareExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	return executor
}

func ftshareExecute(executor *ftshareExecutor, action string, input map[string]any, credentials string) (any, error) {
	return executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    action,
		Input:       input,
		Credentials: credentials,
	})
}

func TestFtshareListCompanies(t *testing.T) {
	t.Parallel()
	var path, apiKey string
	var query map[string][]string
	executor := ftshareTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		path, apiKey, query = r.URL.Path, r.Header.Get("FTSHARE_API_KEY"), r.URL.Query()
		_, _ = io.WriteString(w, `{"code":200,"data":{"companies":["ACME"]}}`)
	})

	out, err := ftshareExecute(executor, "ftshare.list_companies", nil, `{"apiKey":"secret"}`)
	if err != nil {
		t.Fatalf("execute: %v", err)
	}
	if path != "/api/v1/market/data/company-list" || apiKey != "secret" {
		t.Fatalf("request = %s key=%q", path, apiKey)
	}
	if query["page"][0] != "1" || query["page_size"][0] != "50" {
		t.Fatalf("query = %#v", query)
	}
	if out.(map[string]any)["data"].(map[string]any)["companies"].([]any)[0] != "ACME" {
		t.Fatalf("output = %#v", out)
	}
}

func TestFtshareIncomeStatements(t *testing.T) {
	t.Parallel()
	var query map[string][]string
	executor := ftshareTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/market/data/finance/income" {
			t.Errorf("path = %s", r.URL.Path)
		}
		query = r.URL.Query()
		_, _ = io.WriteString(w, `{"code":200,"data":{}}`)
	})

	_, err := ftshareExecute(executor, "ftshare.get_income_statements", map[string]any{
		"stock_code":  "2330",
		"report_type": "h1",
	}, `{"apiKey":"secret"}`)
	if err != nil {
		t.Fatalf("execute: %v", err)
	}
	if query["report_type"][0] != "q2" || query["stock_code"][0] != "2330" {
		t.Fatalf("query = %#v", query)
	}
	if len(query["page"]) != 0 {
		t.Fatalf("unexpected default page = %#v", query)
	}
}

func TestFtshareValidationAndErrors(t *testing.T) {
	t.Parallel()
	executor := ftshareTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected upstream call")
	})
	_, err := ftshareExecute(executor, "ftshare.unknown", nil, `{"apiKey":"secret"}`)
	providertest.AssertRuntimeCode(t, err, "action_not_found")
	_, err = ftshareExecute(executor, "ftshare.list_companies", nil, `{}`)
	providertest.RequireRuntimeStatus(t, err, "connection_credential_invalid", http.StatusUnprocessableEntity)

	for _, test := range []struct {
		status int
		body   string
		code   string
	}{
		{http.StatusTooManyRequests, `{"code":429,"msg":"limit secret"}`, "rate_limited"},
		{http.StatusUnauthorized, `{"message":"bad key"}`, "provider_error"},
		{http.StatusOK, `{"code":400,"msg":"invalid stock"}`, "provider_error"},
		{http.StatusOK, `not json`, "provider_error"},
	} {
		executor := ftshareTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(test.status)
			_, _ = io.WriteString(w, test.body)
		})
		_, err := ftshareExecute(executor, "ftshare.list_companies", nil, `{"apiKey":"secret"}`)
		providertest.AssertRuntimeCode(t, err, test.code)
		if err != nil && strings.Contains(err.Error(), "secret") {
			t.Fatalf("secret leaked: %v", err)
		}
	}
}
