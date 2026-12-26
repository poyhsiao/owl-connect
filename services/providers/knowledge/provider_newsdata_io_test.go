package knowledge

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const newsdataIOTestCredentials = `{"apiKey":"newsdata-secret"}`

func newNewsdataIOTestExecutor(t *testing.T, handler http.HandlerFunc) *newsdataIOExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewNewsdataIOExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestNewsdataIOActions(t *testing.T) {
	t.Parallel()

	cases := []struct {
		action string
		input  map[string]any
		path   string
		query  string
		output string
	}{
		{"newsdata_io.get_latest_news", map[string]any{"country": "us", "category": "technology"}, "/api/1/latest", "apikey=newsdata-secret&category=technology&country=us", `{"status":"success","results":[]}`},
		{"newsdata_io.search_news_archive", map[string]any{"q": "AI", "page": 2}, "/api/1/archive", "apikey=newsdata-secret&page=2&q=AI", `{"status":"success","results":[]}`},
		{"newsdata_io.list_crypto_news", map[string]any{"language": "en"}, "/api/1/crypto", "apikey=newsdata-secret&language=en", `{"status":"success","results":[]}`},
		{"newsdata_io.list_news_sources", map[string]any{"domain": "bbc.com"}, "/api/1/sources", "apikey=newsdata-secret&domain=bbc.com", `{"status":"success","results":[]}`},
	}

	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			called := false
			executor := newNewsdataIOTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				called = true
				if r.Method != http.MethodGet || r.URL.Path != tc.path || r.URL.RawQuery != tc.query {
					t.Errorf("%s %s?%s, want GET %s?%s", r.Method, r.URL.Path, r.URL.RawQuery, tc.path, tc.query)
				}
				w.Header().Set("Content-Type", "application/json")
				_, _ = w.Write([]byte(tc.output))
			})
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Input: tc.input, Credentials: newsdataIOTestCredentials,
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

func TestNewsdataIOValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newNewsdataIOTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"status":"error","message":"newsdata-secret rejected"}`))
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "newsdata_io.get_latest_news", Credentials: `not-json`,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "newsdata_io.get_latest_news", Credentials: newsdataIOTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, "provider_error")
	if !strings.Contains(err.Error(), "[REDACTED]") || strings.Contains(err.Error(), "newsdata-secret") {
		t.Fatalf("secret leaked: %v", err)
	}

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "newsdata_io.unknown", Credentials: newsdataIOTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)

	limited := newNewsdataIOTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"message":"slow down"}`))
	})
	_, err = limited.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "newsdata_io.get_latest_news", Credentials: newsdataIOTestCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)
}
