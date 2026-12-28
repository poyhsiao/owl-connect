package devtools

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const terraformTestCredentials = `{"apiKey":"terraform-secret"}`

func newTerraformTestExecutor(t *testing.T, handler http.HandlerFunc) *terraformExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewTerraformExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestTerraformActions(t *testing.T) {
	t.Parallel()

	cases := []struct {
		action    string
		input     map[string]any
		wantPath  string
		wantQuery map[string]string
		wantKey   string
	}{
		{action: "terraform.get_account_details", wantPath: "/account/details", wantKey: "user"},
		{action: "terraform.list_organizations", input: map[string]any{"pageNumber": float64(2)}, wantPath: "/organizations", wantQuery: map[string]string{"page[number]": "2"}, wantKey: "organizations"},
		{action: "terraform.get_organization", input: map[string]any{"organizationName": "acme"}, wantPath: "/organizations/acme", wantKey: "organization"},
		{action: "terraform.list_workspaces", input: map[string]any{"organizationName": "acme"}, wantPath: "/organizations/acme/workspaces", wantKey: "workspaces"},
		{action: "terraform.get_workspace_by_id", input: map[string]any{"workspaceId": "ws-1"}, wantPath: "/workspaces/ws-1", wantKey: "workspace"},
		{action: "terraform.get_workspace_by_name", input: map[string]any{"organizationName": "acme", "workspaceName": "prod"}, wantPath: "/organizations/acme/workspaces/prod", wantKey: "workspace"},
		{action: "terraform.list_workspace_runs", input: map[string]any{"workspaceId": "ws-1", "statuses": []any{"applied", "planned"}}, wantPath: "/workspaces/ws-1/runs", wantQuery: map[string]string{"filter[status]": "applied,planned"}, wantKey: "runs"},
		{action: "terraform.get_run", input: map[string]any{"runId": "run-1"}, wantPath: "/runs/run-1", wantKey: "run"},
	}

	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			t.Parallel()
			executor := newTerraformTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method != http.MethodGet || r.URL.Path != tc.wantPath {
					t.Errorf("request = %s %s, want GET %s", r.Method, r.URL.Path, tc.wantPath)
				}
				if got := r.Header.Get("Authorization"); got != "Bearer terraform-secret" {
					t.Errorf("authorization = %q", got)
				}
				if got := r.Header.Get("accept"); got != "application/vnd.api+json" {
					t.Errorf("accept = %q", got)
				}
				for key, want := range tc.wantQuery {
					if got := r.URL.Query().Get(key); got != want {
						t.Errorf("query[%s] = %q, want %q", key, got, want)
					}
				}
				if strings.HasPrefix(tc.action, "terraform.list_") {
					_, _ = w.Write([]byte(`{"data":[{"id":"1","type":"resource","attributes":{}}]}`))
					return
				}
				_, _ = w.Write([]byte(`{"data":{"id":"1","type":"resource","attributes":{}}}`))
			})
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Credentials: terraformTestCredentials, Input: tc.input,
			})
			if err != nil {
				t.Fatalf("Execute: %v", err)
			}
			object, ok := out.(map[string]any)
			if !ok {
				t.Fatalf("output = %T, want object", out)
			}
			if _, ok := object[tc.wantKey]; !ok {
				t.Fatalf("output missing %q: %v", tc.wantKey, object)
			}
		})
	}
}

func TestTerraformValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newTerraformTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"errors":[{"detail":"terraform-secret rejected"}]}`))
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "terraform.get_account_details", Credentials: "bad"})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "terraform.get_organization", Credentials: terraformTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "terraform.list_organizations", Credentials: terraformTestCredentials, Input: map[string]any{"pageSize": float64(0)}})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "terraform.get_account_details", Credentials: terraformTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrProviderRequest.Code)
	if !strings.Contains(err.Error(), "[REDACTED]") || strings.Contains(err.Error(), "terraform-secret") {
		t.Fatalf("secret leaked: %v", err)
	}

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "terraform.unknown", Credentials: terraformTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)
}
