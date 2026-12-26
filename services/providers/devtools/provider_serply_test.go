package devtools

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const serplyTestCredentials = `{"apiKey":"serply-secret"}`

func newSerplyTestExecutor(t *testing.T, handler http.HandlerFunc) *serplyExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewSerplyExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestSerplyActions(t *testing.T) {
	t.Parallel()

	cases := []struct {
		action   string
		wantPath string
		response string
	}{
		{"serply.google_search", "/v1/search/owl connect", `{"results":[{"title":"Owl"}],"total":1,"answer":["hi"],"ts":123}`},
		{"serply.google_news_search", "/v1/news/owl connect", `{"feed":{"title":"News"},"entities":[{"name":"Owl"}]}`},
		{"serply.google_video_search", "/v1/video/owl connect", `{"results":[{"title":"Video"}],"total":1}`},
		{"serply.google_scholar_search", "/v1/scholar/owl connect", `{"results":[{"title":"Paper"}],"total":1}`},
	}

	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			t.Parallel()
			executor := newSerplyTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method != http.MethodGet || r.URL.Path != tc.wantPath {
					t.Errorf("request = %s %s, want GET %s", r.Method, r.URL.Path, tc.wantPath)
				}
				if got := r.Header.Get("x-api-key"); got != "serply-secret" {
					t.Errorf("x-api-key = %q", got)
				}
				if got := r.Header.Get("x-proxy-location"); got != "us" {
					t.Errorf("x-proxy-location = %q", got)
				}
				_, _ = w.Write([]byte(tc.response))
			})
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Credentials: serplyTestCredentials,
				Input: map[string]any{"query": "owl connect", "proxyLocation": "us"},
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

func TestSerplyValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newSerplyTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"error":{"message":"serply-secret rejected"}}`))
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "serply.google_search", Credentials: `bad`})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "serply.google_search", Credentials: serplyTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "serply.google_search", Credentials: serplyTestCredentials, Input: map[string]any{"query": "owl"}})
	providertest.AssertRuntimeCode(t, err, contract.ErrProviderRequest.Code)
	if !strings.Contains(err.Error(), "[REDACTED]") || strings.Contains(err.Error(), "serply-secret") {
		t.Fatalf("secret leaked: %v", err)
	}

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "serply.unknown", Credentials: serplyTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)

	limited := newSerplyTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"error":{"message":"slow down"}}`))
	})
	_, err = limited.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "serply.google_search", Credentials: serplyTestCredentials, Input: map[string]any{"query": "owl"},
	})
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)
}
