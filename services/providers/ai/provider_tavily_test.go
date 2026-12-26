package ai

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const tavilyTestCredentials = `{"apiKey":"tvly-secret"}`

func newTavilyTestExecutor(t *testing.T, handler http.HandlerFunc) *tavilyExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewTavilyExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestTavilyActions(t *testing.T) {
	t.Parallel()
	cases := []struct {
		action   string
		input    map[string]any
		method   string
		wantPath string
		response string
	}{
		{action: "tavily.search", input: map[string]any{"query": "go"}, method: http.MethodPost, wantPath: "/search", response: `{"query":"go","results":[]}`},
		{action: "tavily.extract", input: map[string]any{"urls": []any{"https://example.com"}}, method: http.MethodPost, wantPath: "/extract", response: `{"results":[]}`},
		{action: "tavily.map", input: map[string]any{"url": "https://example.com"}, method: http.MethodPost, wantPath: "/map", response: `{"base_url":"https://example.com","results":[]}`},
		{action: "tavily.crawl", input: map[string]any{"url": "https://example.com"}, method: http.MethodPost, wantPath: "/crawl", response: `{"base_url":"https://example.com","results":[]}`},
		{action: "tavily.create_research", input: map[string]any{"input": "topic"}, method: http.MethodPost, wantPath: "/research", response: `{"request_id":"r1","status":"pending"}`},
		{action: "tavily.get_research", input: map[string]any{"request_id": "r1"}, method: http.MethodGet, wantPath: "/research/r1", response: `{"request_id":"r1","status":"completed"}`},
		{action: "tavily.get_usage", method: http.MethodGet, wantPath: "/usage", response: `{"key":{"usage":1}}`},
	}
	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			t.Parallel()
			executor := newTavilyTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method != tc.method || r.URL.Path != tc.wantPath {
					t.Errorf("request = %s %s, want %s %s", r.Method, r.URL.Path, tc.method, tc.wantPath)
				}
				if got := r.Header.Get("Authorization"); got != "Bearer tvly-secret" {
					t.Errorf("authorization = %q", got)
				}
				_, _ = w.Write([]byte(tc.response))
			})
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Credentials: tavilyTestCredentials, Input: tc.input,
			})
			if err != nil {
				t.Fatalf("Execute: %v", err)
			}
			if _, ok := out.(map[string]any); !ok {
				t.Fatalf("output = %T, want object", out)
			}
		})
	}
}

func TestTavilyValidationAndErrors(t *testing.T) {
	t.Parallel()
	executor := newTavilyTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"detail":"tvly-secret rejected"}`))
	})
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "tavily.get_usage", Credentials: "bad"})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "tavily.get_research", Credentials: tavilyTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "tavily.get_usage", Credentials: tavilyTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)
	if !strings.Contains(err.Error(), "[REDACTED]") || strings.Contains(err.Error(), "tvly-secret") {
		t.Fatalf("secret leaked: %v", err)
	}
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "tavily.unknown", Credentials: tavilyTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)
}
