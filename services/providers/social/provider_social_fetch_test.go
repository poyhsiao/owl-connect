package social

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const socialFetchTestCredentials = `{"apiKey":"social-fetch-secret"}`

func newSocialFetchTestExecutor(t *testing.T, handler http.HandlerFunc) *socialFetchExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewSocialFetchExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestSocialFetchActions(t *testing.T) {
	t.Parallel()

	cases := []struct {
		action   string
		input    map[string]any
		wantPath string
		wantKey  string
		response string
	}{
		{action: "social_fetch.get_account", wantPath: "/v1/whoami", wantKey: "user",
			response: `{"data":{"user":{"id":"u1"}},"meta":{"requestId":"r1"}}`},
		{action: "social_fetch.get_balance", wantPath: "/v1/balance", wantKey: "balance",
			response: `{"data":{"balance":100},"meta":{"requestId":"r2"}}`},
		{action: "social_fetch.get_profile", input: map[string]any{"platform": "telegram", "handle": "@demo"},
			wantPath: "/v1/telegram/channels/demo", wantKey: "profile",
			response: `{"data":{"lookupStatus":"found","channel":{"username":"demo"},"metrics":{"followers":5}},"meta":{}}`},
		{action: "social_fetch.get_profile", input: map[string]any{"platform": "x", "handle": "demo"},
			wantPath: "/v1/x/profiles/demo", wantKey: "profile",
			response: `{"data":{"lookupStatus":"found","profile":{"username":"demo"}},"meta":{}}`},
	}

	for _, tc := range cases {
		t.Run(tc.action+tc.wantPath, func(t *testing.T) {
			t.Parallel()
			executor := newSocialFetchTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path != tc.wantPath {
					t.Errorf("path = %s, want %s", r.URL.Path, tc.wantPath)
				}
				if got := r.Header.Get("x-api-key"); got != "social-fetch-secret" {
					t.Errorf("x-api-key = %q", got)
				}
				_, _ = w.Write([]byte(tc.response))
			})
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Credentials: socialFetchTestCredentials, Input: tc.input,
			})
			if err != nil {
				t.Fatalf("Execute: %v", err)
			}
			result, ok := out.(map[string]any)
			if !ok {
				t.Fatalf("output = %T, want object", out)
			}
			if _, ok := result[tc.wantKey]; !ok {
				t.Fatalf("missing %q in %#v", tc.wantKey, result)
			}
		})
	}
}

func TestSocialFetchValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newSocialFetchTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusBadRequest)
		_, _ = w.Write([]byte(`{"error":{"message":"invalid social-fetch-secret"}}`))
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "social_fetch.get_account", Credentials: `bad`})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "social_fetch.get_profile", Credentials: socialFetchTestCredentials, Input: map[string]any{"platform": "x"}})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "social_fetch.unknown", Credentials: socialFetchTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "social_fetch.get_account", Credentials: socialFetchTestCredentials})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadRequest)
	if strings.Contains(err.Error(), "social-fetch-secret") || !strings.Contains(err.Error(), "[REDACTED]") {
		t.Fatalf("secret leaked: %v", err)
	}

	limited := newSocialFetchTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"message":"slow down"}`))
	})
	_, err = limited.Execute(context.Background(), contract.ExecuteRequest{ActionID: "social_fetch.get_account", Credentials: socialFetchTestCredentials})
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)
}
