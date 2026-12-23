package devtools

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const bugHerdTestCredentials = `{"apiKey":"test-key"}`

func newBugHerdTestExecutor(t *testing.T, handler http.HandlerFunc) *bugHerdExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewBugHerdExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	return executor
}

func bugHerdTestHandler(t *testing.T) http.HandlerFunc {
	t.Helper()

	expectedAuth := "Basic " + base64.StdEncoding.EncodeToString([]byte("test-key:x"))
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != expectedAuth {
			t.Errorf("authorization = %q", r.Header.Get("Authorization"))
		}
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/api_v2/organization.json":
			_, _ = io.WriteString(w, `{"organization":{"id":1,"name":"Org"}}`)
		case r.Method == http.MethodGet && r.URL.Path == "/api_v2/projects.json":
			if r.URL.Query().Get("page") != "2" {
				t.Errorf("query = %v", r.URL.Query())
			}
			_, _ = io.WriteString(w, `{"projects":[{"id":1}],"meta":{"count":1}}`)
		case r.Method == http.MethodPost && r.URL.Path == "/api_v2/projects.json":
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			project := body["project"].(map[string]any)
			if project["name"] != "New" || project["devurl"] != "https://example.com" {
				t.Errorf("body = %#v", body)
			}
			_, _ = io.WriteString(w, `{"project":{"id":2}}`)
		case r.Method == http.MethodGet && r.URL.Path == "/api_v2/projects/active.json":
			_, _ = io.WriteString(w, `{"projects":[]}`)
		case r.Method == http.MethodGet && r.URL.Path == "/api_v2/projects/1.json":
			_, _ = io.WriteString(w, `{"project":{"id":1}}`)
		case r.Method == http.MethodPut && r.URL.Path == "/api_v2/projects/1.json":
			_, _ = io.WriteString(w, `{"project":{"id":1}}`)
		case r.Method == http.MethodGet && r.URL.Path == "/api_v2/projects/1/tasks.json":
			if r.URL.Query().Get("assigned_to_id") != "3" || r.URL.Query().Get("status") != "open" {
				t.Errorf("query = %v", r.URL.Query())
			}
			_, _ = io.WriteString(w, `{"tasks":[],"meta":{}}`)
		case r.Method == http.MethodPost && r.URL.Path == "/api_v2/projects/1/tasks.json":
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			if body["task"].(map[string]any)["description"] != "broken" {
				t.Errorf("body = %#v", body)
			}
			_, _ = io.WriteString(w, `{"task":{"id":5}}`)
		case r.Method == http.MethodGet && r.URL.Path == "/api_v2/projects/1/tasks/5.json":
			_, _ = io.WriteString(w, `{"task":{"id":5}}`)
		case r.Method == http.MethodPut && r.URL.Path == "/api_v2/projects/1/tasks/5.json":
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			if _, ok := body["task"].(map[string]any)["assigned_to_id"]; !ok {
				t.Errorf("body = %#v", body)
			}
			_, _ = io.WriteString(w, `{"task":{"id":5}}`)
		case r.Method == http.MethodGet && r.URL.Path == "/api_v2/projects/1/tasks/5/comments.json":
			_, _ = io.WriteString(w, `{"comments":[]}`)
		case r.Method == http.MethodPost && r.URL.Path == "/api_v2/projects/1/tasks/5/comments.json":
			_, _ = io.WriteString(w, `{"comment":{"id":9}}`)
		case r.Method == http.MethodGet && r.URL.Path == "/api_v2/projects/1/tasks/5/attachments.json":
			_, _ = io.WriteString(w, `{"attachments":[]}`)
		case r.Method == http.MethodPost && r.URL.Path == "/api_v2/projects/1/tasks/5/attachments.json":
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			if body["attachment"].(map[string]any)["file_name"] != "shot.png" {
				t.Errorf("body = %#v", body)
			}
			_, _ = io.WriteString(w, `{"attachment":{"id":3}}`)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}
}

