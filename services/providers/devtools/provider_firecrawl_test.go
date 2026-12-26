package devtools

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

func firecrawlTestExecutor(t *testing.T, handler http.HandlerFunc) *firecrawlExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	return &firecrawlExecutor{client: server.Client(), baseURL: server.URL}
}

func firecrawlExecute(e *firecrawlExecutor, action string, input map[string]any) (any, error) {
	return e.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    action,
		Input:       input,
		Credentials: `{"apiKey":"fc-secret"}`,
	})
}

func TestFirecrawlExecutorActions(t *testing.T) {
	t.Parallel()
	var method, path, query, auth string
	var body map[string]any
	e := firecrawlTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		method, path, query, auth = r.Method, r.URL.EscapedPath(), r.URL.RawQuery, r.Header.Get("Authorization")
		if method == http.MethodPost {
			_ = json.NewDecoder(r.Body).Decode(&body)
		}
		_, _ = w.Write([]byte(`{"success":true,"data":{"id":"job1"}}`))
	})

	out, err := firecrawlExecute(e, "firecrawl.scrape", map[string]any{"url": "https://example.com", "timeout": 5000})
	if err != nil || method != http.MethodPost || path != "/v2/scrape" || auth != "Bearer fc-secret" || body["timeout"] != float64(5000) {
		t.Fatalf("scrape: %v %s %s %s %#v", err, method, path, auth, body)
	}
	if out.(map[string]any)["success"] != true {
		t.Fatalf("out = %#v", out)
	}

	_, err = firecrawlExecute(e, "firecrawl.batch_scrape", map[string]any{"urls": []any{"https://example.com"}})
	if err != nil || path != "/v2/batch/scrape" {
		t.Fatalf("batch_scrape: %v %s", err, path)
	}

	_, err = firecrawlExecute(e, "firecrawl.crawl", map[string]any{"url": "https://example.com", "scrapeOptions_formats": []any{"markdown"}})
	if err != nil || path != "/v2/crawl" || body["scrapeOptions"].(map[string]any)["formats"] == nil || body["scrapeOptions_formats"] != nil {
		t.Fatalf("crawl: %v %s %#v", err, path, body)
	}

	_, err = firecrawlExecute(e, "firecrawl.crawl_v2", map[string]any{"url": "https://example.com"})
	if err != nil || path != "/v2/crawl" {
		t.Fatalf("crawl_v2: %v %s", err, path)
	}

	_, err = firecrawlExecute(e, "firecrawl.search", map[string]any{"query": "golang", "formats": []any{"markdown"}})
	if err != nil || path != "/v2/search" || body["scrapeOptions"].(map[string]any)["formats"] == nil {
		t.Fatalf("search: %v %s %#v", err, path, body)
	}

	_, err = firecrawlExecute(e, "firecrawl.credit_usage_get_historical", map[string]any{"byApiKey": true})
	if err != nil || path != "/v2/team/credit-usage/historical" || query != "byApiKey=true" {
		t.Fatalf("credit_usage_get_historical: %v %s %s", err, path, query)
	}

	cases := []struct {
		action string
		input  map[string]any
		method string
		path   string
	}{
		{"firecrawl.batch_scrape_get", map[string]any{"id": "j/1"}, http.MethodGet, "/v2/batch/scrape/j%2F1"},
		{"firecrawl.batch_scrape_get_errors", map[string]any{"id": "j1"}, http.MethodGet, "/v2/batch/scrape/j1/errors"},
		{"firecrawl.batch_scrape_cancel", map[string]any{"id": "j1"}, http.MethodDelete, "/v2/batch/scrape/j1"},
		{"firecrawl.crawl_get", map[string]any{"id": "j1"}, http.MethodGet, "/v2/crawl/j1"},
		{"firecrawl.get_the_status_of_a_crawl_job", map[string]any{"id": "j1"}, http.MethodGet, "/v2/crawl/j1"},
		{"firecrawl.crawl_get_errors", map[string]any{"id": "j1"}, http.MethodGet, "/v2/crawl/j1/errors"},
		{"firecrawl.crawl_cancel", map[string]any{"id": "j1"}, http.MethodDelete, "/v2/crawl/j1"},
		{"firecrawl.crawl_delete", map[string]any{"id": "j1"}, http.MethodDelete, "/v2/crawl/j1"},
		{"firecrawl.crawl_list_active", nil, http.MethodGet, "/v2/crawl/active"},
		{"firecrawl.crawl_params_preview", map[string]any{"url": "https://example.com", "prompt": "links"}, http.MethodPost, "/v2/crawl/params-preview"},
		{"firecrawl.extract", map[string]any{"urls": []any{"https://example.com"}}, http.MethodPost, "/v2/extract"},
		{"firecrawl.extract_get", map[string]any{"id": "j1"}, http.MethodGet, "/v2/extract/j1"},
		{"firecrawl.map_multiple_urls_based_on_options", map[string]any{"url": "https://example.com"}, http.MethodPost, "/v2/map"},
		{"firecrawl.start_agent", map[string]any{"prompt": "find"}, http.MethodPost, "/v2/agent"},
		{"firecrawl.get_agent_status", map[string]any{"id": "j1"}, http.MethodGet, "/v2/agent/j1"},
		{"firecrawl.agent_cancel", map[string]any{"id": "j1"}, http.MethodDelete, "/v2/agent/j1"},
		{"firecrawl.deep_research", map[string]any{"query": "topic"}, http.MethodPost, "/v1/deep-research"},
		{"firecrawl.get_deep_research_status", map[string]any{"id": "j1"}, http.MethodGet, "/v1/deep-research/j1"},
		{"firecrawl.llms_txt_generate", map[string]any{"url": "https://example.com"}, http.MethodPost, "/v1/llmstxt"},
		{"firecrawl.llms_txt_get", map[string]any{"id": "j1"}, http.MethodGet, "/v1/llmstxt/j1"},
		{"firecrawl.queue_get", nil, http.MethodGet, "/v2/team/queue-status"},
		{"firecrawl.credit_usage_get", nil, http.MethodGet, "/v2/team/credit-usage"},
		{"firecrawl.token_usage_get", nil, http.MethodGet, "/v2/team/token-usage"},
		{"firecrawl.token_usage_get_historical", map[string]any{"byApiKey": false}, http.MethodGet, "/v2/team/token-usage/historical"},
	}
	for _, tc := range cases {
		if _, err := firecrawlExecute(e, tc.action, tc.input); err != nil || method != tc.method || path != tc.path {
			t.Fatalf("%s: %v %s %s (want %s %s)", tc.action, err, method, path, tc.method, tc.path)
		}
	}
}

