package social

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const twittrapiTestCredentials = `{"apiKey":"test-secret"}`

func newTwittrapiTestExecutor(t *testing.T, handler http.HandlerFunc) *TwittrapiExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewTwittrapiExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestTwittrapiActions(t *testing.T) {
	t.Parallel()
	cases := []struct {
		action string
		input  map[string]any
	}{
		{action: "twittrapi.get_community_tweets", input: map[string]any{"communityId": "sample", "userId": "u1", "username": "@handle", "woeid": "1"}},
		{action: "twittrapi.get_list_tweets", input: map[string]any{"listId": "sample", "userId": "u1", "username": "@handle", "woeid": "1"}},
	}
	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			executor := newTwittrapiTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Header.Get("x-api-key") != "test-secret" {
					t.Errorf("missing auth header")
				}
				w.Header().Set("content-type", "application/json")
				_, _ = w.Write([]byte(`{"ok":true}`))
			})
			result, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Credentials: twittrapiTestCredentials, Input: tc.input,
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

func TestTwittrapiValidationAndErrors(t *testing.T) {
	t.Parallel()
	executor := newTwittrapiTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("content-type", "application/json")
		_, _ = w.Write([]byte(`{"ok":true}`))
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "twittrapi.get_community_tweets", Credentials: "bad"})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "twittrapi.get_community_tweets", Credentials: twittrapiTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "twittrapi" + ".unknown", Credentials: twittrapiTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)

	limited := newTwittrapiTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("content-type", "application/json")
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"message":"test-secret rate limited"}`))
	})
	_, err = limited.Execute(context.Background(), contract.ExecuteRequest{ActionID: "twittrapi.get_community_tweets", Credentials: twittrapiTestCredentials, Input: map[string]any{"communityId": "sample", "userId": "u1", "username": "@handle", "woeid": "1"}})
	if err == nil || strings.Contains(err.Error(), "test-secret") {
		t.Fatalf("error = %v", err)
	}
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)

	upstream := newTwittrapiTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("content-type", "application/json")
		w.WriteHeader(http.StatusBadGateway)
		_, _ = w.Write([]byte(`{"message":"upstream failed"}`))
	})
	_, err = upstream.Execute(context.Background(), contract.ExecuteRequest{ActionID: "twittrapi.get_community_tweets", Credentials: twittrapiTestCredentials, Input: map[string]any{"communityId": "sample", "userId": "u1", "username": "@handle", "woeid": "1"}})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
}
