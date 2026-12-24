package security

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const auth0TestCredentials = `{"apiKey":"test-token","domain":"example.us.auth0.com"}`

func TestAuth0ManagementActions(t *testing.T) {
	t.Parallel()

	cases := []struct {
		action string
		input  map[string]any
		method string
		path   string
		query  string
		body   map[string]any
		status int
		body2  string
		key    string
	}{
		{"auth0_management.list_users", map[string]any{"query": "email:x", "page": float64(1), "perPage": float64(5), "includeTotals": true}, http.MethodGet, "/users", "include_totals=true&page=1&per_page=5&q=email%3Ax&search_engine=v3", nil, http.StatusOK, `[{"user_id":"u1"}]`, "users"},
		{"auth0_management.search_users_by_email", map[string]any{"email": "a@b.co"}, http.MethodGet, "/users-by-email", "email=a%40b.co", nil, http.StatusOK, `[{"user_id":"u1"}]`, "users"},
		{"auth0_management.get_user", map[string]any{"userId": "auth0|1"}, http.MethodGet, "/users/auth0%7C1", "", nil, http.StatusOK, `{"user_id":"u1"}`, "user"},
		{"auth0_management.list_roles", map[string]any{"nameFilter": "admin", "page": float64(0)}, http.MethodGet, "/roles", "name_filter=admin&page=0", nil, http.StatusOK, `{"roles":[{"id":"r1"}],"total":1}`, "roles"},
		{"auth0_management.get_role", map[string]any{"roleId": "rol_1"}, http.MethodGet, "/roles/rol_1", "", nil, http.StatusOK, `{"id":"r1"}`, "role"},
		{"auth0_management.list_user_roles", map[string]any{"userId": "u1", "perPage": float64(2)}, http.MethodGet, "/users/u1/roles", "per_page=2", nil, http.StatusOK, `[{"id":"r1"}]`, "roles"},
		{"auth0_management.list_user_permissions", map[string]any{"userId": "u1"}, http.MethodGet, "/users/u1/permissions", "", nil, http.StatusOK, `[{"permission_name":"p"}]`, "permissions"},
		{"auth0_management.list_user_effective_permissions", map[string]any{"userId": "u1"}, http.MethodGet, "/users/u1/effective-permissions", "", nil, http.StatusOK, `[{"permission_name":"p"}]`, "permissions"},
		{"auth0_management.list_user_effective_roles", map[string]any{"userId": "u1"}, http.MethodGet, "/users/u1/effective-roles", "", nil, http.StatusOK, `[{"id":"r1"}]`, "roles"},
		{"auth0_management.assign_roles_to_user", map[string]any{"userId": "u1", "roleIds": []any{"r1", "r2"}}, http.MethodPost, "/users/u1/roles", "", map[string]any{"roles": []any{"r1", "r2"}}, http.StatusNoContent, "", "success"},
		{"auth0_management.remove_roles_from_user", map[string]any{"userId": "u1", "roleIds": []any{"r1"}}, http.MethodDelete, "/users/u1/roles", "", map[string]any{"roles": []any{"r1"}}, http.StatusNoContent, "", "success"},
		{"auth0_management.list_role_permissions", map[string]any{"roleId": "r1"}, http.MethodGet, "/roles/r1/permissions", "", nil, http.StatusOK, `[{"permission_name":"p"}]`, "permissions"},
		{"auth0_management.add_permissions_to_role", map[string]any{"roleId": "r1", "permissions": []any{map[string]any{"permissionName": "read:users", "resourceServerIdentifier": "api"}}}, http.MethodPost, "/roles/r1/permissions", "", map[string]any{"permissions": []any{map[string]any{"permission_name": "read:users", "resource_server_identifier": "api"}}}, http.StatusNoContent, "", "success"},
		{"auth0_management.remove_permissions_from_role", map[string]any{"roleId": "r1", "permissions": []any{map[string]any{"permissionName": "read:users", "resourceServerIdentifier": "api"}}}, http.MethodDelete, "/roles/r1/permissions", "", map[string]any{"permissions": []any{map[string]any{"permission_name": "read:users", "resource_server_identifier": "api"}}}, http.StatusNoContent, "", "success"},
		{"auth0_management.list_role_users", map[string]any{"roleId": "r1", "from": "cursor", "take": float64(10)}, http.MethodGet, "/roles/r1/users", "from=cursor&take=10", nil, http.StatusOK, `[{"user_id":"u1"}]`, "users"},
		{"auth0_management.list_role_users", map[string]any{"roleId": "r1", "page": float64(2), "perPage": float64(10)}, http.MethodGet, "/roles/r1/users", "page=2&per_page=10", nil, http.StatusOK, `[{"user_id":"u1"}]`, "users"},
	}

	for _, tc := range cases {
		var gotMethod, gotPath, gotQuery, gotAuth string
		var gotBody map[string]any
		executor := newAuth0TestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
			gotMethod, gotPath, gotQuery, gotAuth = r.Method, r.URL.EscapedPath(), r.URL.RawQuery, r.Header.Get("Authorization")
			gotBody = nil
			raw, _ := io.ReadAll(r.Body)
			if len(raw) > 0 {
				_ = json.Unmarshal(raw, &gotBody)
			}
			w.WriteHeader(tc.status)
			_, _ = io.WriteString(w, tc.body2)
		})

		out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID:    tc.action,
			Input:       tc.input,
			Credentials: auth0TestCredentials,
		})
		if err != nil {
			t.Fatalf("%s: %v", tc.action, err)
		}
		if gotMethod != tc.method || gotPath != tc.path || gotQuery != tc.query || gotAuth != "Bearer test-token" {
			t.Fatalf("%s request = %s %s?%s auth %s, want %s %s?%s", tc.action, gotMethod, gotPath, gotQuery, gotAuth, tc.method, tc.path, tc.query)
		}
		if tc.body != nil {
			assertAuth0JSONEqual(t, gotBody, tc.body)
		}
		payload := out.(map[string]any)
		if _, ok := payload[tc.key]; !ok {
			t.Fatalf("%s output = %#v, want key %s", tc.action, payload, tc.key)
		}
	}
}

