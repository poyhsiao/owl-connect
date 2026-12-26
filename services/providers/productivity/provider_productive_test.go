package productivity

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const productiveTestCredentials = `{"apiKey":"prod-secret","organizationId":"42"}`

func newProductiveTestExecutor(t *testing.T, handler http.HandlerFunc) *productiveExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewProductiveExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestProductiveActions(t *testing.T) {
	t.Parallel()

	cases := []struct {
		action string
		input  map[string]any
		method string
		path   string
	}{
		{"productive.list_tasks", map[string]any{"pageNumber": 1, "pageSize": 10}, http.MethodGet, "/tasks?page%5Bnumber%5D=1&page%5Bsize%5D=10"},
		{"productive.get_task", map[string]any{"taskId": "t1", "include": "project"}, http.MethodGet, "/tasks/t1?include=project"},
		{"productive.create_task", map[string]any{"title": "New"}, http.MethodPost, "/tasks"},
		{"productive.update_task", map[string]any{"taskId": "t1", "title": "Updated"}, http.MethodPatch, "/tasks/t1"},
		{"productive.list_time_entries", map[string]any{"sort": "-date"}, http.MethodGet, "/time_entries?sort=-date"},
		{"productive.create_time_entry", map[string]any{"date": "2026-01-01", "time": "3600", "personId": "1", "serviceId": "2"}, http.MethodPost, "/time_entries"},
		{"productive.update_time_entry", map[string]any{"timeEntryId": "te1", "note": "hi"}, http.MethodPatch, "/time_entries/te1"},
		{"productive.delete_time_entry", map[string]any{"timeEntryId": "te1"}, http.MethodDelete, "/time_entries/te1"},
	}
	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			called := false
			executor := newProductiveTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				called = true
				got := r.URL.EscapedPath()
				if r.URL.RawQuery != "" {
					got += "?" + r.URL.RawQuery
				}
				if r.Method != tc.method || got != tc.path || r.Header.Get("x-auth-token") != "prod-secret" || r.Header.Get("x-organization-id") != "42" {
					t.Errorf("%s %s auth=%q org=%q, want %s %s", r.Method, got, r.Header.Get("x-auth-token"), r.Header.Get("x-organization-id"), tc.method, tc.path)
				}
				if tc.method == http.MethodDelete {
					w.WriteHeader(http.StatusNoContent)
					return
				}
				w.Header().Set("Content-Type", "application/vnd.api+json")
				_, _ = w.Write([]byte(`{"data":{"id":"1","type":"tasks","attributes":{}}}`))
			})
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Input: tc.input, Credentials: productiveTestCredentials,
			})
			if err != nil || !called || out == nil {
				t.Fatalf("Execute: out=%v err=%v called=%v", out, err, called)
			}
		})
	}
}

func TestProductiveValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newProductiveTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"errors":[{"detail":"prod-secret rejected"}]}`))
	})
	for _, tc := range []struct {
		action string
		input  map[string]any
	}{
		{"productive.create_task", map[string]any{}},
		{"productive.update_task", map[string]any{"taskId": "t1"}},
		{"productive.create_time_entry", map[string]any{"date": "2026-01-01"}},
	} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: tc.action, Input: tc.input, Credentials: productiveTestCredentials,
		})
		providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)
	}
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "productive.list_tasks", Credentials: `{"apiKey":"prod-secret"}`,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "productive.list_tasks", Credentials: productiveTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, "provider_error")
	if !strings.Contains(err.Error(), "[REDACTED]") || strings.Contains(err.Error(), "prod-secret") {
		t.Fatalf("secret leaked: %v", err)
	}
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "productive.unknown", Credentials: productiveTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)
	limited := newProductiveTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"error":"slow down"}`))
	})
	_, err = limited.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "productive.list_tasks", Credentials: productiveTestCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)
}
