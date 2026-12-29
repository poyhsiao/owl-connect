package productivity

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const jiraTestCredentials = `{"accessToken":"test-secret","tokenType":"Bearer"}`

func newJiraTestExecutor(t *testing.T, handler http.HandlerFunc) *JiraExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewJiraExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestJiraActions(t *testing.T) {
	t.Parallel()
	cases := []struct {
		action string
		input  map[string]any
	}{
		{action: "jira.get_issue", input: map[string]any{"bodyText": "sample", "issueIdOrKey": "sample"}},
		{action: "jira.get_project", input: map[string]any{"bodyText": "sample", "projectIdOrKey": "sample"}},
		{action: "jira.add_comment", input: map[string]any{"bodyText": "sample", "issueIdOrKey": "sample"}},
		{action: "jira.create_issue", input: map[string]any{"bodyText": "sample", "summary": "sample"}},
	}
	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			executor := newJiraTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Header.Get("authorization") != "Bearer test-secret" {
					t.Errorf("missing auth header: %q", r.Header.Get("authorization"))
				}
				w.Header().Set("content-type", "application/json")
				_, _ = w.Write([]byte(`{"ok":true}`))
			})
			result, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Credentials: jiraTestCredentials, Input: tc.input,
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

func TestJiraValidationAndErrors(t *testing.T) {
	t.Parallel()
	executor := newJiraTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("content-type", "application/json")
		_, _ = w.Write([]byte(`{"ok":true}`))
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "jira.get_issue", Credentials: "bad"})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "jira.add_comment", Credentials: jiraTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "jira" + ".unknown", Credentials: jiraTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)

	limited := newJiraTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("content-type", "application/json")
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"message":"test-secret rate limited"}`))
	})
	_, err = limited.Execute(context.Background(), contract.ExecuteRequest{ActionID: "jira.get_issue", Credentials: jiraTestCredentials, Input: map[string]any{"bodyText": "sample", "issueIdOrKey": "sample"}})
	if err == nil || strings.Contains(err.Error(), "test-secret") {
		t.Fatalf("error = %v", err)
	}
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)

	upstream := newJiraTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("content-type", "application/json")
		w.WriteHeader(http.StatusBadGateway)
		_, _ = w.Write([]byte(`{"message":"upstream failed"}`))
	})
	_, err = upstream.Execute(context.Background(), contract.ExecuteRequest{ActionID: "jira.get_issue", Credentials: jiraTestCredentials, Input: map[string]any{"bodyText": "sample", "issueIdOrKey": "sample"}})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
}
