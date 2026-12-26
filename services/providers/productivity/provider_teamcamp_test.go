package productivity

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const teamcampTestCredentials = `{"apiKey":"tc-secret"}`

func newTeamcampTestExecutor(t *testing.T, handler http.HandlerFunc) *teamcampExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewTeamcampExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestTeamcampActions(t *testing.T) {
	t.Parallel()
	cases := []struct {
		action   string
		input    map[string]any
		method   string
		wantPath string
		response string
	}{
		{action: "teamcamp.list_projects", method: http.MethodGet, wantPath: "/project", response: `[{"id":"p1"}]`},
		{action: "teamcamp.get_project", input: map[string]any{"projectId": "p1"}, method: http.MethodGet, wantPath: "/project/p1", response: `{"id":"p1"}`},
		{action: "teamcamp.list_tasks", input: map[string]any{"projectId": "p1", "complete": false}, method: http.MethodGet, wantPath: "/task?complete=false&projectId=p1", response: `[{"id":"t1"}]`},
		{action: "teamcamp.get_task", input: map[string]any{"taskId": "t1"}, method: http.MethodGet, wantPath: "/task/t1", response: `{"id":"t1"}`},
		{action: "teamcamp.post_task_comment", input: map[string]any{"taskId": "t1", "content": "Hi"}, method: http.MethodPost, wantPath: "/task/t1/comments", response: `{"id":"c1"}`},
		{action: "teamcamp.list_company_users", method: http.MethodGet, wantPath: "/company/users", response: `[{"id":"u1"}]`},
		{action: "teamcamp.list_customers", method: http.MethodGet, wantPath: "/company/customers", response: `[{"id":"c1"}]`},
	}
	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			t.Parallel()
			executor := newTeamcampTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method != tc.method || r.URL.RequestURI() != tc.wantPath {
					t.Errorf("request = %s %s, want %s %s", r.Method, r.URL.RequestURI(), tc.method, tc.wantPath)
				}
				if got := r.Header.Get("apiKey"); got != "tc-secret" {
					t.Errorf("apiKey = %q", got)
				}
				_, _ = w.Write([]byte(tc.response))
			})
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Credentials: teamcampTestCredentials, Input: tc.input,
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

func TestTeamcampValidationAndErrors(t *testing.T) {
	t.Parallel()
	executor := newTeamcampTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"message":"tc-secret rejected"}`))
	})
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "teamcamp.list_projects", Credentials: "bad"})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "teamcamp.get_project", Credentials: teamcampTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "teamcamp.post_task_comment", Credentials: teamcampTestCredentials, Input: map[string]any{"taskId": "t1"}})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "teamcamp.list_projects", Credentials: teamcampTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)
	if !strings.Contains(err.Error(), "[REDACTED]") || strings.Contains(err.Error(), "tc-secret") {
		t.Fatalf("secret leaked: %v", err)
	}
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "teamcamp.unknown", Credentials: teamcampTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)
}
