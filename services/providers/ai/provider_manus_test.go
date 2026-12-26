package ai

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const manusCredentials = `{"apiKey":"manus-secret"}`

func newManusTestExecutor(t *testing.T, handler http.HandlerFunc) *manusExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewManusExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	return executor
}

func TestManusActions(t *testing.T) {
	t.Parallel()

	var apiKey string
	var calls []string
	var bodies = map[string]map[string]any{}
	executor := newManusTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		apiKey = r.Header.Get("x-manus-api-key")
		calls = append(calls, r.Method+" "+r.URL.RequestURI())
		if r.Body != nil {
			body := map[string]any{}
			_ = json.NewDecoder(r.Body).Decode(&body)
			bodies[r.Method+" "+r.URL.Path] = body
		}
		_, _ = io.WriteString(w, `{"ok":true,"data":[]}`)
	})
	cases := []struct {
		action string
		input  map[string]any
	}{
		{"manus.create_task", map[string]any{"content": "do something"}},
		{"manus.get_task", map[string]any{"task_id": "t1"}},
		{"manus.list_tasks", map[string]any{"limit": 5}},
		{"manus.list_task_messages", map[string]any{"task_id": "t1"}},
		{"manus.send_message", map[string]any{"task_id": "t1", "content": "follow up"}},
		{"manus.stop_task", map[string]any{"task_id": "t1"}},
		{"manus.delete_task", map[string]any{"task_id": "t1"}},
		{"manus.update_task", map[string]any{"task_id": "t1"}},
		{"manus.confirm_task_action", map[string]any{"task_id": "t1"}},
		{"manus.create_project", map[string]any{"name": "P"}},
		{"manus.list_projects", nil},
		{"manus.list_connectors", nil},
		{"manus.list_skills", map[string]any{"project_id": "p1"}},
		{"manus.list_agents", nil},
		{"manus.get_agent", map[string]any{"agent_id": "a1"}},
		{"manus.update_agent", map[string]any{"agent_id": "a1"}},
		{"manus.list_online_browser_clients", nil},
	}
	for _, tc := range cases {
		if _, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: tc.action, Input: tc.input, Credentials: manusCredentials,
		}); err != nil {
			t.Fatalf("%s: %v", tc.action, err)
		}
	}
	if apiKey != "manus-secret" {
		t.Fatalf("api key = %q", apiKey)
	}
	if bodies["POST /v2/task.create"]["message"].(map[string]any)["content"] != "do something" {
		t.Fatalf("create body = %#v", bodies["POST /v2/task.create"])
	}
	if bodies["POST /v2/task.sendMessage"]["task_id"] != "t1" {
		t.Fatalf("send body = %#v", bodies["POST /v2/task.sendMessage"])
	}
	if calls[1] != "GET /v2/task.detail?task_id=t1" {
		t.Fatalf("get_task call = %q", calls[1])
	}
}

func TestManusValidationAndCredentialErrors(t *testing.T) {
	t.Parallel()

	executor := newManusTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
	})
	for _, request := range []contract.ExecuteRequest{
		{ActionID: "manus.create_task"},
		{ActionID: "manus.send_message", Input: map[string]any{"task_id": "t1"}},
		{ActionID: "manus.send_message", Input: map[string]any{"content": "hi"}},
	} {
		request.Credentials = manusCredentials
		_, err := executor.Execute(context.Background(), request)
		providertest.RequireRuntimeStatus(t, err, "invalid_input", http.StatusUnprocessableEntity)
	}
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "manus.unknown", Credentials: manusCredentials})
	providertest.RequireRuntimeStatus(t, err, "action_not_found", http.StatusNotFound)
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "manus.list_projects"})
	providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
}

func TestManusUpstreamErrorsAndRedaction(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		name   string
		status int
		body   string
		code   string
		want   int
	}{
		{"bad request", http.StatusBadRequest, `{"ok":false,"error":{"message":"invalid"}}`, "invalid_input", http.StatusUnprocessableEntity},
		{"rate limited", http.StatusTooManyRequests, `{"ok":false,"error":{"message":"slow"}}`, "rate_limited", http.StatusTooManyRequests},
		{"unauthorized", http.StatusUnauthorized, `{"ok":false,"error":{"message":"manus-secret rejected"}}`, "provider_error", http.StatusBadGateway},
		{"server", http.StatusInternalServerError, ``, "provider_error", http.StatusBadGateway},
		{"ok false with 200", http.StatusOK, `{"ok":false,"error":{"message":"manus-secret denied"}}`, "provider_error", http.StatusBadGateway},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			executor := newManusTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(tc.status)
				_, _ = io.WriteString(w, tc.body)
			})
			_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: "manus.list_projects", Credentials: manusCredentials,
			})
			providertest.RequireRuntimeStatus(t, err, tc.code, tc.want)
			if strings.Contains(err.Error(), "manus-secret") {
				t.Fatalf("credential leaked in error: %v", err)
			}
		})
	}
}
