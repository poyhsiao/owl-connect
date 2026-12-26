package social

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const twitterapi_ioTestCredentials = `{"apiKey":"test-secret"}`

func newTwitterapiIoTestExecutor(t *testing.T, handler http.HandlerFunc) *TwitterapiIoExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewTwitterapiIoExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestTwitterapiIoActions(t *testing.T) {
	t.Parallel()
	cases := []struct {
		action string
		input  map[string]any
	}{
		{action: "twitterapi_io.advanced_search_tweets", input: map[string]any{"query": "sample", "queryType": "sample"}},
		{action: "twitterapi_io.batch_get_users", input: map[string]any{}},
		{action: "twitterapi_io.add_monitored_tweet_user", input: map[string]any{}},
		{action: "twitterapi_io.add_tweet_filter_rule", input: map[string]any{}},
	}
	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			executor := newTwitterapiIoTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Header.Get("x-api-key") != "test-secret" {
					t.Errorf("missing auth header")
				}
				w.Header().Set("content-type", "application/json")
				_, _ = w.Write([]byte(`{"ok":true}`))
			})
			result, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Credentials: twitterapi_ioTestCredentials, Input: tc.input,
			})
			if err != nil {
				t.Fatalf("Execute(%s) failed: %v", tc.action, err)
			}
			record, ok := result.(map[string]any)
			if !ok || record["ok"] != true {
				t.Fatalf("Execute(%s) = %#v", tc.action, result)
			}
		})
	}
}

func TestTwitterapiIoValidationAndErrors(t *testing.T) {
	t.Parallel()
	executor := newTwitterapiIoTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("content-type", "application/json")
		_, _ = w.Write([]byte(`{"ok":true}`))
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "twitterapi_io.advanced_search_tweets", Credentials: "bad"})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "twitterapi_io.advanced_search_tweets", Credentials: twitterapi_ioTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "twitterapi_io" + ".unknown", Credentials: twitterapi_ioTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)

	limited := newTwitterapiIoTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("content-type", "application/json")
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"message":"test-secret rate limited"}`))
	})
	_, err = limited.Execute(context.Background(), contract.ExecuteRequest{ActionID: "twitterapi_io.advanced_search_tweets", Credentials: twitterapi_ioTestCredentials, Input: map[string]any{"query": "sample", "queryType": "sample"}})
	if err == nil || strings.Contains(err.Error(), "test-secret") {
		t.Fatalf("error = %v", err)
	}
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)

	upstream := newTwitterapiIoTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("content-type", "application/json")
		w.WriteHeader(http.StatusBadGateway)
		_, _ = w.Write([]byte(`{"message":"upstream failed"}`))
	})
	_, err = upstream.Execute(context.Background(), contract.ExecuteRequest{ActionID: "twitterapi_io.advanced_search_tweets", Credentials: twitterapi_ioTestCredentials, Input: map[string]any{"query": "sample", "queryType": "sample"}})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
}
