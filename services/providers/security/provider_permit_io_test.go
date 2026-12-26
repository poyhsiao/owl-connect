package security

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const permitIOTestCredentials = `{"apiKey":"permitsecret"}`

func newPermitIOTestExecutor(t *testing.T, handler http.HandlerFunc) *permitIOExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewPermitIOExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestPermitIOActions(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name     string
		action   string
		input    map[string]any
		method   string
		wantPath string
	}{
		{"list users", "permit_io.list_users", map[string]any{"page": 1, "perPage": 20}, http.MethodGet, "/v2/facts/p1/e1/users"},
		{"get user", "permit_io.get_user", map[string]any{"userId": "u1"}, http.MethodGet, "/v2/facts/p1/e1/users/u1"},
		{"create user", "permit_io.create_user", map[string]any{"key": "u1"}, http.MethodPost, "/v2/facts/p1/e1/users"},
		{"update user", "permit_io.update_user", map[string]any{"userId": "u1", "email": "a@b.com"}, http.MethodPatch, "/v2/facts/p1/e1/users/u1"},
		{"delete user", "permit_io.delete_user", map[string]any{"userId": "u1"}, http.MethodDelete, "/v2/facts/p1/e1/users/u1"},
		{"list tenants", "permit_io.list_tenants", nil, http.MethodGet, "/v2/facts/p1/e1/tenants"},
		{"get tenant", "permit_io.get_tenant", map[string]any{"tenantId": "t1"}, http.MethodGet, "/v2/facts/p1/e1/tenants/t1"},
		{"create tenant", "permit_io.create_tenant", map[string]any{"key": "t1", "name": "T1"}, http.MethodPost, "/v2/facts/p1/e1/tenants"},
		{"update tenant", "permit_io.update_tenant", map[string]any{"tenantId": "t1", "name": "T2"}, http.MethodPatch, "/v2/facts/p1/e1/tenants/t1"},
		{"delete tenant", "permit_io.delete_tenant", map[string]any{"tenantId": "t1"}, http.MethodDelete, "/v2/facts/p1/e1/tenants/t1"},
		{"list role assignments", "permit_io.list_role_assignments", nil, http.MethodGet, "/v2/facts/p1/e1/role_assignments"},
		{"assign role", "permit_io.assign_role", map[string]any{"user": "u1", "role": "admin"}, http.MethodPost, "/v2/facts/p1/e1/role_assignments"},
		{"unassign role", "permit_io.unassign_role", map[string]any{"user": "u1", "role": "admin"}, http.MethodDelete, "/v2/facts/p1/e1/role_assignments"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			executor := newPermitIOTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method != tc.method || r.URL.Path != tc.wantPath {
					t.Errorf("request = %s %s, want %s %s", r.Method, r.URL.Path, tc.method, tc.wantPath)
				}
				if r.Header.Get("Authorization") != "Bearer permitsecret" {
					t.Errorf("authorization = %q", r.Header.Get("Authorization"))
				}
				if tc.wantPath == "/v2/facts/p1/e1/role_assignments" && r.Method == http.MethodGet {
					if r.URL.Query().Get("include_total_count") != "true" {
						t.Errorf("query = %s", r.URL.RawQuery)
					}
				}
				_, _ = w.Write([]byte(`{"ok":true}`))
			})
			input := map[string]any{"projectId": "p1", "environmentId": "e1"}
			for key, value := range tc.input {
				input[key] = value
			}
			result, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Credentials: permitIOTestCredentials, Input: input,
			})
			if err != nil {
				t.Fatalf("Execute(%s) error = %v", tc.action, err)
			}
			if result == nil {
				t.Fatal("nil result")
			}
		})
	}
}

func TestPermitIOValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newPermitIOTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNotFound)
		_, _ = w.Write([]byte(`{"detail":"bad permitsecret"}`))
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "permit_io.list_users", Credentials: `bad`})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "permit_io.list_users", Credentials: permitIOTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "permit_io.get_user", Credentials: permitIOTestCredentials, Input: map[string]any{"projectId": "p1", "environmentId": "e1"}})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "permit_io.unknown", Credentials: permitIOTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "permit_io.list_users", Credentials: permitIOTestCredentials, Input: map[string]any{"projectId": "p1", "environmentId": "e1"}})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)
	if strings.Contains(err.Error(), "permitsecret") {
		t.Fatalf("secret leaked: %v", err)
	}

	limited := newPermitIOTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"message":"slow down"}`))
	})
	_, err = limited.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "permit_io.list_users", Credentials: permitIOTestCredentials,
		Input: map[string]any{"projectId": "p1", "environmentId": "e1"},
	})
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)
}
