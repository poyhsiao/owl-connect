package devtools

import (
	"app/services/contract"
	"app/services/providers/providertest"
	"context"
	"io"
	"net/http"
	"net/url"
	"testing"
)

func scrapflyTestExecutor(t *testing.T, handler http.HandlerFunc) *scrapflyExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewScrapflyExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	return executor
}

func TestScrapflyExecutorScrape(t *testing.T) {
	t.Parallel()
	var lastMethod string
	var lastQuery url.Values
	executor := scrapflyTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		lastMethod, lastQuery = r.Method, r.URL.Query()
		w.Header().Set("x-scrapfly-api-cost", "5")
		w.Header().Set("x-scrapfly-reject-code", "NONE")
		_, _ = io.WriteString(w, `{"result":{"content":"hello","status_code":200,"format":"text"},"config":{"render_js":false},"context":{}}`)
	})

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "scrapfly.scrape",
		Input: map[string]any{
			"url":       "https://example.com",
			"render_js": true,
			"headers":   map[string]any{"X-Test": "yes"},
			"tags":      []any{"a", "b"},
			"timeout":   float64(5000),
		},
		Credentials: `{"apiKey":"secret"}`,
	})
	if err != nil {
		t.Fatalf("execute: %v", err)
	}
	if lastMethod != http.MethodGet {
		t.Fatalf("method = %s", lastMethod)
	}
	for name, want := range map[string]string{
		"key":             "secret",
		"url":             "https://example.com",
		"render_js":       "true",
		"headers[X-Test]": "yes",
		"timeout":         "5000",
	} {
		if got := lastQuery.Get(name); got != want {
			t.Fatalf("%s = %q, want %q", name, got, want)
		}
	}
	if tags := lastQuery["tags[]"]; len(tags) != 2 || tags[0] != "a" || tags[1] != "b" {
		t.Fatalf("tags = %#v", tags)
	}
	result := out.(map[string]any)
	if result["result"].(map[string]any)["content"] != "hello" {
		t.Fatalf("result = %#v", result)
	}
	metadata := result["metadata"].(map[string]any)
	if metadata["api_cost"] != 5 || metadata["reject_code"] != "NONE" {
		t.Fatalf("metadata = %#v", metadata)
	}
}

func TestScrapflyExecutorMonitoringMetrics(t *testing.T) {
	t.Parallel()
	var lastPath string
	var lastQuery url.Values
	executor := scrapflyTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		lastPath, lastQuery = r.URL.Path, r.URL.Query()
		_, _ = io.WriteString(w, `{"account":{"scrape_count":10}}`)
	})

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "scrapfly.get_monitoring_metrics",
		Input:       map[string]any{"aggregation": "account", "period": "last24h", "group_subdomain": true},
		Credentials: `{"apiKey":"secret"}`,
	})
	if err != nil {
		t.Fatalf("execute: %v", err)
	}
	if lastPath != "/scrape/monitoring/metrics" || lastQuery.Get("period") != "last24h" || lastQuery.Get("group_subdomain") != "true" {
		t.Fatalf("request = %s %#v", lastPath, lastQuery)
	}
	if out.(map[string]any)["metrics"].(map[string]any)["account"] == nil {
		t.Fatalf("output = %#v", out)
	}
}

func TestScrapflyExecutorInputValidation(t *testing.T) {
	t.Parallel()
	executor := scrapflyTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected upstream call")
	})

	for _, input := range []map[string]any{
		{},
		{"url": "https://example.com", "method": "GET", "body": "payload"},
		{"url": "https://example.com", "body": "payload"},
		{"url": "https://example.com", "timeout": float64(500)},
		{"url": "https://example.com", "cache_ttl": float64(0)},
	} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID:    "scrapfly.scrape",
			Input:       input,
			Credentials: `{"apiKey":"secret"}`,
		})
		providertest.AssertRuntimeCode(t, err, "invalid_input")
	}

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "scrapfly.unknown", Credentials: `{"apiKey":"secret"}`})
	providertest.AssertRuntimeCode(t, err, "action_not_found")
}

func TestScrapflyExecutorUpstreamErrors(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name   string
		status int
		body   string
		code   string
	}{
		{"rate limited", http.StatusTooManyRequests, `{"message":"quota"}`, "rate_limited"},
		{"unauthorized", http.StatusUnauthorized, `{"message":"bad key"}`, "provider_error"},
		{"server error", http.StatusInternalServerError, `<!doctype html><html>boom</html>`, "provider_error"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			executor := scrapflyTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(test.status)
				_, _ = io.WriteString(w, test.body)
			})

			_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID:    "scrapfly.scrape",
				Input:       map[string]any{"url": "https://example.com"},
				Credentials: `{"apiKey":"secret"}`,
			})
			providertest.AssertRuntimeCode(t, err, test.code)
		})
	}
}

func TestScrapflyExecutorCredentialValidation(t *testing.T) {
	t.Parallel()
	executor := scrapflyTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected upstream call")
	})

	for _, credentials := range []string{"", "not-json", `{}`, `{"apiKey":" "}`} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID:    "scrapfly.get_monitoring_metrics",
			Credentials: credentials,
		})
		providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
	}
}
