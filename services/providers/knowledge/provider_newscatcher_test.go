package knowledge

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const newscatcherTestCredentials = `{"apiKey":"newscatcher-secret"}`

func newNewscatcherTestExecutor(t *testing.T, handler http.HandlerFunc) *newscatcherExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewNewscatcherExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestNewscatcherActions(t *testing.T) {
	t.Parallel()

	cases := []struct {
		action string
		input  map[string]any
		path   string
		output string
	}{
		{"newscatcher.search_articles", map[string]any{"q": "ai"}, "/api/search", `{"total_hits":1,"articles":[]}`},
		{"newscatcher.get_latest_headlines", map[string]any{"countries": "US"}, "/api/latest_headlines", `{"articles":[]}`},
		{"newscatcher.list_sources", map[string]any{"page": 1}, "/api/sources", `{"sources":[]}`},
		{"newscatcher.get_subscription", nil, "/api/subscription", `{"plan":"free"}`},
	}

	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			called := false
			executor := newNewscatcherTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				called = true
				if r.Method != http.MethodPost || r.URL.Path != tc.path {
					t.Errorf("%s %s, want POST %s", r.Method, r.URL.Path, tc.path)
				}
				if r.Header.Get("x-api-token") != "newscatcher-secret" {
					t.Errorf("missing x-api-token header")
				}
				var got map[string]any
				if err := json.NewDecoder(r.Body).Decode(&got); err != nil {
					t.Fatalf("decode body: %v", err)
				}
				want := map[string]any{}
				for k, v := range tc.input {
					want[k] = v
				}
				wantJSON, _ := json.Marshal(want)
				gotJSON, _ := json.Marshal(got)
				if string(gotJSON) != string(wantJSON) {
					t.Errorf("body = %s, want %s", gotJSON, wantJSON)
				}
				w.Header().Set("Content-Type", "application/json")
				_, _ = w.Write([]byte(tc.output))
			})
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Input: tc.input, Credentials: newscatcherTestCredentials,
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

func TestNewscatcherValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newNewscatcherTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusBadRequest)
		_, _ = w.Write([]byte(`{"message":"newscatcher-secret invalid"}`))
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "newscatcher.get_subscription", Credentials: `not-json`,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "newscatcher.get_subscription", Credentials: newscatcherTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, "provider_error")
	if !strings.Contains(err.Error(), "[REDACTED]") || strings.Contains(err.Error(), "newscatcher-secret") {
		t.Fatalf("secret leaked: %v", err)
	}

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "newscatcher.unknown", Credentials: newscatcherTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)

	limited := newNewscatcherTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"message":"slow down"}`))
	})
	_, err = limited.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "newscatcher.get_subscription", Credentials: newscatcherTestCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)
}
