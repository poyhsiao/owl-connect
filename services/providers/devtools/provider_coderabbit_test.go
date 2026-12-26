package devtools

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

const coderabbitTestCredentials = `{"apiKey":"cr_secret"}`

func newCoderabbitTestExecutor(t *testing.T, handler http.HandlerFunc) *CoderabbitExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewCoderabbitExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	return executor
}

func TestCoderabbitActions(t *testing.T) {
	t.Parallel()

	type captured struct {
		method, uri, auth string
		body              map[string]any
	}
	var calls []captured
	executor := newCoderabbitTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		calls = append(calls, captured{r.Method, r.URL.RequestURI(), r.Header.Get("x-coderabbitai-api-key"), body})
		switch {
		case r.URL.Path == "/v1/users" && r.Method == http.MethodGet:
			_, _ = io.WriteString(w, `{"seats_purchased":10,"seats_assigned":3,"seat_assignment_mode":"manual","users":[{"id":"u1"}],"next_cursor":null}`)
		case r.URL.Path == "/v1/metrics/reviews":
			_, _ = io.WriteString(w, `{"data":[{"count":1}],"next_cursor":"c2"}`)
		case r.URL.Path == "/v1/audit-logs":
			_, _ = io.WriteString(w, `{"data":[{"id":"a1"}],"pagination":{"page":1},"filter_options":{"actions":[]}}`)
		case r.URL.Path == "/v1/roles/permissions":
			_, _ = io.WriteString(w, `{"resource_ids":["r1"],"access_types":["read"]}`)
		case r.URL.Path == "/v1/roles" && r.Method == http.MethodGet:
			_, _ = io.WriteString(w, `{"roles":[{"id":"role_1","name":"Admin"}]}`)
		case strings.HasPrefix(r.URL.Path, "/v1/roles/") && r.Method == http.MethodDelete:
			_, _ = io.WriteString(w, `{}`)
		case strings.HasPrefix(r.URL.Path, "/v1/roles/"):
			_, _ = io.WriteString(w, `{"id":"role_1","name":"Admin"}`)
		case r.URL.Path == "/v1/roles" || r.URL.Path == "/v1/users/seats/assignment":
			_, _ = io.WriteString(w, `{"id":"role_1","mode":"automatic"}`)
		default:
			_, _ = io.WriteString(w, `{"ok":true}`)
		}
	})

	cases := []struct {
		actionID string
		input    map[string]any
		method   string
		uri      string
	}{
		{"coderabbit.list_users", map[string]any{"limit": float64(5)}, http.MethodGet, "/v1/users?limit=5"},
		{"coderabbit.manage_seats", map[string]any{"action": "assign", "userIds": []any{"u1"}}, http.MethodPost, "/v1/users/seats"},
		{"coderabbit.get_seat_assignment_mode", nil, http.MethodGet, "/v1/users/seats/assignment"},
		{"coderabbit.update_seat_assignment_mode", map[string]any{"mode": "automatic"}, http.MethodPost, "/v1/users/seats/assignment"},
		{"coderabbit.change_roles", map[string]any{"role": "Admin", "userIds": []any{"u1"}}, http.MethodPost, "/v1/users/roles"},
		{"coderabbit.get_review_metrics", map[string]any{"startDate": "2026-01-01", "organizationIds": []any{"o1", "o2"}}, http.MethodGet, "/v1/metrics/reviews?organization_ids=o1%2Co2&start_date=2026-01-01"},
		{"coderabbit.list_audit_logs", map[string]any{"pageSize": float64(20)}, http.MethodGet, "/v1/audit-logs?page_size=20"},
		{"coderabbit.list_roles", map[string]any{"includePermissions": true}, http.MethodGet, "/v1/roles?include_permissions=true"},
		{"coderabbit.get_role", map[string]any{"roleId": "role_1"}, http.MethodGet, "/v1/roles/role_1"},
		{"coderabbit.create_role", map[string]any{"name": "Admin", "orgId": "o1"}, http.MethodPost, "/v1/roles"},
		{"coderabbit.update_role", map[string]any{"roleId": "role_1", "name": "Admin2"}, http.MethodPatch, "/v1/roles/role_1"},
		{"coderabbit.delete_role", map[string]any{"roleId": "role_1"}, http.MethodDelete, "/v1/roles/role_1"},
		{"coderabbit.list_role_permissions", nil, http.MethodGet, "/v1/roles/permissions"},
	}
	for _, tc := range cases {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: tc.actionID, Input: tc.input, Credentials: coderabbitTestCredentials,
		})
		if err != nil {
			t.Fatalf("%s: %v", tc.actionID, err)
		}
	}
	if len(calls) != len(cases) {
		t.Fatalf("calls = %d, want %d", len(calls), len(cases))
	}
	for i, tc := range cases {
		if calls[i].method != tc.method || calls[i].uri != tc.uri || calls[i].auth != "cr_secret" {
			t.Fatalf("call %d (%s) = %s %s auth %q", i, tc.actionID, calls[i].method, calls[i].uri, calls[i].auth)
		}
	}
	if calls[1].body["action"] != "assign" || calls[9].body["name"] != "Admin" {
		t.Fatalf("bodies = %#v, %#v", calls[1].body, calls[9].body)
	}
}

func TestCoderabbitErrorsAndRedaction(t *testing.T) {
	t.Parallel()

	executor := newCoderabbitTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/users":
			w.WriteHeader(http.StatusBadRequest)
			_, _ = io.WriteString(w, `{"error":{"message":"bad cr_secret"}}`)
		case "/v1/roles":
			w.WriteHeader(http.StatusTooManyRequests)
			_, _ = io.WriteString(w, `{"message":"slow down"}`)
		default:
			_, _ = io.WriteString(w, `{}`)
		}
	})

	for _, credentials := range []string{"", "not json", `{"apiKey":" "}`} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "coderabbit.list_users", Credentials: credentials,
		})
		providertest.RequireRuntimeStatus(t, err, "connection_credential_invalid", http.StatusUnprocessableEntity)
	}
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "coderabbit.get_role", Input: map[string]any{}, Credentials: coderabbitTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, "invalid_input")

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "coderabbit.list_users", Credentials: coderabbitTestCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadRequest)
	if strings.Contains(err.Error(), "cr_secret") || !strings.Contains(err.Error(), "[REDACTED]") {
		t.Fatalf("secret leaked: %v", err)
	}
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "coderabbit.list_roles", Credentials: coderabbitTestCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)
}
