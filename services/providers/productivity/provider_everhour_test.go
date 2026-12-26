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

const everhourTestCredentials = `{"apiKey":"secret-everhour-key"}`

func newEverhourTestExecutor(t *testing.T, handler http.HandlerFunc) *everhourExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewEverhourExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	return executor
}

func TestEverhourActionRouting(t *testing.T) {
	t.Parallel()

	cases := []struct {
		action string
		input  map[string]any
		method string
		path   string
		query  url.Values
		body   map[string]any
	}{
		{"everhour.get_current_user", nil, http.MethodGet, "/users/me", nil, nil},
		{"everhour.list_users", nil, http.MethodGet, "/team/users", nil, nil},
		{"everhour.list_projects", map[string]any{"limit": float64(3)}, http.MethodGet, "/projects", url.Values{"limit": {"3"}}, nil},
		{"everhour.get_project", map[string]any{"projectId": "p1"}, http.MethodGet, "/projects/p1", nil, nil},
		{"everhour.list_project_tasks", map[string]any{"projectId": "p1", "excludeClosed": true}, http.MethodGet, "/projects/p1/tasks", url.Values{"exclude-closed": {"true"}}, nil},
		{"everhour.get_task", map[string]any{"taskId": "t1"}, http.MethodGet, "/tasks/t1", nil, nil},
		{"everhour.search_tasks", map[string]any{"query": "login"}, http.MethodGet, "/tasks/search", url.Values{"query": {"login"}}, nil},
		{"everhour.list_time_records", map[string]any{"from": "2024-01-01", "to": "2024-01-31"}, http.MethodGet, "/team/time", url.Values{"from": {"2024-01-01"}, "to": {"2024-01-31"}}, nil},
		{"everhour.create_time_record", map[string]any{"time": float64(3600), "date": "2024-01-01", "taskId": "t1"}, http.MethodPost, "/time", nil, map[string]any{"time": float64(3600), "date": "2024-01-01", "task": "t1"}},
		{"everhour.start_timer", map[string]any{"taskId": "t1", "comment": "work"}, http.MethodPost, "/timers", nil, map[string]any{"task": "t1", "comment": "work"}},
		{"everhour.get_current_timer", nil, http.MethodGet, "/timers/current", nil, nil},
		{"everhour.stop_timer", nil, http.MethodDelete, "/timers/current", nil, nil},
	}
	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			var gotMethod, gotPath, gotKey string
			var gotQuery url.Values
			var gotBody map[string]any
			executor := newEverhourTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				gotMethod, gotPath, gotKey, gotQuery = r.Method, r.URL.Path, r.Header.Get("X-Api-Key"), r.URL.Query()
				if r.ContentLength != 0 {
					_ = json.NewDecoder(r.Body).Decode(&gotBody)
				}
				_, _ = io.WriteString(w, `{"id":"x"}`)
			})
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Input: tc.input, Credentials: everhourTestCredentials,
			})
			if err != nil {
				t.Fatalf("%s: %v", tc.action, err)
			}
			if gotMethod != tc.method || gotPath != tc.path || gotKey != "secret-everhour-key" {
				t.Errorf("request = %s %s auth=%q, want %s %s", gotMethod, gotPath, gotKey, tc.method, tc.path)
			}
			for key, want := range tc.query {
				if gotQuery.Get(key) != want[0] {
					t.Errorf("query[%s] = %v, want %v", key, gotQuery[key], want)
				}
			}
			for key, want := range tc.body {
				if gotBody[key] != want {
					t.Errorf("body[%s] = %#v, want %#v", key, gotBody[key], want)
				}
			}
			if out == nil {
				t.Fatal("nil output")
			}
		})
	}
}

func TestEverhourValidationCredentialErrorsAndRedaction(t *testing.T) {
	t.Parallel()

	executor := newEverhourTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, `{}`)
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "everhour.search_tasks", Input: map[string]any{}, Credentials: everhourTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, "invalid_input")

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "everhour.list_time_records", Input: map[string]any{"from": "2024-02-01", "to": "2024-01-01"},
		Credentials: everhourTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, "invalid_input")

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "everhour.get_current_user", Credentials: `{}`,
	})
	providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "everhour.unknown", Credentials: everhourTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, "action_not_found")

	bad := newEverhourTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = io.WriteString(w, `{"message":"invalid secret-everhour-key"}`)
	})
	_, err = bad.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "everhour.get_current_user", Credentials: everhourTestCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
	if strings.Contains(err.Error(), "secret-everhour-key") {
		t.Fatalf("secret leaked in error: %v", err)
	}
}
