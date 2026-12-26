package knowledge

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const newsAPITestCredentials = `{"apiKey":"newsapi-secret"}`

func newNewsAPITestExecutor(t *testing.T, handler http.HandlerFunc) *newsAPIExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewNewsAPIExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestNewsAPIActions(t *testing.T) {
	t.Parallel()

	cases := []struct {
		action string
		input  map[string]any
		path   string
		query  string
		output string
	}{
		{"news_api.get_everything", map[string]any{"q": "go", "language": "en", "pageSize": 5}, "/v2/everything", "language=en&pageSize=5&q=go", `{"totalResults":1,"articles":[]}`},
		{"news_api.get_top_headlines", map[string]any{"country": "us", "category": "tech", "page": 2}, "/v2/top-headlines", "category=tech&country=us&page=2", `{"status":"ok"}`},
		{"news_api.get_sources", map[string]any{"country": "us", "language": "en"}, "/v2/top-headlines/sources", "country=us&language=en", `{"sources":[]}`},
		{"news_api.get_v1_articles", map[string]any{"source": "bbc-news", "sortBy": "top"}, "/v2/top-headlines", "source=bbc-news", `{"status":"ok"}`},
	}

	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			called := false
			executor := newNewsAPITestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				called = true
				if r.Method != http.MethodGet || r.URL.Path != tc.path || r.URL.RawQuery != tc.query {
					t.Errorf("%s %s?%s, want GET %s?%s", r.Method, r.URL.Path, r.URL.RawQuery, tc.path, tc.query)
				}
				if r.Header.Get("x-api-key") != "newsapi-secret" {
					t.Errorf("missing x-api-key header")
				}
				w.Header().Set("Content-Type", "application/json")
				_, _ = w.Write([]byte(tc.output))
			})
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Input: tc.input, Credentials: newsAPITestCredentials,
			})
			if err != nil {
				t.Fatalf("Execute: %v", err)
			}
			if !called || out == nil {
				t.Fatal("upstream not called or nil output")
			}
		})
	}
}

func TestNewsAPIValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newNewsAPITestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"message":"newsapi-secret rejected"}`))
	})

	invalid := []struct {
		action string
		input  map[string]any
	}{
		{"news_api.get_top_headlines", map[string]any{"sources": "bbc-news", "country": "us"}},
		{"news_api.get_v1_articles", map[string]any{"sortBy": "latest"}},
		{"news_api.get_everything", map[string]any{"page": "two"}},
	}
	for _, tc := range invalid {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: tc.action, Input: tc.input, Credentials: newsAPITestCredentials,
		})
		providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)
	}

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "news_api.get_sources", Credentials: `bad`,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "news_api.get_sources", Credentials: newsAPITestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, "provider_error")
	if !strings.Contains(err.Error(), "[REDACTED]") || strings.Contains(err.Error(), "newsapi-secret") {
		t.Fatalf("secret leaked: %v", err)
	}

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "news_api.unknown", Credentials: newsAPITestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)

	limited := newNewsAPITestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"message":"slow down"}`))
	})
	_, err = limited.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "news_api.get_sources", Credentials: newsAPITestCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)
}
