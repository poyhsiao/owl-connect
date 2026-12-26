package productivity

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const motionTestCredentials = `{"apiKey":"motion-secret"}`

func newMotionTestExecutor(t *testing.T, handler http.HandlerFunc) *motionExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewMotionExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	return executor
}

func TestMotionActions(t *testing.T) {
	t.Parallel()

	var gotMethod, gotPath string
	var gotQuery url.Values
	var gotBody map[string]any
	executor := newMotionTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		gotMethod, gotPath, gotQuery = r.Method, r.URL.Path, r.URL.Query()
		if r.Body != nil {
			_ = json.NewDecoder(r.Body).Decode(&gotBody)
		}
		_, _ = io.WriteString(w, `{"id":"x","workspaces":[],"users":[],"statuses":[],"schedules":[],"meta":{},"projects":[],"tasks":[]}`)
	})

	cases := []struct {
		action, method, path string
		input                map[string]any
	}{
		{"motion.list_workspaces", http.MethodGet, "/workspaces", map[string]any{}},
		{"motion.list_users", http.MethodGet, "/users", map[string]any{"workspaceId": "w1"}},
		{"motion.get_my_user", http.MethodGet, "/users/me", map[string]any{}},
		{"motion.list_projects", http.MethodGet, "/projects", map[string]any{"workspaceId": "w1"}},
		{"motion.get_project", http.MethodGet, "/projects/p1", map[string]any{"id": "p1"}},
		{"motion.create_project", http.MethodPost, "/projects", map[string]any{"name": "P", "workspaceId": "w1"}},
		{"motion.list_tasks", http.MethodGet, "/tasks", map[string]any{"status": []any{"Todo", "Doing"}}},
		{"motion.get_task", http.MethodGet, "/tasks/t1", map[string]any{"id": "t1"}},
		{"motion.create_task", http.MethodPost, "/tasks", map[string]any{"name": "T", "workspaceId": "w1"}},
		{"motion.update_task", http.MethodPatch, "/tasks/t1", map[string]any{"id": "t1", "name": "T2"}},
		{"motion.delete_task", http.MethodDelete, "/tasks/t1", map[string]any{"id": "t1"}},
		{"motion.list_statuses", http.MethodGet, "/statuses", map[string]any{"workspaceId": "w1"}},
		{"motion.list_schedules", http.MethodGet, "/schedules", map[string]any{"workspaceId": "w1"}},
	}
	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			gotBody = nil
			if _, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Input: tc.input, Credentials: motionTestCredentials,
			}); err != nil {
				t.Fatalf("%s: %v", tc.action, err)
			}
			if gotMethod != tc.method || gotPath != tc.path {
				t.Errorf("got %s %s, want %s %s", gotMethod, gotPath, tc.method, tc.path)
			}
			if tc.action == "motion.update_task" && gotBody["name"] != "T2" {
				t.Errorf("body=%#v", gotBody)
			}
			if tc.action == "motion.list_tasks" && gotQuery.Get("status") != "Todo,Doing" {
				t.Errorf("query=%v", gotQuery)
			}
		})
	}
}

func TestMotionErrorsAndRedaction(t *testing.T) {
	t.Parallel()

	executor := newMotionTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusBadRequest)
		_, _ = io.WriteString(w, `{"message":"bad motion-secret"}`)
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "motion.list_tasks",
		Input:       map[string]any{"includeAllStatuses": true, "status": []any{"Todo"}},
		Credentials: motionTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "motion.list_projects", Input: map[string]any{}, Credentials: motionTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "motion.get_my_user", Credentials: `not-json`,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "motion.unknown", Credentials: motionTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "motion.get_my_user", Credentials: motionTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, "provider_error")
	if !strings.Contains(err.Error(), "[REDACTED]") || strings.Contains(err.Error(), "motion-secret") {
		t.Fatalf("secret leaked: %v", err)
	}
}
