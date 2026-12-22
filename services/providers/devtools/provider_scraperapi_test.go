package devtools

import (
	"app/services/contract"
	"app/services/providers/providertest"
	"context"
	"io"
	"net/http"
	"testing"
)

func scraperapiTestExecutor(t *testing.T, handler http.HandlerFunc) *scraperapiExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewScraperapiExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	return executor
}

func TestScraperapiExecutorScrapeAndSubmit(t *testing.T) {
	t.Parallel()
	var lastMethod, lastBody, lastRender string
	executor := scraperapiTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		lastMethod, lastBody = r.Method, string(body)
		if r.URL.Query().Get("api_key") != "secret" || r.URL.Query().Get("url") != "https://example.com" {
			t.Errorf("query = %#v", r.URL.Query())
		}
		lastRender = r.URL.Query().Get("render")
		w.Header().Set("content-type", "text/plain")
		_, _ = io.WriteString(w, "hello")
	})

	scraped, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "scraperapi.scrape_url",
		Input:       map[string]any{"url": "https://example.com", "render": true},
		Credentials: `{"apiKey":"secret"}`,
	})
	if err != nil {
		t.Fatalf("scrape: %v", err)
	}
	if scraped.(map[string]any)["body"] != "hello" || scraped.(map[string]any)["metadata"].(map[string]any)["contentType"] != "text/plain" {
		t.Fatalf("scraped = %#v", scraped)
	}
	if lastRender != "true" {
		t.Fatalf("render = %q", lastRender)
	}

	if _, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "scraperapi.submit_url",
		Input:       map[string]any{"url": "https://example.com", "method": "POST", "body": `{"a":1}`},
		Credentials: `{"apiKey":"secret"}`,
	}); err != nil {
		t.Fatalf("submit: %v", err)
	}
	if lastMethod != http.MethodPost || lastBody != `{"a":1}` {
		t.Fatalf("submit request = %s %s", lastMethod, lastBody)
	}
}

func TestScraperapiExecutorAccountUsage(t *testing.T) {
	t.Parallel()
	executor := scraperapiTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/account" {
			t.Errorf("path = %s", r.URL.Path)
		}
		_, _ = io.WriteString(w, `{"requestCount":10,"requestLimit":1000}`)
	})

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "scraperapi.get_account_usage",
		Credentials: `{"apiKey":"secret"}`,
	})
	if err != nil {
		t.Fatalf("execute: %v", err)
	}
	if out.(map[string]any)["usage"].(map[string]any)["requestCount"] != float64(10) {
		t.Fatalf("output = %#v", out)
	}
}

func TestScraperapiExecutorInputValidation(t *testing.T) {
	t.Parallel()
	executor := scraperapiTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected upstream call")
	})

	for _, input := range []map[string]any{
		{},
		{"url": "ftp://example.com"},
		{"url": "https://example.com", "premium": true, "ultraPremium": true},
		{"url": "https://example.com", "sessionNumber": float64(1), "premium": true},
		{"url": "https://example.com", "waitForSelector": "#x"},
		{"url": "https://example.com", "customHeaders": map[string]any{"X": "y"}, "keepHeaders": false},
	} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID:    "scraperapi.scrape_url",
			Input:       input,
			Credentials: `{"apiKey":"secret"}`,
		})
		providertest.AssertRuntimeCode(t, err, "invalid_input")
	}

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "scraperapi.unknown", Credentials: `{"apiKey":"secret"}`})
	providertest.AssertRuntimeCode(t, err, "action_not_found")
}

func TestScraperapiExecutorUpstreamErrors(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name   string
		status int
		body   string
		code   string
	}{
		{"rate limited", http.StatusTooManyRequests, `{"message":"quota"}`, "rate_limited"},
		{"unauthorized", http.StatusUnauthorized, `{"message":"bad key"}`, "provider_error"},
		{"server error", http.StatusInternalServerError, `boom`, "provider_error"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			executor := scraperapiTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(test.status)
				_, _ = io.WriteString(w, test.body)
			})

			_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID:    "scraperapi.scrape_url",
				Input:       map[string]any{"url": "https://example.com"},
				Credentials: `{"apiKey":"secret"}`,
			})
			providertest.AssertRuntimeCode(t, err, test.code)
		})
	}
}

func TestScraperapiExecutorCredentialValidation(t *testing.T) {
	t.Parallel()
	executor := scraperapiTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected upstream call")
	})

	for _, credentials := range []string{"", "not-json", `{}`, `{"apiKey":" "}`} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID:    "scraperapi.get_account_usage",
			Credentials: credentials,
		})
		providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
	}
}
