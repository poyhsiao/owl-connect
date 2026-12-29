package productivity

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const planeTestCredentials = `{"apiKey":"plane-secret"}`

func newPlaneTestExecutor(t *testing.T, handler http.HandlerFunc) *planeExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewPlaneExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestPlaneActions(t *testing.T) {
	t.Parallel()
	base := map[string]any{"workspace_slug": "acme", "project_id": "p1"}
	cases := []struct {
		action     string
		input      map[string]any
		wantMethod string
		wantPath   string
		response   string
		check      func(t *testing.T, out any)
	}{
		{
			action: "plane.get_current_user", wantPath: "/api/v1/users/me/",
			response: `{"id":"u1","email":"alice@example.com"}`,
			check: func(t *testing.T, out any) {
				if out.(map[string]any)["item"].(map[string]any)["id"] != "u1" {
					t.Fatalf("out = %v", out)
				}
			},
		},
		{
			action: "plane.list_projects", input: map[string]any{"workspace_slug": "acme"},
			wantPath: "/api/v1/workspaces/acme/projects/", response: `{"results":[{"id":"p1"}]}`,
		},
		{
			action: "plane.get_project", input: base,
			wantPath: "/api/v1/workspaces/acme/projects/p1/", response: `{"id":"p1"}`,
		},
		{
			action: "plane.list_work_items", input: base,
			wantPath: "/api/v1/workspaces/acme/projects/p1/work-items/", response: `{"results":[{"id":"w1"}]}`,
		},
		{
			action: "plane.get_work_item", input: map[string]any{"workspace_slug": "acme", "project_id": "p1", "work_item_id": "w1"},
			wantPath: "/api/v1/workspaces/acme/projects/p1/work-items/w1/", response: `{"id":"w1"}`,
		},
		{
			action: "plane.create_work_item", input: map[string]any{"workspace_slug": "acme", "project_id": "p1", "name": "Task"},
			wantMethod: http.MethodPost, wantPath: "/api/v1/workspaces/acme/projects/p1/work-items/", response: `{"id":"w2"}`,
		},
		{
			action: "plane.update_work_item", input: map[string]any{"workspace_slug": "acme", "project_id": "p1", "work_item_id": "w1", "name": "New"},
			wantMethod: http.MethodPatch, wantPath: "/api/v1/workspaces/acme/projects/p1/work-items/w1/", response: `{"id":"w1"}`,
		},
		{
			action: "plane.delete_work_item", input: map[string]any{"workspace_slug": "acme", "project_id": "p1", "work_item_id": "w1"},
			wantMethod: http.MethodDelete, wantPath: "/api/v1/workspaces/acme/projects/p1/work-items/w1/", response: ``,
			check: func(t *testing.T, out any) {
				if out.(map[string]any)["deleted"] != true {
					t.Fatalf("out = %v", out)
				}
			},
		},
		{
			action: "plane.list_states", input: base,
			wantPath: "/api/v1/workspaces/acme/projects/p1/states/", response: `{"results":[]}`,
		},
		{
			action: "plane.list_labels", input: base,
			wantPath: "/api/v1/workspaces/acme/projects/p1/labels/", response: `{"results":[]}`,
		},
		{
			action: "plane.list_project_members", input: base,
			wantPath: "/api/v1/workspaces/acme/projects/p1/project-members/", response: `{"results":[{"id":"m1"}]}`,
			check: func(t *testing.T, out any) {
				if len(out.(map[string]any)["members"].([]any)) != 1 {
					t.Fatalf("out = %v", out)
				}
			},
		},
	}
	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			t.Parallel()
			method := tc.wantMethod
			if method == "" {
				method = http.MethodGet
			}
			executor := newPlaneTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method != method || r.URL.Path != tc.wantPath || r.Header.Get("X-API-Key") != "plane-secret" {
					t.Errorf("request = %s %s key=%q", r.Method, r.URL.Path, r.Header.Get("X-API-Key"))
				}
				_, _ = w.Write([]byte(tc.response))
			})
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Credentials: planeTestCredentials, Input: tc.input,
			})
			if err != nil {
				t.Fatalf("Execute: %v", err)
			}
			if tc.check != nil {
				tc.check(t, out)
			}
		})
	}
}

func TestPlaneErrors(t *testing.T) {
	t.Parallel()
	executor := newPlaneTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"detail":"bad plane-secret"}`))
	})
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "plane.get_current_user", Credentials: planeTestCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
	if !strings.Contains(err.Error(), "[REDACTED]") || strings.Contains(err.Error(), "plane-secret") {
		t.Fatalf("secret leaked: %v", err)
	}
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "plane.get_current_user"})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "plane.list_projects", Credentials: planeTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "plane.unknown", Credentials: planeTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)
}
