package devtools

import (
	"app/services/contract"
	"app/services/providers/providertest"
	"context"
	"io"
	"net/http"
	"testing"
)

func scrapingbeeTestExecutor(t *testing.T, handler http.HandlerFunc) *scrapingbeeExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewScrapingbeeExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	return executor
}

func TestScrapingbeeExecutorFetchHtmlAndExtract(t *testing.T) {
	t.Parallel()
	paths := make(map[string]string)
	executor := scrapingbeeTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		paths[r.URL.RawQuery] = r.URL.Path
		if r.URL.Query().Get("api_key") != "secret" {
			t.Errorf("api_key = %q", r.URL.Query().Get("api_key"))
		}
		if r.URL.Query().Get("extract_rules") != "" && r.URL.Query().Get("extract_rules") != `{"title":"h1"}` {
			t.Errorf("extract_rules = %q", r.URL.Query().Get("extract_rules"))
		}
		w.Header().Set("content-type", "text/html")
		w.Header().Set("spb-cost", "1.5")
		if r.URL.Query().Get("extract_rules") != "" {
			_, _ = io.WriteString(w, `{"title":"Hello"}`)
			return
		}
		_, _ = io.WriteString(w, `<html>hello</html>`)
	})

	html, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "scrapingbee.fetch_html",
		Input:       map[string]any{"url": "https://example.com", "renderJs": true, "waitMs": float64(100)},
		Credentials: `{"apiKey":"secret"}`,
	})
	if err != nil {
		t.Fatalf("fetch: %v", err)
	}
	if html.(map[string]any)["html"] != `<html>hello</html>` || html.(map[string]any)["creditCost"] != 1.5 {
		t.Fatalf("html = %#v", html)
	}
	extracted, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "scrapingbee.extract_data",
		Input:       map[string]any{"url": "https://example.com", "extractRules": map[string]any{"title": "h1"}},
		Credentials: `{"apiKey":"secret"}`,
	})
	if err != nil {
		t.Fatalf("extract: %v", err)
	}
	if extracted.(map[string]any)["data"].(map[string]any)["title"] != "Hello" {
		t.Fatalf("extracted = %#v", extracted)
	}
	if len(paths) != 2 {
		t.Fatalf("requests = %#v", paths)
	}
}

func TestScrapingbeeExecutorUsage(t *testing.T) {
	t.Parallel()
	executor := scrapingbeeTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/usage" {
			t.Errorf("path = %s", r.URL.Path)
		}
		_, _ = io.WriteString(w, `{"max_api_credit":1000,"used_api_credit":10,"max_concurrency":5,"current_concurrency":1,"renewal_subscription_date":"2027-01-01"}`)
	})

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "scrapingbee.get_usage_stats",
		Credentials: `{"apiKey":"secret"}`,
	})
	if err != nil {
		t.Fatalf("execute: %v", err)
	}
	usage := out.(map[string]any)["usage"].(map[string]any)
	if usage["max_api_credit"] != 1000 || usage["renewal_subscription_date"] != "2027-01-01" {
		t.Fatalf("usage = %#v", usage)
	}
}

func TestScrapingbeeExecutorInputValidation(t *testing.T) {
	t.Parallel()
	executor := scrapingbeeTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected upstream call")
	})

	for _, test := range []struct {
		action string
		input  map[string]any
	}{
		{"scrapingbee.fetch_html", map[string]any{}},
		{"scrapingbee.fetch_html", map[string]any{"url": "https://example.com", "waitMs": float64(-1)}},
		{"scrapingbee.extract_data", map[string]any{"url": "https://example.com", "extractRules": "nope"}},
	} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID:    test.action,
			Input:       test.input,
			Credentials: `{"apiKey":"secret"}`,
		})
		providertest.AssertRuntimeCode(t, err, "invalid_input")
	}

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "scrapingbee.unknown", Credentials: `{"apiKey":"secret"}`})
	providertest.AssertRuntimeCode(t, err, "action_not_found")
}

func TestScrapingbeeExecutorUpstreamErrors(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name   string
		status int
		body   string
		code   string
	}{
		{"unauthorized", http.StatusUnauthorized, `{"message":"bad key"}`, "provider_error"},
		{"rate limited", http.StatusTooManyRequests, `{"message":"quota"}`, "rate_limited"},
		{"server error", http.StatusInternalServerError, `boom`, "provider_error"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			executor := scrapingbeeTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(test.status)
				_, _ = io.WriteString(w, test.body)
			})

			_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID:    "scrapingbee.fetch_html",
				Input:       map[string]any{"url": "https://example.com"},
				Credentials: `{"apiKey":"secret"}`,
			})
			providertest.AssertRuntimeCode(t, err, test.code)
		})
	}
}

func TestScrapingbeeExecutorCredentialValidation(t *testing.T) {
	t.Parallel()
	executor := scrapingbeeTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected upstream call")
	})

	for _, credentials := range []string{"", "not-json", `{}`, `{"apiKey":" "}`} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID:    "scrapingbee.get_usage_stats",
			Credentials: credentials,
		})
		providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
	}
}
