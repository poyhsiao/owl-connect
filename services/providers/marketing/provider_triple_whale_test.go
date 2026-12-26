package marketing

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const tripleWhaleTestCredentials = `{"apiKey":"tw-secret"}`

func newTripleWhaleTestExecutor(t *testing.T, handler http.HandlerFunc) *tripleWhaleExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewTripleWhaleExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL+"/"
	return executor
}

func TestTripleWhaleActions(t *testing.T) {
	t.Parallel()

	cases := []struct {
		action   string
		input    map[string]any
		method   string
		wantPath string
		wantKey  string
	}{
		{"triple_whale.validate_api_key", nil, http.MethodGet, "/users/api-keys/me", "apiKey"},
		{"triple_whale.get_summary_page_data", map[string]any{"shopDomain": "demo.myshopify.com", "period": map[string]any{"start": "2026-01-01", "end": "2026-01-31"}}, http.MethodPost, "/summary-page/get-data", "metrics"},
		{"triple_whale.execute_custom_sql_query", map[string]any{"shopId": "s1", "query": "select 1", "period": map[string]any{"startDate": "2026-01-01", "endDate": "2026-01-31"}}, http.MethodPost, "/orcabase/api/sql", "data"},
		{"triple_whale.get_customer_journey_attribution_data", map[string]any{"shop": "demo", "startDate": "2026-01-01", "endDate": "2026-01-31"}, http.MethodPost, "/attribution/get-orders-with-journeys-v2", "ordersWithJourneys"},
	}

	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			t.Parallel()
			executor := newTripleWhaleTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method != tc.method || r.URL.Path != tc.wantPath {
					t.Errorf("request = %s %s, want %s %s", r.Method, r.URL.Path, tc.method, tc.wantPath)
				}
				if got := r.Header.Get("x-api-key"); got != "tw-secret" {
					t.Errorf("x-api-key = %q", got)
				}
				if tc.action == "triple_whale.get_summary_page_data" {
					var body map[string]any
					if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
						t.Errorf("body decode: %v", err)
					}
					period, _ := body["period"].(map[string]any)
					if body["shopDomain"] != "demo.myshopify.com" || period["start"] != "2026-01-01" {
						t.Errorf("body = %v", body)
					}
				}
				_, _ = w.Write([]byte(`{"description":"demo","metrics":[{"name":"revenue"}],"success":true,"data":[{"a":1}],"ordersWithJourneys":[{"orderId":1}],"count":1,"totalForRange":1}`))
			})
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Credentials: tripleWhaleTestCredentials, Input: tc.input,
			})
			if err != nil {
				t.Fatalf("Execute: %v", err)
			}
			record := out.(map[string]any)
			if _, ok := record[tc.wantKey]; !ok {
				t.Fatalf("missing %q in %v", tc.wantKey, record)
			}
		})
	}
}

func TestTripleWhaleValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newTripleWhaleTestExecutor(t, func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"message":"tw-secret rejected"}`))
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "triple_whale.validate_api_key", Credentials: "bad"})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "triple_whale.get_summary_page_data", Credentials: tripleWhaleTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "triple_whale.execute_custom_sql_query", Credentials: tripleWhaleTestCredentials,
		Input: map[string]any{"shopId": "s1", "query": "select 1", "period": map[string]any{"startDate": "2026-01-01", "endDate": "2026-01-31"}},
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrProviderRequest.Code)
	if !strings.Contains(err.Error(), "[REDACTED]") || strings.Contains(err.Error(), "tw-secret") {
		t.Fatalf("secret leaked: %v", err)
	}

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "triple_whale.unknown", Credentials: tripleWhaleTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)
}
