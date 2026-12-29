package devtools

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const serpdogTestCredentials = `{"apiKey":"serpdog-secret"}`

func newSerpdogTestExecutor(t *testing.T, handler http.HandlerFunc) *serpdogExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewSerpdogExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestSerpdogActions(t *testing.T) {
	t.Parallel()

	cases := []struct {
		action, path, resultsKey string
		input                    map[string]any
		response                 string
	}{
		{"serpdog.get_account_info", "/account_info", "email", nil, `{"user_name":"Ada","api_key":"serpdog-secret","email":"a@example.com","plan":"pro","quota":100,"requests":1,"requests_left":99}`},
		{"serpdog.google_search", "/search", "organic_results", map[string]any{"q": "coffee"}, `{"meta":{},"organic_results":[{"title":"Coffee"}]}`},
		{"serpdog.google_news_search", "/news", "news_results", map[string]any{"q": "coffee"}, `{"meta":{},"news_results":[{"title":"News"}]}`},
		{"serpdog.google_videos_search", "/videos", "video_results", map[string]any{"q": "coffee"}, `{"meta":{},"video_results":[{"title":"Video"}]}`},
		{"serpdog.google_autocomplete", "/autocomplete", "suggestions", map[string]any{"q": "cof"}, `{"meta":{},"suggestions":[{"value":"coffee"}],"verbatim_relevance":1}`},
	}
	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			t.Parallel()
			executor := newSerpdogTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path != tc.path || r.URL.Query().Get("api_key") != "serpdog-secret" {
					t.Errorf("request = %s", r.URL.String())
				}
				_, _ = w.Write([]byte(tc.response))
			})
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Credentials: serpdogTestCredentials, Input: tc.input,
			})
			if err != nil {
				t.Fatalf("Execute: %v", err)
			}
			record := out.(map[string]any)
			if tc.resultsKey == "email" {
				if record["email"] != "a@example.com" {
					t.Fatalf("output = %#v", out)
				}
			} else if len(record[tc.resultsKey].([]any)) != 1 {
				t.Fatalf("output = %#v", out)
			}
		})
	}
}

func TestSerpdogValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newSerpdogTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"error":"serpdog-secret rejected"}`))
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "serpdog.get_account_info", Credentials: `bad`})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "serpdog.google_search", Credentials: serpdogTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "serpdog.get_account_info", Credentials: serpdogTestCredentials})
	if err == nil || strings.Contains(err.Error(), "serpdog-secret") || !strings.Contains(err.Error(), "[REDACTED]") {
		t.Fatalf("error = %v, want redacted upstream error", err)
	}

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "serpdog.unknown", Credentials: serpdogTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)

	limited := newSerpdogTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"error":"slow down"}`))
	})
	_, err = limited.Execute(context.Background(), contract.ExecuteRequest{ActionID: "serpdog.get_account_info", Credentials: serpdogTestCredentials})
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)
}
