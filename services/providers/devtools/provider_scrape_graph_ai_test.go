package devtools

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const scrapeGraphAITestCredentials = `{"apiKey":"sgai-secret"}`

func newScrapeGraphAITestExecutor(t *testing.T, handler http.HandlerFunc) *scrapeGraphAIExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewScrapeGraphAIExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestScrapeGraphAIActions(t *testing.T) {
	t.Parallel()

	executor := newScrapeGraphAITestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("SGAI-APIKEY") != "sgai-secret" {
			t.Errorf("SGAI-APIKEY = %s", r.Header.Get("SGAI-APIKEY"))
		}
		switch r.URL.Path {
		case "/api/scrape", "/api/extract", "/api/search":
			if r.Method != http.MethodPost {
				t.Errorf("method = %s", r.Method)
			}
			_, _ = w.Write([]byte(`{"result":{"ok":true}}`))
		case "/api/history":
			if r.URL.Query().Get("page") != "2" {
				t.Errorf("query = %s", r.URL.RawQuery)
			}
			_, _ = w.Write([]byte(`{"items":[]}`))
		case "/api/history/h1":
			_, _ = w.Write([]byte(`{"id":"h1"}`))
		case "/api/credits":
			_, _ = w.Write([]byte(`{"remaining":10}`))
		default:
			t.Errorf("unexpected path %s", r.URL.Path)
		}
	})

	for _, tc := range []struct {
		action string
		input  map[string]any
	}{
		{"scrape_graph_ai.scrape", map[string]any{"url": "https://example.com", "formats": []any{"markdown"}}},
		{"scrape_graph_ai.extract", map[string]any{"prompt": "title", "url": "https://example.com"}},
		{"scrape_graph_ai.search", map[string]any{"query": "news"}},
		{"scrape_graph_ai.list_history", map[string]any{"page": 2}},
		{"scrape_graph_ai.get_history", map[string]any{"id": "h1"}},
		{"scrape_graph_ai.get_credits", nil},
	} {
		out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: tc.action, Credentials: scrapeGraphAITestCredentials, Input: tc.input,
		})
		if err != nil {
			t.Fatalf("%s: %v", tc.action, err)
		}
		if out == nil {
			t.Fatalf("%s returned nil", tc.action)
		}
	}
}

func TestScrapeGraphAIValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newScrapeGraphAITestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"error":{"message":"bad sgai-secret"}}`))
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "scrape_graph_ai.get_credits", Credentials: `bad`,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "scrape_graph_ai.extract", Credentials: scrapeGraphAITestCredentials,
		Input: map[string]any{"prompt": "title", "url": "https://example.com", "html": "<p>"},
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "scrape_graph_ai.search", Credentials: scrapeGraphAITestCredentials,
		Input: map[string]any{"query": "x", "schema": map[string]any{}},
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "scrape_graph_ai.get_credits", Credentials: scrapeGraphAITestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrProviderRequest.Code)
	if !strings.Contains(err.Error(), "[REDACTED]") || strings.Contains(err.Error(), "sgai-secret") {
		t.Fatalf("secret leaked: %v", err)
	}

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "scrape_graph_ai.unknown", Credentials: scrapeGraphAITestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)
}
