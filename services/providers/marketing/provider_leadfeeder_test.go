package marketing

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

func TestLeadfeederExecutor(t *testing.T) {
	t.Parallel()

	type recorded struct {
		method, path, query, apiKey, body string
	}
	var last recorded
	server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		last = recorded{r.Method, r.URL.Path, r.URL.RawQuery, r.Header.Get("X-Api-Key"), string(raw)}
		w.Header().Set("content-type", "application/json")
		_, _ = io.WriteString(w, `{"data":{"id":"c1"}}`)
	})
	executor := NewLeadfeederExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	credentials := `{"apiKey":"lf-secret"}`

	for _, tc := range []struct {
		action, method, path, query string
		input                       map[string]any
	}{
		{"leadfeeder.get_current_user", http.MethodGet, "/v1/users/me", "", nil},
		{"leadfeeder.list_accounts", http.MethodGet, "/v1/accounts", "account_id=a1", map[string]any{"accountId": "a1"}},
		{"leadfeeder.get_company", http.MethodGet, "/v1/companies/c1", "account_id=a1&include=visits", map[string]any{"companyId": "c1", "accountId": "a1", "include": "visits"}},
		{"leadfeeder.get_companies", http.MethodGet, "/v1/companies", "ids=c1%2Cc2", map[string]any{"companyIds": []any{"c1", "c2"}}},
		{"leadfeeder.enrich_ip", http.MethodGet, "/v1/ip/enrich", "ip=203.0.113.10", map[string]any{"ip": "203.0.113.10"}},
		{"leadfeeder.search_companies", http.MethodPost, "/v1/companies/search", "page%5Bsize%5D=10", map[string]any{"pageSize": float64(10), "searchTerms": []any{"acme"}}},
		{"leadfeeder.match_companies", http.MethodPost, "/v1/companies/match", "max_results_per_company=3", map[string]any{"maxResultsPerCompany": float64(3), "companies": []any{map[string]any{"companyName": "Acme"}}}},
	} {
		last = recorded{}
		if _, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: tc.action, Credentials: credentials, Input: tc.input,
		}); err != nil {
			t.Fatalf("%s: %v", tc.action, err)
		}
		if last.method != tc.method || last.path != tc.path || last.query != tc.query || last.apiKey != "lf-secret" {
			t.Fatalf("%s request = %#v", tc.action, last)
		}
	}

	var searchBody map[string]any
	_ = json.Unmarshal([]byte(last.body), &searchBody)
	if searchBody["companies"] == nil {
		t.Fatalf("match body = %s", last.body)
	}

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "leadfeeder.search_companies", Credentials: credentials,
	})
	providertest.AssertRuntimeCode(t, err, "invalid_input")

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "leadfeeder.get_company", Credentials: credentials,
	})
	providertest.AssertRuntimeCode(t, err, "invalid_input")

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "leadfeeder.match_companies", Credentials: credentials,
		Input: map[string]any{"companies": []any{map[string]any{"email": "a@example.com"}}},
	})
	providertest.AssertRuntimeCode(t, err, "invalid_input")

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "leadfeeder.list_accounts"})
	providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "leadfeeder.unknown", Credentials: credentials,
	})
	providertest.AssertRuntimeCode(t, err, "action_not_found")

	errorServer := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = io.WriteString(w, `{"errors":[{"title":"slow down lf-secret"}]}`)
	})
	executor.client, executor.baseURL = errorServer.Client(), errorServer.URL
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "leadfeeder.get_current_user", Credentials: credentials,
	})
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)
	if strings.Contains(err.Error(), "lf-secret") {
		t.Fatalf("secret leaked: %v", err)
	}
}
