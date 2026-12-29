package productivity

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const processplanTestCredentials = `{"apiKey":"pp-secret"}`

func newProcessplanTestExecutor(t *testing.T, handler http.HandlerFunc) *processplanExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewProcessplanExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestProcessplanActions(t *testing.T) {
	t.Parallel()

	cases := []struct {
		action string
		input  map[string]any
		method string
		path   string
		query  string
	}{
		{"processplan.list_process_templates", map[string]any{"take": 10, "skip": 5, "filter": "active"}, http.MethodGet, "/process_template_header/list/for/starting", "filter=active&skip=5&take=10"},
		{"processplan.list_process_instances", map[string]any{"processTemplateId": "t1", "status": "active"}, http.MethodGet, "/process_template_header/t1/process_instance_header/list/active", ""},
		{"processplan.list_my_pending_tasks", map[string]any{"take": 5}, http.MethodGet, "/user/me/process_instance_task/list/pending", "take=5"},
		{"processplan.start_process", map[string]any{"processTemplateId": "t/1", "fields": map[string]any{"a": "b"}}, http.MethodPost, "/process_template_header/t%2F1/start", ""},
	}
	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			called := false
			executor := newProcessplanTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				called = true
				if r.Method != tc.method || r.URL.EscapedPath() != tc.path || r.URL.RawQuery != tc.query || r.Header.Get("tkn_id") != "pp-secret" {
					t.Errorf("%s %s?%s tkn_id=%q, want %s %s?%s", r.Method, r.URL.EscapedPath(), r.URL.RawQuery, r.Header.Get("tkn_id"), tc.method, tc.path, tc.query)
				}
				w.Header().Set("Content-Type", "application/json")
				_, _ = w.Write([]byte(`{"process_template_header_list":[],"process_instance_header_list":[],"process_instance_task_list":[],"id":"i1"}`))
			})
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Input: tc.input, Credentials: processplanTestCredentials,
			})
			if err != nil || !called || out == nil {
				t.Fatalf("Execute: out=%v err=%v called=%v", out, err, called)
			}
		})
	}
}

func TestProcessplanValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newProcessplanTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"message":"pp-secret rejected"}`))
	})
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "processplan.start_process", Input: map[string]any{}, Credentials: processplanTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "processplan.list_process_templates", Credentials: `bad`,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "processplan.list_process_templates", Credentials: processplanTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, "provider_error")
	if !strings.Contains(err.Error(), "[REDACTED]") || strings.Contains(err.Error(), "pp-secret") {
		t.Fatalf("secret leaked: %v", err)
	}
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "processplan.unknown", Credentials: processplanTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)
	limited := newProcessplanTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"message":"slow down"}`))
	})
	_, err = limited.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "processplan.list_process_templates", Credentials: processplanTestCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)
}
