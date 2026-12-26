package productivity

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const processStreetTestCredentials = `{"apiKey":"ps-secret"}`

func newProcessStreetTestExecutor(t *testing.T, handler http.HandlerFunc) *processStreetExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewProcessStreetExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestProcessStreetActions(t *testing.T) {
	t.Parallel()

	cases := []struct {
		action string
		input  map[string]any
		method string
		path   string
		query  string
	}{
		{"process_street.list_workflows", map[string]any{"name": "Onboarding", "cursor": "c1"}, http.MethodGet, "/workflows", "_=c1&name=Onboarding"},
		{"process_street.get_workflow", map[string]any{"workflowId": "w/1"}, http.MethodGet, "/workflows/w%2F1", ""},
		{"process_street.create_workflow_run", map[string]any{"workflowId": "w1", "name": "run"}, http.MethodPost, "/workflow-runs", ""},
		{"process_street.list_workflow_runs", map[string]any{"workflowId": "w1", "status": []any{"active", "done"}}, http.MethodGet, "/workflow-runs", "status=active%2Cdone&workflowId=w1"},
		{"process_street.get_workflow_run", map[string]any{"workflowRunId": "r1"}, http.MethodGet, "/workflow-runs/r1", ""},
		{"process_street.list_workflow_tasks", map[string]any{"workflowRunId": "r1"}, http.MethodGet, "/workflow-runs/r1/tasks", ""},
		{"process_street.update_workflow_task", map[string]any{"workflowRunId": "r1", "taskId": "t1", "status": "complete"}, http.MethodPut, "/workflow-runs/r1/tasks/t1", ""},
		{"process_street.list_workflow_form_fields", map[string]any{"workflowId": "w1"}, http.MethodGet, "/workflows/w1/form-fields", ""},
		{"process_street.list_workflow_run_form_fields", map[string]any{"workflowRunId": "r1"}, http.MethodGet, "/workflow-runs/r1/form-fields", ""},
		{"process_street.update_workflow_run_form_fields", map[string]any{"workflowRunId": "r1", "fields": []any{map[string]any{"key": "a", "value": "b"}}}, http.MethodPost, "/workflow-runs/r1/form-fields", ""},
	}
	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			called := false
			executor := newProcessStreetTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				called = true
				if r.Method != tc.method || r.URL.EscapedPath() != tc.path || r.URL.RawQuery != tc.query || r.Header.Get("X-API-Key") != "ps-secret" {
					t.Errorf("%s %s?%s X-API-Key=%q, want %s %s?%s", r.Method, r.URL.EscapedPath(), r.URL.RawQuery, r.Header.Get("X-API-Key"), tc.method, tc.path, tc.query)
				}
				w.Header().Set("Content-Type", "application/json")
				_, _ = w.Write([]byte(`{"id":"r1","workflows":[],"data":[],"tasks":[],"fields":[]}`))
			})
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Input: tc.input, Credentials: processStreetTestCredentials,
			})
			if err != nil || !called || out == nil {
				t.Fatalf("Execute: out=%v err=%v called=%v", out, err, called)
			}
		})
	}
}

func TestProcessStreetValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newProcessStreetTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"error":"ps-secret rejected"}`))
	})
	for _, tc := range []struct {
		action string
		input  map[string]any
	}{
		{"process_street.create_workflow_run", map[string]any{}},
		{"process_street.update_workflow_task", map[string]any{"workflowRunId": "r1", "taskId": "t1"}},
		{"process_street.update_workflow_run_form_fields", map[string]any{"workflowRunId": "r1", "fields": "bad"}},
	} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: tc.action, Input: tc.input, Credentials: processStreetTestCredentials,
		})
		providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)
	}
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "process_street.list_workflows", Credentials: `bad`,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "process_street.list_workflows", Credentials: processStreetTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, "provider_error")
	if !strings.Contains(err.Error(), "[REDACTED]") || strings.Contains(err.Error(), "ps-secret") {
		t.Fatalf("secret leaked: %v", err)
	}
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "process_street.unknown", Credentials: processStreetTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)
	limited := newProcessStreetTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"error":"slow down"}`))
	})
	_, err = limited.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "process_street.list_workflows", Credentials: processStreetTestCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)
}
