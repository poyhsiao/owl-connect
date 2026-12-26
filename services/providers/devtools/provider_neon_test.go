package devtools

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const neonTestCredentials = `{"apiKey":"neon-secret"}`

func newNeonTestExecutor(t *testing.T, handler http.HandlerFunc) *neonExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewNeonExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestNeonActions(t *testing.T) {
	t.Parallel()

	cases := []struct {
		action string
		input  map[string]any
		method string
		path   string
		query  string
		body   map[string]any
	}{
		{"neon.get_current_user", nil, http.MethodGet, "/users/me", "", nil},
		{"neon.list_projects", map[string]any{"search": "app", "limit": 10, "orgId": "org-1", "recoverable": true}, http.MethodGet, "/projects", "limit=10&org_id=org-1&recoverable=true&search=app", nil},
		{"neon.get_project", map[string]any{"projectId": "p1"}, http.MethodGet, "/projects/p1", "", nil},
		{"neon.create_project", map[string]any{"name": "demo", "regionId": "aws-us-east-1", "branchName": "main"}, http.MethodPost, "/projects", "", map[string]any{"project": map[string]any{"name": "demo", "region_id": "aws-us-east-1", "branch": map[string]any{"name": "main"}}}},
		{"neon.update_project", map[string]any{"projectId": "p1", "name": "renamed"}, http.MethodPatch, "/projects/p1", "", map[string]any{"project": map[string]any{"name": "renamed"}}},
		{"neon.delete_project", map[string]any{"projectId": "p1"}, http.MethodDelete, "/projects/p1", "", nil},
		{"neon.list_branches", map[string]any{"projectId": "p1", "sortBy": "name", "limit": 5}, http.MethodGet, "/projects/p1/branches", "limit=5&sort_by=name", nil},
		{"neon.get_branch", map[string]any{"projectId": "p1", "branchId": "b1"}, http.MethodGet, "/projects/p1/branches/b1", "", nil},
		{"neon.create_branch", map[string]any{"projectId": "p1", "name": "dev", "parentId": "b1"}, http.MethodPost, "/projects/p1/branches", "", map[string]any{"branch": map[string]any{"name": "dev", "parent_id": "b1"}}},
		{"neon.update_branch", map[string]any{"projectId": "p1", "branchId": "b1", "protected": true}, http.MethodPatch, "/projects/p1/branches/b1", "", map[string]any{"branch": map[string]any{"protected": true}}},
		{"neon.delete_branch", map[string]any{"projectId": "p1", "branchId": "b1"}, http.MethodDelete, "/projects/p1/branches/b1", "", nil},
		{"neon.list_databases", map[string]any{"projectId": "p1", "branchId": "b1"}, http.MethodGet, "/projects/p1/branches/b1/databases", "", nil},
		{"neon.get_database", map[string]any{"projectId": "p1", "branchId": "b1", "databaseName": "neondb"}, http.MethodGet, "/projects/p1/branches/b1/databases/neondb", "", nil},
		{"neon.create_database", map[string]any{"projectId": "p1", "branchId": "b1", "name": "app", "ownerName": "owner"}, http.MethodPost, "/projects/p1/branches/b1/databases", "", map[string]any{"database": map[string]any{"name": "app", "owner_name": "owner"}}},
		{"neon.update_database", map[string]any{"projectId": "p1", "branchId": "b1", "databaseName": "app", "newName": "app2"}, http.MethodPatch, "/projects/p1/branches/b1/databases/app", "", map[string]any{"database": map[string]any{"name": "app2"}}},
		{"neon.delete_database", map[string]any{"projectId": "p1", "branchId": "b1", "databaseName": "app"}, http.MethodDelete, "/projects/p1/branches/b1/databases/app", "", nil},
		{"neon.list_operations", map[string]any{"projectId": "p1", "cursor": "c", "limit": 2}, http.MethodGet, "/projects/p1/operations", "cursor=c&limit=2", nil},
		{"neon.get_operation", map[string]any{"projectId": "p1", "operationId": "op1"}, http.MethodGet, "/projects/p1/operations/op1", "", nil},
	}

	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			called := false
			executor := newNeonTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				called = true
				if r.Method != tc.method || r.URL.Path != tc.path || r.URL.RawQuery != tc.query {
					t.Errorf("%s %s?%s, want %s %s?%s", r.Method, r.URL.Path, r.URL.RawQuery, tc.method, tc.path, tc.query)
				}
				if r.Header.Get("Authorization") != "Bearer neon-secret" {
					t.Errorf("missing bearer auth")
				}
				if tc.body != nil {
					var got map[string]any
					if err := json.NewDecoder(r.Body).Decode(&got); err != nil {
						t.Fatalf("decode body: %v", err)
					}
					wantJSON, _ := json.Marshal(tc.body)
					gotJSON, _ := json.Marshal(got)
					if string(gotJSON) != string(wantJSON) {
						t.Errorf("body = %s, want %s", gotJSON, wantJSON)
					}
				}
				w.Header().Set("Content-Type", "application/json")
				_, _ = w.Write([]byte(`{"ok":true}`))
			})
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Input: tc.input, Credentials: neonTestCredentials,
			})
			if err != nil {
				t.Fatalf("Execute: %v", err)
			}
			if !called || out == nil {
				t.Fatal("upstream not called or nil output")
			}
		})
	}
}

func TestNeonValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newNeonTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusBadRequest)
		_, _ = w.Write([]byte(`{"message":"neon-secret rejected"}`))
	})

	invalid := []struct {
		action string
		input  map[string]any
	}{
		{"neon.get_project", map[string]any{}},
		{"neon.create_project", map[string]any{}},
		{"neon.update_project", map[string]any{"projectId": "p1"}},
		{"neon.create_branch", map[string]any{"projectId": "p1", "name": "x", "parentLsn": "1", "parentTimestamp": "t"}},
		{"neon.create_database", map[string]any{"projectId": "p1", "branchId": "b1", "name": "app"}},
		{"neon.update_database", map[string]any{"projectId": "p1", "branchId": "b1", "databaseName": "app"}},
	}
	for _, tc := range invalid {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: tc.action, Input: tc.input, Credentials: neonTestCredentials,
		})
		providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)
	}

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "neon.get_current_user", Credentials: `not-json`,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "neon.get_current_user", Credentials: neonTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, "provider_error")
	if !strings.Contains(err.Error(), "[REDACTED]") || strings.Contains(err.Error(), "neon-secret") {
		t.Fatalf("secret leaked: %v", err)
	}

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "neon.unknown", Credentials: neonTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)

	limited := newNeonTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"message":"slow down"}`))
	})
	_, err = limited.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "neon.get_current_user", Credentials: neonTestCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)
}
