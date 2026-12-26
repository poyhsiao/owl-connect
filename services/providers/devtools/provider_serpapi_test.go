package devtools

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const serpapiTestCredentials = `{"apiKey":"serpapi-secret"}`

func newSerpapiTestExecutor(t *testing.T, handler http.HandlerFunc) *serpapiExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewSerpapiExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestSerpapiActions(t *testing.T) {
	t.Parallel()

	cases := []struct {
		action, engine, resultsKey string
	}{
		{"serpapi.google_search", "google", "organic_results"},
		{"serpapi.google_news_search", "google_news", "news_results"},
		{"serpapi.google_maps_search", "google_maps", "local_results"},
	}
	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			t.Parallel()
			executor := newSerpapiTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path != "/search.json" || r.URL.Query().Get("engine") != tc.engine || r.URL.Query().Get("api_key") != "serpapi-secret" || r.URL.Query().Get("q") != "coffee" {
					t.Errorf("request = %s", r.URL.String())
				}
				_, _ = w.Write([]byte(`{"search_metadata":{"status":"Success"},"search_parameters":{},"search_information":{},"` + tc.resultsKey + `":[{"title":"Coffee"}]}`))
			})
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Credentials: serpapiTestCredentials, Input: map[string]any{"q": "coffee"},
			})
			if err != nil {
				t.Fatalf("Execute: %v", err)
			}
			if len(out.(map[string]any)[tc.resultsKey].([]any)) != 1 {
				t.Fatalf("output = %#v", out)
			}
		})
	}
}

func TestSerpapiValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newSerpapiTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"error":"serpapi-secret rejected","search_metadata":{"status":"Error"}}`))
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "serpapi.google_search", Credentials: `bad`})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "serpapi.google_search", Credentials: serpapiTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "serpapi.google_search", Credentials: serpapiTestCredentials, Input: map[string]any{"q": "coffee"}})
	if err == nil || strings.Contains(err.Error(), "serpapi-secret") || !strings.Contains(err.Error(), "[REDACTED]") {
		t.Fatalf("error = %v, want redacted upstream error", err)
	}

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "serpapi.unknown", Credentials: serpapiTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)

	limited := newSerpapiTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"error":"slow down"}`))
	})
	_, err = limited.Execute(context.Background(), contract.ExecuteRequest{ActionID: "serpapi.google_search", Credentials: serpapiTestCredentials, Input: map[string]any{"q": "coffee"}})
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)
}
