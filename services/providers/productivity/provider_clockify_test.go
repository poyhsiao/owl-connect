package productivity

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const clockifyTestCredentials = `{"apiKey":"key"}`

func clockifyTestExecutor(t *testing.T, handler http.HandlerFunc) *clockifyExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	return &clockifyExecutor{client: server.Client(), baseURL: server.URL + "/api/v1"}
}

func clockifyExecute(executor *clockifyExecutor, action string, input map[string]any, credentials string) (any, error) {
	return executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: action, Input: input, Credentials: credentials})
}

func TestClockifyRequests(t *testing.T) {
	t.Parallel()
	var method, path string
	var query string
	var body map[string]any
	server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		method, path, query = r.Method, r.URL.Path, r.URL.RawQuery
		raw, _ := io.ReadAll(r.Body)
		body = nil
		if len(raw) > 0 {
			_ = json.Unmarshal(raw, &body)
		}
		if r.Header.Get("X-Api-Key") != "key" {
			t.Errorf("api key = %q", r.Header.Get("X-Api-Key"))
		}
		w.Header().Set("Last-Page", "true")
		switch {
		case method == http.MethodGet && path == "/api/v1/user":
			_, _ = w.Write([]byte(`{"id":"u1","name":"Ada"}`))
		case method == http.MethodGet && path == "/api/v1/workspaces":
			_, _ = w.Write([]byte(`[{"id":"w1"}]`))
		case method == http.MethodGet && path == "/api/v1/workspaces/w1":
			_, _ = w.Write([]byte(`{"id":"w1"}`))
		case method == http.MethodGet && path == "/api/v1/workspaces/w1/projects":
			_, _ = w.Write([]byte(`[{"id":"p1"}]`))
		case method == http.MethodGet && path == "/api/v1/workspaces/w1/projects/p1":
			_, _ = w.Write([]byte(`{"id":"p1"}`))
		case method == http.MethodPost && path == "/api/v1/workspaces/w1/projects":
			_, _ = w.Write([]byte(`{"id":"p2"}`))
		case method == http.MethodPut && path == "/api/v1/workspaces/w1/projects/p1":
			_, _ = w.Write([]byte(`{"id":"p1","name":"Updated"}`))
		case method == http.MethodDelete && path == "/api/v1/workspaces/w1/projects/p1":
			w.WriteHeader(http.StatusNoContent)
		case method == http.MethodGet && path == "/api/v1/workspaces/w1/projects/p1/tasks":
			_, _ = w.Write([]byte(`[{"id":"t1"}]`))
		case method == http.MethodPost && path == "/api/v1/workspaces/w1/projects/p1/tasks":
			_, _ = w.Write([]byte(`{"id":"t2"}`))
		case method == http.MethodGet && path == "/api/v1/workspaces/w1/user/u1/time-entries":
			_, _ = w.Write([]byte(`[{"id":"e1"}]`))
		case method == http.MethodPost && path == "/api/v1/workspaces/w1/user/u1/time-entries":
			_, _ = w.Write([]byte(`{"id":"e2"}`))
		default:
			t.Errorf("request = %s %s", method, path)
		}
	})
	executor := &clockifyExecutor{client: server.Client(), baseURL: server.URL + "/api/v1"}

	if out, err := clockifyExecute(executor, "clockify.get_current_user", nil, clockifyTestCredentials); err != nil || out.(map[string]any)["user"].(map[string]any)["id"] != "u1" {
		t.Fatalf("current user: %v %#v", err, out)
	}
	if out, err := clockifyExecute(executor, "clockify.list_workspaces", map[string]any{"roles": []any{"admin", "owner"}}, clockifyTestCredentials); err != nil || query != "roles=admin&roles=owner" {
		t.Fatalf("workspaces: %v %s %#v", err, query, out)
	}
	if _, err := clockifyExecute(executor, "clockify.get_workspace", map[string]any{"workspaceId": "w1"}, clockifyTestCredentials); err != nil || path != "/api/v1/workspaces/w1" {
		t.Fatalf("workspace: %v %s", err, path)
	}
	out, err := clockifyExecute(executor, "clockify.list_projects", map[string]any{"workspaceId": "w1", "page": 2, "page-size": 5, "archived": true}, clockifyTestCredentials)
	if err != nil || query != "archived=true&page=2&page-size=5" {
		t.Fatalf("projects: %v %s", err, query)
	}
	pagination := out.(map[string]any)["pagination"].(map[string]any)
	if pagination["page"] != 2 || pagination["page_size"] != 5 || pagination["last_page"] != true {
		t.Fatalf("pagination = %#v", pagination)
	}
	if _, err := clockifyExecute(executor, "clockify.get_project", map[string]any{"workspaceId": "w1", "projectId": "p1", "hydrated": true}, clockifyTestCredentials); err != nil || query != "hydrated=true" {
		t.Fatalf("project: %v %s", err, query)
	}
	if _, err := clockifyExecute(executor, "clockify.create_project", map[string]any{"workspaceId": "w1", "name": "New", "note": "", "isPublic": true}, clockifyTestCredentials); err != nil {
		t.Fatalf("create project: %v", err)
	}
	if body["name"] != "New" || body["isPublic"] != true || body["note"] != "" {
		t.Fatalf("body = %#v", body)
	}
	if _, err := clockifyExecute(executor, "clockify.update_project", map[string]any{"workspaceId": "w1", "projectId": "p1", "name": "Updated"}, clockifyTestCredentials); err != nil || method != http.MethodPut {
		t.Fatalf("update project: %v %s", err, method)
	}
	if out, err := clockifyExecute(executor, "clockify.delete_project", map[string]any{"workspaceId": "w1", "projectId": "p1"}, clockifyTestCredentials); err != nil || out.(map[string]any)["deleted"] != true {
		t.Fatalf("delete project: %v %#v", err, out)
	}
	if _, err := clockifyExecute(executor, "clockify.list_tasks", map[string]any{"workspaceId": "w1", "projectId": "p1", "is-active": true}, clockifyTestCredentials); err != nil || query != "is-active=true" {
		t.Fatalf("tasks: %v %s", err, query)
	}
	if _, err := clockifyExecute(executor, "clockify.create_task", map[string]any{"workspaceId": "w1", "projectId": "p1", "name": "Task", "assigneeIds": []any{"u1"}}, clockifyTestCredentials); err != nil {
		t.Fatalf("create task: %v", err)
	}
	if body["name"] != "Task" || len(body["assigneeIds"].([]any)) != 1 {
		t.Fatalf("body = %#v", body)
	}
	if _, err := clockifyExecute(executor, "clockify.list_time_entries", map[string]any{"workspaceId": "w1", "userId": "u1", "page": 1}, clockifyTestCredentials); err != nil || query != "page=1" {
		t.Fatalf("time entries: %v %s", err, query)
	}
	if _, err := clockifyExecute(executor, "clockify.create_time_entry", map[string]any{"workspaceId": "w1", "userId": "u1", "start": "2026-01-01T00:00:00Z", "description": "", "tagIds": []any{"tag1"}}, clockifyTestCredentials); err != nil {
		t.Fatalf("create time entry: %v", err)
	}
	if body["start"] != "2026-01-01T00:00:00Z" || body["description"] != "" || len(body["tagIds"].([]any)) != 1 {
		t.Fatalf("body = %#v", body)
	}
}

