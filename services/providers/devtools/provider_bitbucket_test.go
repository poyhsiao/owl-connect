package devtools

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const bitbucketTestCredentials = `{"accessToken":"test-secret","tokenType":"Bearer"}`

func newBitbucketTestExecutor(t *testing.T, handler http.HandlerFunc) *BitbucketExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewBitbucketExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestBitbucketActions(t *testing.T) {
	t.Parallel()
	cases := []struct {
		action string
		input  map[string]any
	}{
		{action: "bitbucket.get_branch", input: map[string]any{"branch": "sample", "repository": "sample", "workspace": "sample"}},
		{action: "bitbucket.get_commit", input: map[string]any{"commit": "sample", "repository": "sample", "workspace": "sample"}},
		{action: "bitbucket.approve_pull_request", input: map[string]any{"pullRequestId": 1, "repository": "sample", "workspace": "sample"}},
		{action: "bitbucket.create_branch", input: map[string]any{"repository": "sample", "workspace": "sample"}},
	}
	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			executor := newBitbucketTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Header.Get("authorization") != "Bearer test-secret" {
					t.Errorf("missing auth header: %q", r.Header.Get("authorization"))
				}
				w.Header().Set("content-type", "application/json")
				_, _ = w.Write([]byte(`{"ok":true}`))
			})
			result, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Credentials: bitbucketTestCredentials, Input: tc.input,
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

func TestBitbucketValidationAndErrors(t *testing.T) {
	t.Parallel()
	executor := newBitbucketTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("content-type", "application/json")
		_, _ = w.Write([]byte(`{"ok":true}`))
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "bitbucket.get_branch", Credentials: "bad"})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "bitbucket.create_issue", Credentials: bitbucketTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "bitbucket" + ".unknown", Credentials: bitbucketTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)

	limited := newBitbucketTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("content-type", "application/json")
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"message":"test-secret rate limited"}`))
	})
	_, err = limited.Execute(context.Background(), contract.ExecuteRequest{ActionID: "bitbucket.get_branch", Credentials: bitbucketTestCredentials, Input: map[string]any{"branch": "sample", "repository": "sample", "workspace": "sample"}})
	if err == nil || strings.Contains(err.Error(), "test-secret") {
		t.Fatalf("error = %v", err)
	}
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)

	upstream := newBitbucketTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("content-type", "application/json")
		w.WriteHeader(http.StatusBadGateway)
		_, _ = w.Write([]byte(`{"message":"upstream failed"}`))
	})
	_, err = upstream.Execute(context.Background(), contract.ExecuteRequest{ActionID: "bitbucket.get_branch", Credentials: bitbucketTestCredentials, Input: map[string]any{"branch": "sample", "repository": "sample", "workspace": "sample"}})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
}