func TestAuth0ManagementInvalidInput(t *testing.T) {
	t.Parallel()

	executor := newAuth0TestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected request %s", r.URL)
	})

	for name, req := range map[string]contract.ExecuteRequest{
		"missing user id": {ActionID: "auth0_management.get_user", Credentials: auth0TestCredentials},
		"role ids":        {ActionID: "auth0_management.assign_roles_to_user", Credentials: auth0TestCredentials, Input: map[string]any{"userId": "u1"}},
		"pagination":      {ActionID: "auth0_management.list_role_users", Credentials: auth0TestCredentials, Input: map[string]any{"roleId": "r1", "page": float64(1), "from": "c"}},
	} {
		_, err := executor.Execute(context.Background(), req)
		providertest.AssertRuntimeCode(t, err, "invalid_input")
		_ = name
	}
}

func TestAuth0ManagementCredentialErrors(t *testing.T) {
	t.Parallel()

	executor := newAuth0TestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected request %s", r.URL)
	})

	for _, credentials := range []string{
		"",
		`{"apiKey":"test-token"}`,
		`{"apiKey":"test-token","domain":"https://example.com/api"}`,
	} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "auth0_management.list_users", Credentials: credentials})
		providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
	}
}

func TestAuth0ManagementUpstreamError(t *testing.T) {
	t.Parallel()

	for status, code := range map[int]string{
		http.StatusUnauthorized:        "provider_error",
		http.StatusBadRequest:          "provider_error",
		http.StatusTooManyRequests:     "rate_limited",
		http.StatusInternalServerError: "provider_error",
	} {
		executor := newAuth0TestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(status)
			_, _ = io.WriteString(w, `{"message":"upstream says no"}`)
		})
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "auth0_management.list_users", Credentials: auth0TestCredentials})
		providertest.AssertRuntimeCode(t, err, code)
	}
}

func newAuth0TestExecutor(t *testing.T, handler http.HandlerFunc) *auth0ManagementExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewAuth0ManagementExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	return executor
}

func assertAuth0JSONEqual(t *testing.T, got, want map[string]any) {
	t.Helper()

	gotJSON, _ := json.Marshal(got)
	wantJSON, _ := json.Marshal(want)
	if string(gotJSON) != string(wantJSON) {
		t.Fatalf("body = %s, want %s", gotJSON, wantJSON)
	}
}