func TestClockifyInvalidInput(t *testing.T) {
	t.Parallel()
	executor := &clockifyExecutor{client: http.DefaultClient, baseURL: "https://api.clockify.me/api/v1"}

	for _, tc := range []struct {
		name   string
		action string
		input  map[string]any
	}{
		{name: "missing workspace", action: "clockify.get_workspace", input: map[string]any{}},
		{name: "missing project", action: "clockify.get_project", input: map[string]any{"workspaceId": "w1"}},
		{name: "no update fields", action: "clockify.update_project", input: map[string]any{"workspaceId": "w1", "projectId": "p1"}},
		{name: "missing user", action: "clockify.list_time_entries", input: map[string]any{"workspaceId": "w1"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := clockifyExecute(executor, tc.action, tc.input, clockifyTestCredentials)
			providertest.AssertRuntimeCode(t, err, "invalid_input")
		})
	}
}

func TestClockifyUpstreamErrors(t *testing.T) {
	t.Parallel()
	executor := clockifyTestExecutor(t, func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = w.Write([]byte(`{"message":"boom"}`))
	})
	_, err := clockifyExecute(executor, "clockify.get_current_user", nil, clockifyTestCredentials)
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)

	limited := clockifyTestExecutor(t, func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
	})
	_, err = clockifyExecute(limited, "clockify.list_workspaces", nil, clockifyTestCredentials)
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)

	bad := clockifyTestExecutor(t, func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"id":1}`))
	})
	_, err = clockifyExecute(bad, "clockify.list_workspaces", nil, clockifyTestCredentials)
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
}

func TestClockifyCredentialErrors(t *testing.T) {
	t.Parallel()
	executor := &clockifyExecutor{client: http.DefaultClient, baseURL: "https://api.clockify.me/api/v1"}

	for _, credentials := range []string{"", `{}`, `{"apiKey":""}`, `not-json`} {
		_, err := clockifyExecute(executor, "clockify.get_current_user", nil, credentials)
		providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
	}
}