func TestFirecrawlExecutorValidation(t *testing.T) {
	t.Parallel()
	e := firecrawlTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected upstream request: %s", r.URL)
	})
	_, err := firecrawlExecute(e, "firecrawl.unknown", nil)
	providertest.AssertRuntimeCode(t, err, "action_not_found")
	for _, tc := range []struct {
		action string
		input  map[string]any
	}{
		{"firecrawl.scrape", map[string]any{"timeout": 500}},
		{"firecrawl.scrape", map[string]any{"proxy": "invalid"}},
		{"firecrawl.batch_scrape", map[string]any{}},
		{"firecrawl.crawl", map[string]any{}},
		{"firecrawl.crawl_get", map[string]any{"id": ""}},
		{"firecrawl.search", map[string]any{}},
		{"firecrawl.start_agent", map[string]any{}},
		{"firecrawl.deep_research", map[string]any{"query": ""}},
	} {
		_, err = firecrawlExecute(e, tc.action, tc.input)
		providertest.AssertRuntimeCode(t, err, "invalid_input")
	}
	bad := &firecrawlExecutor{client: http.DefaultClient, allowPrivateNetwork: false}
	_, err = bad.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "firecrawl.scrape",
		Input:       map[string]any{"url": "https://example.com"},
		Credentials: `{"apiKey":"k","baseUrl":"http://127.0.0.1:8080"}`,
	})
	providertest.AssertRuntimeCode(t, err, "invalid_input")
}

func TestFirecrawlExecutorErrorsAndRedaction(t *testing.T) {
	t.Parallel()
	e := firecrawlTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"error":"invalid fc-secret"}`))
	})
	_, err := firecrawlExecute(e, "firecrawl.queue_get", nil)
	providertest.RequireRuntimeStatus(t, err, "provider_error", 502)
	if strings.Contains(err.Error(), "fc-secret") {
		t.Fatalf("secret leaked: %v", err)
	}

	e429 := firecrawlTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"message":"slow down"}`))
	})
	_, err = firecrawlExecute(e429, "firecrawl.queue_get", nil)
	providertest.RequireRuntimeStatus(t, err, "rate_limited", 429)
}

func TestFirecrawlExecutorCredentialErrors(t *testing.T) {
	t.Parallel()
	e := firecrawlTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {})
	for _, credentials := range []string{"", "not-json", `{"apiKey":""}`} {
		_, err := e.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "firecrawl.queue_get", Credentials: credentials,
		})
		providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
	}
}
