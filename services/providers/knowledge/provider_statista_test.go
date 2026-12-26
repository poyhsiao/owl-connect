package knowledge

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const statistaTestCredentials = `{"apiKey":"statista-secret"}`

func newStatistaTestExecutor(t *testing.T, handler http.HandlerFunc) *statistaExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewStatistaExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestStatistaActions(t *testing.T) {
	t.Parallel()
	cases := []struct {
		action, path string
		input        map[string]any
		response     string
	}{
		{"statista.search_statistics", "/v1/search/statistics?q=revenue&size=2", map[string]any{"q": "revenue", "size": 2}, `{"items":[{"identifier":1,"title":"Revenue","subject":"Finance","is_premium":false,"link":"https://example.com"}],"total_count":1,"took":{}}`},
		{"statista.get_statistic", "/v1/data/statistic?id=7", map[string]any{"id": 7}, `{"identifier":7,"title":"Revenue","subject":"Finance","is_premium":false,"link":"https://example.com"}`},
		{"statista.search_market_insights_indicators", "/v1/search/market-insights/indicators?q=ev&size=1", map[string]any{"q": "ev", "size": 1}, `{"items":[{"identifier":"m1","title":"EV","subject":"Auto","link":"https://example.com"}],"total_count":1}`},
		{"statista.search_consumer_insights", "/v1/search/consumer-insights?q=coffee", map[string]any{"q": "coffee"}, `{"results":[{"question_id":"q1","indicator":"coffee","label":"Coffee","question_type":"single","total_answers":2,"answers_subset":[]}]}`},
	}
	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			t.Parallel()
			executor := newStatistaTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method != http.MethodGet || r.URL.RequestURI() != tc.path {
					t.Errorf("request = %s %s, want GET %s", r.Method, r.URL.RequestURI(), tc.path)
				}
				if r.Header.Get("x-api-key") != "statista-secret" {
					t.Errorf("x-api-key = %q", r.Header.Get("x-api-key"))
				}
				_, _ = w.Write([]byte(tc.response))
			})
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Credentials: statistaTestCredentials, Input: tc.input,
			})
			if err != nil {
				t.Fatalf("Execute: %v", err)
			}
			if out == nil {
				t.Fatalf("output = nil")
			}
		})
	}
}

func TestStatistaValidationAndErrors(t *testing.T) {
	t.Parallel()
	executor := newStatistaTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"message":"statista-secret rejected"}`))
	})
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "statista.search_statistics", Credentials: `bad`})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "statista.get_statistic", Credentials: statistaTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "statista.search_statistics", Credentials: statistaTestCredentials})
	if err == nil || strings.Contains(err.Error(), "statista-secret") || !strings.Contains(err.Error(), "[REDACTED]") {
		t.Fatalf("expected redacted upstream error, got %v", err)
	}
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "statista.unknown", Credentials: statistaTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)
}
