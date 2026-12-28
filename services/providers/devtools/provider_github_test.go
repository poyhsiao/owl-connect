package devtools

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const githubTestCredentials = `{"accessToken":"test-secret","tokenType":"Bearer"}`

func newGithubTestExecutor(t *testing.T, handler http.HandlerFunc) *GithubExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewGithubExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestGithubActions(t *testing.T) {
	t.Parallel()
	cases := []struct {
		action string
		input  map[string]any
	}{
		{action: "github.check_pull_request_merged", input: map[string]any{"owner": "sample", "pullNumber": 1, "repo": "sample"}},
		{action: "github.check_repository_starred", input: map[string]any{"owner": "sample", "repo": "sample"}},
		{action: "github.add_issue_assignees", input: map[string]any{"assignees": []any{"x"}, "issueNumber": 1, "owner": "sample", "repo": "sample"}},
		{action: "github.add_issue_labels", input: map[string]any{"issueNumber": 1, "labels": []any{"x"}, "owner": "sample", "repo": "sample"}},
	}
	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			executor := newGithubTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Header.Get("authorization") != "Bearer test-secret" {
					t.Errorf("missing bearer auth: %q", r.Header.Get("authorization"))
				}
				w.Header().Set("content-type", "application/json")
				_, _ = w.Write([]byte(`{"ok":true}`))
			})
			result, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Credentials: githubTestCredentials, Input: tc.input,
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

func TestGithubValidationAndErrors(t *testing.T) {
	t.Parallel()
	executor := newGithubTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("content-type", "application/json")
		_, _ = w.Write([]byte(`{"ok":true}`))
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "github.check_pull_request_merged", Credentials: "bad"})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "github.add_issue_assignees", Credentials: githubTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "github" + ".unknown", Credentials: githubTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)

	limited := newGithubTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("content-type", "application/json")
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"message":"test-secret rate limited"}`))
	})
	_, err = limited.Execute(context.Background(), contract.ExecuteRequest{ActionID: "github.check_pull_request_merged", Credentials: githubTestCredentials, Input: map[string]any{"owner": "sample", "pullNumber": 1, "repo": "sample"}})
	if err == nil || strings.Contains(err.Error(), "test-secret") {
		t.Fatalf("error = %v", err)
	}
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)

	upstream := newGithubTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("content-type", "application/json")
		w.WriteHeader(http.StatusBadGateway)
		_, _ = w.Write([]byte(`{"message":"upstream failed"}`))
	})
	_, err = upstream.Execute(context.Background(), contract.ExecuteRequest{ActionID: "github.check_pull_request_merged", Credentials: githubTestCredentials, Input: map[string]any{"owner": "sample", "pullNumber": 1, "repo": "sample"}})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
}
