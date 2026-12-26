package productivity

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const tapdTestCredentials = `{"apiKey":"tapd-secret","apiUser":"apiuser"}`

func newTapdTestExecutor(t *testing.T, handler http.HandlerFunc) *tapdExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewTapdExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestTapdActions(t *testing.T) {
	t.Parallel()
	cases := []struct {
		action   string
		input    map[string]any
		wantPath string
		response string
	}{
		{action: "tapd.list_projects", input: map[string]any{"company_id": "10"}, wantPath: "/workspaces/projects", response: `{"status":1,"data":[{"Workspace":{"id":"1"}}]}`},
		{action: "tapd.get_project", input: map[string]any{"workspace_id": "99"}, wantPath: "/workspaces/get_workspace_info", response: `{"status":1,"data":{"Workspace":{"id":"99"}}}`},
		{action: "tapd.list_stories", input: map[string]any{"workspace_id": "99", "filters": map[string]any{"status": "open"}}, wantPath: "/stories", response: `{"status":1,"data":[{"Story":{"id":"s1"}}]}`},
		{action: "tapd.count_bugs", input: map[string]any{"workspace_id": "99"}, wantPath: "/bugs/count", response: `{"status":1,"data":{"count":"3"}}`},
		{action: "tapd.list_tasks", input: map[string]any{"workspace_id": "99"}, wantPath: "/tasks", response: `{"status":1,"data":[]}`},
		{action: "tapd.list_iterations", input: map[string]any{"workspace_id": "99"}, wantPath: "/iterations", response: `{"status":1,"data":[]}`},
		{action: "tapd.list_wikis", input: map[string]any{"workspace_id": "99"}, wantPath: "/tapd_wikis", response: `{"status":1,"data":[]}`},
		{action: "tapd.count_stories", input: map[string]any{"workspace_id": "99"}, wantPath: "/stories/count", response: `{"status":1,"data":{"count":"1"}}`},
		{action: "tapd.count_tasks", input: map[string]any{"workspace_id": "99"}, wantPath: "/tasks/count", response: `{"status":1,"data":{"count":"0"}}`},
		{action: "tapd.count_iterations", input: map[string]any{"workspace_id": "99"}, wantPath: "/iterations/count", response: `{"status":1,"data":{"count":"2"}}`},
		{action: "tapd.count_wikis", input: map[string]any{"workspace_id": "99"}, wantPath: "/tapd_wikis/count", response: `{"status":1,"data":{"count":"4"}}`},
		{action: "tapd.list_bugs", input: map[string]any{"workspace_id": "99"}, wantPath: "/bugs", response: `{"status":1,"data":[]}`},
	}
	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			t.Parallel()
			executor := newTapdTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method != http.MethodGet || r.URL.Path != tc.wantPath {
					t.Errorf("request = %s %s, want GET %s", r.Method, r.URL.Path, tc.wantPath)
				}
				if got := r.Header.Get("Authorization"); !strings.HasPrefix(got, "Basic ") {
					t.Errorf("authorization = %q", got)
				}
				_, _ = w.Write([]byte(tc.response))
			})
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Credentials: tapdTestCredentials, Input: tc.input,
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

func TestTapdValidationAndErrors(t *testing.T) {
	t.Parallel()
	executor := newTapdTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"info":"tapd-secret rejected"}`))
	})
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "tapd.list_projects", Credentials: "bad"})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "tapd.list_projects", Credentials: tapdTestCredentials, Input: map[string]any{"company_id": "10", "filters": map[string]any{"page": "2"}}})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "tapd.list_projects", Credentials: tapdTestCredentials, Input: map[string]any{"company_id": "10"}})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)
	if !strings.Contains(err.Error(), "[REDACTED]") || strings.Contains(err.Error(), "tapd-secret") {
		t.Fatalf("secret leaked: %v", err)
	}
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "tapd.unknown", Credentials: tapdTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)
}
