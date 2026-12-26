package devtools

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const scrapingdogTestCredentials = `{"apiKey":"dog-secret"}`

func newScrapingdogTestExecutor(t *testing.T, handler http.HandlerFunc) *scrapingdogExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewScrapingdogExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestScrapingdogActions(t *testing.T) {
	t.Parallel()

	executor := newScrapingdogTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("api_key") != "dog-secret" {
			t.Errorf("api_key = %s", r.URL.Query().Get("api_key"))
		}
		switch r.URL.Path {
		case "/scrape":
			w.Header().Set("content-type", "text/html")
			_, _ = w.Write([]byte(`<html>ok</html>`))
		case "/account":
			_, _ = w.Write([]byte(`{"remaining_credits":10}`))
		case "/google":
			if r.URL.Query().Get("nfpr") != "1" || r.URL.Query().Get("query") != "test" {
				t.Errorf("query = %s", r.URL.RawQuery)
			}
			_, _ = w.Write([]byte(`{"organic_results":[]}`))
		case "/google_maps":
			_, _ = w.Write([]byte(`{"places":[]}`))
		case "/google_maps/places":
			if r.URL.Query().Get("type") != "place" {
				t.Errorf("query = %s", r.URL.RawQuery)
			}
			_, _ = w.Write([]byte(`{"place":{}}`))
		case "/google_scholar":
			_, _ = w.Write([]byte(`{"organic_results":[]}`))
		default:
			t.Errorf("unexpected path %s", r.URL.Path)
		}
	})

	for _, tc := range []struct {
		action string
		input  map[string]any
		key    string
	}{
		{"scrapingdog.fetch_html", map[string]any{"url": "https://example.com"}, "html"},
		{"scrapingdog.get_account_usage", nil, "usage"},
		{"scrapingdog.google_search", map[string]any{"query": "test", "nfpr": true}, "data"},
		{"scrapingdog.google_maps_search", map[string]any{"query": "cafe"}, "data"},
		{"scrapingdog.google_maps_place", map[string]any{"dataId": "d1"}, "data"},
		{"scrapingdog.google_scholar_search", map[string]any{"query": "paper"}, "data"},
	} {
		out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: tc.action, Credentials: scrapingdogTestCredentials, Input: tc.input,
		})
		if err != nil {
			t.Fatalf("%s: %v", tc.action, err)
		}
		if out.(map[string]any)[tc.key] == nil {
			t.Fatalf("%s = %#v", tc.action, out)
		}
	}
}

func TestScrapingdogValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newScrapingdogTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusForbidden)
		_, _ = w.Write([]byte(`{"message":"bad dog-secret"}`))
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "scrapingdog.get_account_usage", Credentials: `bad`,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "scrapingdog.google_maps_place", Credentials: scrapingdogTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "scrapingdog.get_account_usage", Credentials: scrapingdogTestCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)
	if !strings.Contains(err.Error(), "[REDACTED]") || strings.Contains(err.Error(), "dog-secret") {
		t.Fatalf("secret leaked: %v", err)
	}

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "scrapingdog.unknown", Credentials: scrapingdogTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)
}
