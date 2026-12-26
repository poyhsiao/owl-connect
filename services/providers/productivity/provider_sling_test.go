package productivity

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const slingTestCredentials = `{"apiKey":"sling-secret"}`

func newSlingTestExecutor(t *testing.T, handler http.HandlerFunc) *slingExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewSlingExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestSlingActions(t *testing.T) {
	t.Parallel()
	var gotPath, gotAuth, gotQuery string
	executor := newSlingTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		gotPath, gotAuth, gotQuery = r.URL.Path, r.Header.Get("Authorization"), r.URL.RawQuery
		_, _ = w.Write([]byte(`{"id":1}`))
	})

	for _, tc := range []struct {
		action, path string
		input        map[string]any
	}{
		{"sling.get_current_session", "/account/session", nil},
		{"sling.list_users", "/users", map[string]any{"query": "a", "ids": []any{float64(1), float64(2)}}},
		{"sling.get_user", "/users/u1", map[string]any{"userId": "u1"}},
		{"sling.list_groups", "/groups", map[string]any{"type": "location"}},
		{"sling.get_group", "/groups/g1", map[string]any{"groupId": "g1"}},
		{"sling.list_calendar_events", "/calendar/10/users/20", map[string]any{"orgId": "10", "userId": "20", "dates": "2026-12-26", "eventTypes": []any{"shift"}}},
		{"sling.get_shift", "/shifts/s1", map[string]any{"shiftId": "s1", "includeTimesheets": "true"}},
		{"sling.get_detailed_shift", "/shifts/s1/detailed", map[string]any{"shiftId": "s1"}},
		{"sling.list_shift_coworkers", "/shifts/s1/coworkers", map[string]any{"shiftId": "s1"}},
		{"sling.get_current_shift", "/shifts/current", nil},
		{"sling.get_next_shift", "/shifts/next", map[string]any{"referenceDate": "2026-12-26"}},
		{"sling.list_working_users", "/calendar/working", map[string]any{"date": "2026-12-26"}},
		{"sling.list_tasks", "/tasks", map[string]any{"pageSize": float64(20)}},
		{"sling.get_task", "/tasks/t1", map[string]any{"taskId": "t1"}},
	} {
		out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: tc.action, Input: tc.input, Credentials: slingTestCredentials,
		})
		if err != nil {
			t.Fatalf("%s: %v", tc.action, err)
		}
		if gotPath != tc.path || gotAuth != "sling-secret" {
			t.Fatalf("%s got %s auth=%s", tc.action, gotPath, gotAuth)
		}
		if out.(map[string]any)[slingRoutes[tc.action].key] == nil {
			t.Fatalf("%s out=%#v", tc.action, out)
		}
		if tc.action == "sling.list_users" && !strings.Contains(gotQuery, "ids=1%2C2") {
			t.Fatalf("query=%s", gotQuery)
		}
		if tc.action == "sling.list_tasks" && !strings.Contains(gotQuery, "pagesize=20") {
			t.Fatalf("query=%s", gotQuery)
		}
	}
}

func TestSlingValidationAndErrors(t *testing.T) {
	t.Parallel()
	executor := newSlingTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"message":"bad sling-secret"}`))
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "sling.get_user", Credentials: slingTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, "invalid_input")
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "sling.get_current_session", Credentials: slingTestCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
	if strings.Contains(err.Error(), "sling-secret") || !strings.Contains(err.Error(), "[REDACTED]") {
		t.Fatalf("secret leaked: %v", err)
	}
	for _, credentials := range []string{"", "not-json", `{"apiKey":" "}`} {
		_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "sling.get_current_session", Credentials: credentials,
		})
		providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
	}
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "sling.unknown", Credentials: slingTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, "action_not_found")
}
