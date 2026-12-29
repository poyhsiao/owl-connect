package productivity

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const projectmanagerTestCredentials = `{"apiKey":"pm-secret"}`

func newProjectmanagerTestExecutor(t *testing.T, handler http.HandlerFunc) *projectmanagerExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewProjectmanagerExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestProjectmanagerActions(t *testing.T) {
	t.Parallel()

	cases := []struct {
		action string
		input  map[string]any
		path   string
		query  string
	}{
		{"projectmanager.list_projects", map[string]any{"top": 5, "skip": 10, "orderby": "name"}, "/api/data/projects", "%24orderby=name&%24skip=10&%24top=5"},
		{"projectmanager.list_tasks", map[string]any{"filter": "status eq 'open'"}, "/api/data/tasks", "%24filter=status+eq+%27open%27"},
		{"projectmanager.get_project", map[string]any{"projectId": "p/1"}, "/api/data/projects/p%2F1", ""},
	}
	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			called := false
			executor := newProjectmanagerTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				called = true
				if r.Method != http.MethodGet || r.URL.EscapedPath() != tc.path || r.URL.RawQuery != tc.query || r.Header.Get("Authorization") != "Bearer pm-secret" || r.Header.Get("x-integration-name") != "Oomol Connector" {
					t.Errorf("%s %s?%s Authorization=%q integration=%q", r.Method, r.URL.EscapedPath(), r.URL.RawQuery, r.Header.Get("Authorization"), r.Header.Get("x-integration-name"))
				}
				w.Header().Set("Content-Type", "application/json")
				_, _ = w.Write([]byte(`{"value":[]}`))
			})
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Input: tc.input, Credentials: projectmanagerTestCredentials,
			})
			if err != nil || !called || out == nil {
				t.Fatalf("Execute: out=%v err=%v called=%v", out, err, called)
			}
		})
	}
}

func TestProjectmanagerValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newProjectmanagerTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"message":"pm-secret rejected"}`))
	})
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "projectmanager.get_project", Input: map[string]any{}, Credentials: projectmanagerTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "projectmanager.list_projects", Credentials: `bad`,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "projectmanager.list_projects", Credentials: projectmanagerTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, "provider_error")
	if !strings.Contains(err.Error(), "[REDACTED]") || strings.Contains(err.Error(), "pm-secret") {
		t.Fatalf("secret leaked: %v", err)
	}
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "projectmanager.unknown", Credentials: projectmanagerTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)
	limited := newProjectmanagerTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"message":"slow down"}`))
	})
	_, err = limited.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "projectmanager.list_projects", Credentials: projectmanagerTestCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)
}
