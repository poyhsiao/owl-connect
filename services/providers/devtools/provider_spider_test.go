package devtools

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const spiderTestCredentials = `{"apiKey":"spider-secret"}`

func newSpiderTestExecutor(t *testing.T, handler http.HandlerFunc) *spiderExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewSpiderExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestSpiderActions(t *testing.T) {
	t.Parallel()
	cases := []struct {
		action, method, path string
		input                map[string]any
		body                 string
	}{
		{"spider.get_credits", http.MethodGet, "/data/credits", nil, ""},
		{"spider.scrape", http.MethodPost, "/scrape", map[string]any{"url": "https://example.com", "readability": true}, `"readability":true`},
		{"spider.get_links", http.MethodPost, "/links", map[string]any{"url": "https://example.com"}, `"url":"https://example.com"`},
		{"spider.search", http.MethodPost, "/search", map[string]any{"search": "go", "request": "docs", "return_format": "markdown"}, `"base":{"request":"docs","return_format":"markdown"}`},
	}
	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			t.Parallel()
			executor := newSpiderTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method != tc.method || r.URL.Path != tc.path {
					t.Errorf("request = %s %s, want %s %s", r.Method, r.URL.Path, tc.method, tc.path)
				}
				if r.Header.Get("authorization") != "Bearer spider-secret" {
					t.Errorf("authorization = %q", r.Header.Get("authorization"))
				}
				if tc.body != "" {
					body := make([]byte, r.ContentLength)
					_, _ = r.Body.Read(body)
					if !strings.Contains(string(body), tc.body) {
						t.Errorf("body = %q, want %q", body, tc.body)
					}
				}
				_, _ = w.Write([]byte(`{"credits":10,"results":[]}`))
			})
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Credentials: spiderTestCredentials, Input: tc.input,
			})
			if err != nil {
				t.Fatalf("Execute: %v", err)
			}
			data, ok := out.(map[string]any)["data"].(map[string]any)
			if !ok || data["credits"].(float64) != 10 {
				t.Fatalf("output = %v", out)
			}
		})
	}
}

func TestSpiderValidationAndErrors(t *testing.T) {
	t.Parallel()
	executor := newSpiderTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"message":"spider-secret rejected"}`))
	})
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "spider.get_credits", Credentials: `bad`})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "spider.get_credits", Credentials: spiderTestCredentials})
	if err == nil || strings.Contains(err.Error(), "spider-secret") || !strings.Contains(err.Error(), "[REDACTED]") {
		t.Fatalf("expected redacted upstream error, got %v", err)
	}
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "spider.unknown", Credentials: spiderTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)
}