func TestBugHerdActions(t *testing.T) {
	t.Parallel()

	executor := newBugHerdTestExecutor(t, bugHerdTestHandler(t))
	run := func(t *testing.T, action string, input map[string]any) map[string]any {
		t.Helper()
		out, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: action, Input: input, Credentials: bugHerdTestCredentials})
		if err != nil {
			t.Fatalf("%s: %v", action, err)
		}
		return out.(map[string]any)
	}

	if run(t, "bug_herd.show_organization", nil)["organization"].(map[string]any)["name"] != "Org" {
		t.Fatal("show_organization")
	}
	if len(run(t, "bug_herd.list_projects", map[string]any{"page": float64(2)})["projects"].([]any)) != 1 {
		t.Fatal("list_projects")
	}
	run(t, "bug_herd.list_active_projects", nil)
	run(t, "bug_herd.get_project", map[string]any{"project_id": float64(1)})
	run(t, "bug_herd.create_project", map[string]any{"name": "New", "devurl": "https://example.com"})
	run(t, "bug_herd.update_project", map[string]any{"project_id": float64(1), "is_active": true})
	run(t, "bug_herd.list_project_tasks", map[string]any{"project_id": float64(1), "assigned_to_id": float64(3), "status": "open"})
	run(t, "bug_herd.create_task", map[string]any{"project_id": float64(1), "description": "broken"})
	run(t, "bug_herd.get_task", map[string]any{"project_id": float64(1), "task_id": float64(5)})
	run(t, "bug_herd.update_task", map[string]any{"project_id": float64(1), "task_id": float64(5), "assigned_to_id": nil, "tag_names": []any{"bug"}})
	run(t, "bug_herd.list_comments", map[string]any{"project_id": float64(1), "task_id": float64(5)})
	run(t, "bug_herd.create_comment", map[string]any{"project_id": float64(1), "task_id": float64(5), "text": "note"})
	run(t, "bug_herd.list_attachments", map[string]any{"project_id": float64(1), "task_id": float64(5)})
	run(t, "bug_herd.create_attachment_from_url", map[string]any{"project_id": float64(1), "task_id": float64(5), "file_name": "shot.png", "url": "https://example.com/shot.png"})
}

func TestBugHerdErrors(t *testing.T) {
	t.Parallel()

	var status int
	var body string
	executor := newBugHerdTestExecutor(t, func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(status)
		_, _ = io.WriteString(w, body)
	})

	status, body = http.StatusTooManyRequests, `{"error":"slow down"}`
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "bug_herd.show_organization", Credentials: bugHerdTestCredentials})
	providertest.AssertRuntimeCode(t, err, "rate_limited")

	status, body = http.StatusUnauthorized, `{"error":"bad key"}`
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "bug_herd.show_organization", Credentials: bugHerdTestCredentials})
	providertest.AssertRuntimeCode(t, err, "provider_error")

	status, body = http.StatusInternalServerError, `{"error":"boom"}`
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "bug_herd.show_organization", Credentials: bugHerdTestCredentials})
	providertest.AssertRuntimeCode(t, err, "provider_error")

	status, body = http.StatusOK, `not json`
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "bug_herd.show_organization", Credentials: bugHerdTestCredentials})
	providertest.AssertRuntimeCode(t, err, "provider_error")

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "bug_herd.get_project", Input: map[string]any{"project_id": float64(0)}, Credentials: bugHerdTestCredentials})
	providertest.AssertRuntimeCode(t, err, "invalid_input")

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "bug_herd.create_task", Input: map[string]any{"project_id": float64(1)}, Credentials: bugHerdTestCredentials})
	providertest.AssertRuntimeCode(t, err, "invalid_input")

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "bug_herd.update_task", Input: map[string]any{"project_id": float64(1), "task_id": float64(5), "tag_names": []any{""}}, Credentials: bugHerdTestCredentials})
	providertest.AssertRuntimeCode(t, err, "invalid_input")

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "bug_herd.create_attachment_from_url", Input: map[string]any{"project_id": float64(1), "task_id": float64(5), "file_name": "x", "url": "ftp://example.com"}, Credentials: bugHerdTestCredentials})
	providertest.AssertRuntimeCode(t, err, "invalid_input")

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "bug_herd.show_organization"})
	providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "bug_herd.unknown", Credentials: bugHerdTestCredentials})
	providertest.AssertRuntimeCode(t, err, "action_not_found")
}
