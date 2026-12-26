package devtools

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const parseraTestCredentials = `{"apiKey":"parsera-secret"}`

func newParseraTestExecutor(t *testing.T, handler http.HandlerFunc) *parseraExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewParseraExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestParseraActions(t *testing.T) {
	t.Parallel()
	cases := []struct {
		action, method, path string
		input                map[string]any
	}{
		{"parsera.extract", http.MethodPost, "/v1/extractor/extract", map[string]any{"url": "https://example.com", "proxyCountry": "US"}},
		{"parsera.parse", http.MethodPost, "/v1/extractor/parse", map[string]any{"content": "text"}},
		{"parsera.extract_markdown", http.MethodPost, "/v1/extractor/extract_markdown", map[string]any{"url": "https://example.com"}},
		{"parsera.list_llm_specs", http.MethodGet, "/llm-specs", nil},
		{"parsera.list_proxy_countries", http.MethodGet, "/proxy-countries", nil},
	}
	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			t.Parallel()
			executor := newParseraTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method != tc.method || r.URL.Path != tc.path {
					t.Errorf("request = %s %s, want %s %s", r.Method, r.URL.Path, tc.method, tc.path)
				}
				if got := r.Header.Get("X-API-KEY"); got != "parsera-secret" {
					t.Errorf("api key = %q", got)
				}
				_, _ = w.Write([]byte(`{"ready":true}`))
			})
			if _, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Credentials: parseraTestCredentials, Input: tc.input,
			}); err != nil {
				t.Fatalf("Execute: %v", err)
			}
		})
	}
}

func TestParseraValidationAndErrors(t *testing.T) {
	t.Parallel()
	executor := newParseraTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"message":"parsera-secret rejected"}`))
	})
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "parsera.list_llm_specs", Credentials: `bad`})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "parsera.extract", Credentials: parseraTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "parsera.list_llm_specs", Credentials: parseraTestCredentials})
	if !strings.Contains(err.Error(), "[REDACTED]") || strings.Contains(err.Error(), "parsera-secret") {
		t.Fatalf("secret leaked: %v", err)
	}
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "parsera.unknown", Credentials: parseraTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)
}
