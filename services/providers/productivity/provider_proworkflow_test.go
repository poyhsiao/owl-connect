package productivity

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const proworkflowTestCredentials = `{"apiKey":"pw-secret"}`

func newProworkflowTestExecutor(t *testing.T, handler http.HandlerFunc) *proworkflowExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewProworkflowExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestProworkflowActions(t *testing.T) {
	t.Parallel()

	cases := []struct {
		action string
		input  map[string]any
		method string
		path   string
		query  string
	}{
		{"proworkflow.list_projects", map[string]any{"q": "web", "pageNumber": 1, "pageSize": 10}, http.MethodGet, "/projects", "pagenumber=1&pagesize=10&q=web"},
		{"proworkflow.get_project", map[string]any{"projectId": 12, "fields": "id,title"}, http.MethodGet, "/projects/12", "fields=id%2Ctitle"},
		{"proworkflow.update_project", map[string]any{"projectId": 12, "title": "New"}, http.MethodPut, "/projects/12", ""},
		{"proworkflow.list_project_items", map[string]any{"projectId": 12, "status": "active"}, http.MethodGet, "/projects/items", "projectid=12&status=active"},
		{"proworkflow.get_project_item", map[string]any{"itemId": 34}, http.MethodGet, "/projects/items/34", ""},
		{"proworkflow.update_project_item", map[string]any{"itemId": 34, "name": "Task"}, http.MethodPut, "/projects/items/34", ""},
	}
	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			called := false
			executor := newProworkflowTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				called = true
				if r.Method != tc.method || r.URL.EscapedPath() != tc.path || r.URL.RawQuery != tc.query || r.Header.Get("apikey") != "pw-secret" {
					t.Errorf("%s %s?%s apikey=%q, want %s %s?%s", r.Method, r.URL.EscapedPath(), r.URL.RawQuery, r.Header.Get("apikey"), tc.method, tc.path, tc.query)
				}
				w.Header().Set("Content-Type", "application/json")
				_, _ = w.Write([]byte(`{"data":[]}`))
			})
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Input: tc.input, Credentials: proworkflowTestCredentials,
			})
			if err != nil || !called || out == nil {
				t.Fatalf("Execute: out=%v err=%v called=%v", out, err, called)
			}
		})
	}
}

func TestProworkflowValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newProworkflowTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"data":["pw-secret rejected"]}`))
	})
	for _, tc := range []struct {
		action string
		input  map[string]any
	}{
		{"proworkflow.get_project", map[string]any{"projectId": 0}},
		{"proworkflow.update_project", map[string]any{"projectId": 1}},
		{"proworkflow.list_projects", map[string]any{"pageNumber": 1}},
		{"proworkflow.update_project_item", map[string]any{"itemId": 1}},
	} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: tc.action, Input: tc.input, Credentials: proworkflowTestCredentials,
		})
		providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)
	}
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "proworkflow.list_projects", Credentials: `bad`,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "proworkflow.list_projects", Credentials: proworkflowTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, "provider_error")
	if !strings.Contains(err.Error(), "[REDACTED]") || strings.Contains(err.Error(), "pw-secret") {
		t.Fatalf("secret leaked: %v", err)
	}
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "proworkflow.unknown", Credentials: proworkflowTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)
	limited := newProworkflowTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"message":"slow down"}`))
	})
	_, err = limited.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "proworkflow.list_projects", Credentials: proworkflowTestCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)
}
