package productivity

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const togglTestCredentials = `{"apiKey":"toggl-secret"}`

func newTogglTestExecutor(t *testing.T, handler http.HandlerFunc) *togglExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewTogglExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestTogglActions(t *testing.T) {
	t.Parallel()

	cases := []struct {
		action   string
		input    map[string]any
		method   string
		wantPath string
		wantKey  string
		array    bool
	}{
		{action: "toggl.get_current_user", method: http.MethodGet, wantPath: "/me", wantKey: "user"},
		{action: "toggl.list_workspaces", method: http.MethodGet, wantPath: "/me/workspaces", wantKey: "workspaces", array: true},
		{action: "toggl.get_workspace", input: map[string]any{"workspaceId": 10}, method: http.MethodGet, wantPath: "/workspaces/10", wantKey: "workspace"},
		{action: "toggl.list_projects", input: map[string]any{"workspaceId": 10}, method: http.MethodGet, wantPath: "/workspaces/10/projects", wantKey: "projects", array: true},
		{action: "toggl.get_project", input: map[string]any{"workspaceId": 10, "projectId": 20}, method: http.MethodGet, wantPath: "/workspaces/10/projects/20", wantKey: "project"},
		{action: "toggl.create_project", input: map[string]any{"workspaceId": 10, "name": "Site", "clientId": 5}, method: http.MethodPost, wantPath: "/workspaces/10/projects", wantKey: "project"},
		{action: "toggl.update_project", input: map[string]any{"workspaceId": 10, "projectId": 20, "name": "Site 2"}, method: http.MethodPut, wantPath: "/workspaces/10/projects/20", wantKey: "project"},
		{action: "toggl.delete_project", input: map[string]any{"workspaceId": 10, "projectId": 20}, method: http.MethodDelete, wantPath: "/workspaces/10/projects/20"},
		{action: "toggl.list_tasks", input: map[string]any{"workspaceId": 10, "projectId": 20}, method: http.MethodGet, wantPath: "/workspaces/10/projects/20/tasks", wantKey: "tasks", array: true},
		{action: "toggl.get_task", input: map[string]any{"workspaceId": 10, "projectId": 20, "taskId": 30}, method: http.MethodGet, wantPath: "/workspaces/10/projects/20/tasks/30", wantKey: "task"},
		{action: "toggl.create_task", input: map[string]any{"workspaceId": 10, "projectId": 20, "name": "Design"}, method: http.MethodPost, wantPath: "/workspaces/10/projects/20/tasks", wantKey: "task"},
		{action: "toggl.update_task", input: map[string]any{"workspaceId": 10, "projectId": 20, "taskId": 30, "active": false}, method: http.MethodPut, wantPath: "/workspaces/10/projects/20/tasks/30", wantKey: "task"},
		{action: "toggl.delete_task", input: map[string]any{"workspaceId": 10, "projectId": 20, "taskId": 30}, method: http.MethodDelete, wantPath: "/workspaces/10/projects/20/tasks/30"},
		{action: "toggl.list_tags", input: map[string]any{"workspaceId": 10}, method: http.MethodGet, wantPath: "/workspaces/10/tags", wantKey: "tags", array: true},
		{action: "toggl.create_tag", input: map[string]any{"workspaceId": 10, "name": "urgent"}, method: http.MethodPost, wantPath: "/workspaces/10/tags", wantKey: "tag"},
		{action: "toggl.update_tag", input: map[string]any{"workspaceId": 10, "tagId": 40, "name": "urgent2"}, method: http.MethodPut, wantPath: "/workspaces/10/tags/40", wantKey: "tag"},
		{action: "toggl.delete_tag", input: map[string]any{"workspaceId": 10, "tagId": 40}, method: http.MethodDelete, wantPath: "/workspaces/10/tags/40"},
		{action: "toggl.list_time_entries", method: http.MethodGet, wantPath: "/me/time_entries", wantKey: "time_entries", array: true},
		{action: "toggl.get_current_time_entry", method: http.MethodGet, wantPath: "/me/time_entries/current", wantKey: "time_entry"},
		{action: "toggl.get_time_entry", input: map[string]any{"timeEntryId": 50}, method: http.MethodGet, wantPath: "/me/time_entries/50", wantKey: "time_entry"},
		{action: "toggl.create_time_entry", input: map[string]any{"workspaceId": 10, "description": "work", "tagIds": []any{1, 2}}, method: http.MethodPost, wantPath: "/workspaces/10/time_entries", wantKey: "time_entry"},
		{action: "toggl.update_time_entry", input: map[string]any{"workspaceId": 10, "timeEntryId": 50, "duration": 60}, method: http.MethodPut, wantPath: "/workspaces/10/time_entries/50", wantKey: "time_entry"},
		{action: "toggl.stop_time_entry", input: map[string]any{"workspaceId": 10, "timeEntryId": 50}, method: http.MethodPatch, wantPath: "/workspaces/10/time_entries/50/stop", wantKey: "time_entry"},
		{action: "toggl.delete_time_entry", input: map[string]any{"workspaceId": 10, "timeEntryId": 50}, method: http.MethodDelete, wantPath: "/workspaces/10/time_entries/50"},
	}

	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			t.Parallel()
			executor := newTogglTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method != tc.method || r.URL.Path != tc.wantPath {
					t.Errorf("request = %s %s, want %s %s", r.Method, r.URL.Path, tc.method, tc.wantPath)
				}
				if got := r.Header.Get("Authorization"); !strings.HasPrefix(got, "Basic ") {
					t.Errorf("authorization = %q, want Basic", got)
				}
				if tc.action == "toggl.create_project" {
					var body map[string]any
					if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
						t.Errorf("body decode: %v", err)
					}
					if body["client_id"] != float64(5) {
						t.Errorf("client_id = %v, want 5", body["client_id"])
					}
				}
				if tc.action == "toggl.create_time_entry" {
					var body map[string]any
					if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
						t.Errorf("body decode: %v", err)
					}
					if body["created_with"] != "oomol-connect" {
						t.Errorf("created_with = %v", body["created_with"])
					}
				}
				if tc.array {
					_, _ = w.Write([]byte(`[]`))
				} else if tc.wantKey != "" {
					_, _ = w.Write([]byte(`{"id":1,"api_token":"toggl-secret"}`))
				} else {
					w.WriteHeader(http.StatusOK)
				}
			})
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Credentials: togglTestCredentials, Input: tc.input,
			})
			if err != nil {
				t.Fatalf("Execute: %v", err)
			}
			record, ok := out.(map[string]any)
			if !ok {
				t.Fatalf("output = %T, want object", out)
			}
			if tc.wantKey == "deleted" {
				if record["deleted"] != true {
					t.Errorf("deleted = %v", record["deleted"])
				}
			} else if tc.wantKey != "" {
				if _, ok := record[tc.wantKey]; !ok {
					t.Errorf("output missing %q: %v", tc.wantKey, record)
				}
			}
			if tc.action == "toggl.get_current_user" {
				user := record["user"].(map[string]any)
				if _, leaked := user["api_token"]; leaked {
					t.Error("api_token not sanitized")
				}
			}
		})
	}
}

func TestTogglValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newTogglTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"message":"toggl-secret rejected"}`))
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "toggl.get_current_user", Credentials: "bad"})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "toggl.get_workspace", Credentials: togglTestCredentials, Input: map[string]any{"workspaceId": "bad"}})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "toggl.create_tag", Credentials: togglTestCredentials, Input: map[string]any{"workspaceId": 10}})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "toggl.create_time_entry", Credentials: togglTestCredentials, Input: map[string]any{"workspaceId": 10, "tagIds": []any{"bad"}}})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "toggl.get_current_user", Credentials: togglTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)
	if !strings.Contains(err.Error(), "[REDACTED]") || strings.Contains(err.Error(), "toggl-secret") {
		t.Fatalf("secret leaked: %v", err)
	}

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "toggl.unknown", Credentials: togglTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)
}
