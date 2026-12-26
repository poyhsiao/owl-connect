package devtools

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const cratedbCloudTestCredentials = `{"apiKey":"cratedb-secret","key":"cratedb-key"}`

func newCratedbCloudTestExecutor(t *testing.T, handler http.HandlerFunc) *cratedbCloudExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewCratedbCloudExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	return executor
}

func TestCratedbCloudActions(t *testing.T) {
	t.Parallel()

	var seen []string
	executor := newCratedbCloudTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		seen = append(seen, r.Method+" "+r.URL.Path)
		if !strings.HasPrefix(r.Header.Get("Authorization"), "Basic ") {
			t.Errorf("authorization = %q", r.Header.Get("Authorization"))
		}
		switch r.URL.Path {
		case "/api/v2/users/me/":
			_, _ = io.WriteString(w, `{"uid":"u1","email":"dev@example.com","is_superuser":true}`)
		case "/api/v2/organizations/":
			_, _ = io.WriteString(w, `[{"id":"org-1","name":"Acme","plan_type":"free"}]`)
		case "/api/v2/organizations/org-1/":
			_, _ = io.WriteString(w, `{"id":"org-1","name":"Acme"}`)
		case "/api/v2/projects/", "/api/v2/organizations/org-1/projects/":
			_, _ = io.WriteString(w, `[{"id":"proj-1","name":"Main"}]`)
		case "/api/v2/projects/proj-1/":
			_, _ = io.WriteString(w, `{"id":"proj-1","name":"Main"}`)
		case "/api/v2/clusters/", "/api/v2/organizations/org-1/clusters/":
			if r.URL.Path == "/api/v2/clusters/" && r.URL.Query().Get("project_id") != "proj-1" {
				t.Errorf("query = %v", r.URL.Query())
			}
			_, _ = io.WriteString(w, `[{"id":"cl-1","name":"Cluster","num_nodes":3}]`)
		case "/api/v2/clusters/cl-1/":
			_, _ = io.WriteString(w, `{"id":"cl-1","name":"Cluster"}`)
		case "/api/v2/regions/", "/api/v2/organizations/org-1/regions/":
			_, _ = io.WriteString(w, `[{"name":"us-east-1","status":"active"}]`)
		case "/api/v2/products/":
			if r.URL.Query().Get("kind") != "cluster" {
				t.Errorf("query = %v", r.URL.Query())
			}
			_, _ = io.WriteString(w, `[{"id":"p1","specs":{},"deprecated":false},{"id":"p2","deprecated":true}]`)
		default:
			t.Errorf("unexpected path %q", r.URL.Path)
		}
	})

	for _, test := range []struct {
		action string
		input  map[string]any
		field  string
	}{
		{"cratedb_cloud.get_current_user", nil, "user"},
		{"cratedb_cloud.list_organizations", nil, "organizations"},
		{"cratedb_cloud.get_organization", map[string]any{"id": "org-1"}, "organization"},
		{"cratedb_cloud.list_projects", nil, "projects"},
		{"cratedb_cloud.get_project", map[string]any{"id": "proj-1"}, "project"},
		{"cratedb_cloud.list_clusters", map[string]any{"projectId": "proj-1"}, "clusters"},
		{"cratedb_cloud.get_cluster", map[string]any{"id": "cl-1"}, "cluster"},
		{"cratedb_cloud.list_regions", nil, "regions"},
		{"cratedb_cloud.list_products", map[string]any{"kind": "cluster"}, "products"},
	} {
		out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: test.action, Input: test.input, Credentials: cratedbCloudTestCredentials,
		})
		if err != nil {
			t.Fatalf("%s: %v", test.action, err)
		}
		if _, ok := out.(map[string]any)[test.field]; !ok {
			t.Fatalf("%s missing %s: %#v", test.action, test.field, out)
		}
	}
	if len(seen) != 9 {
		t.Fatalf("seen = %v", seen)
	}
}

func TestCratedbCloudValidationCredentialsAndErrors(t *testing.T) {
	t.Parallel()

	executor := newCratedbCloudTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = io.WriteString(w, `{"message":"cratedb-key cratedb-secret failed"}`)
	})

	for _, test := range []struct {
		action      string
		input       map[string]any
		credentials string
		code        string
		status      int
	}{
		{"cratedb_cloud.get_organization", nil, cratedbCloudTestCredentials, "invalid_input", http.StatusUnprocessableEntity},
		{"cratedb_cloud.get_current_user", nil, `{"apiKey":"cratedb-secret"}`, "connection_credential_invalid", http.StatusUnprocessableEntity},
		{"cratedb_cloud.get_current_user", nil, "", "connection_credential_invalid", http.StatusUnprocessableEntity},
	} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: test.action, Input: test.input, Credentials: test.credentials,
		})
		providertest.RequireRuntimeStatus(t, err, test.code, test.status)
	}

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "cratedb_cloud.get_current_user", Credentials: cratedbCloudTestCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
	if got := err.Error(); strings.Contains(got, "cratedb-secret") || strings.Contains(got, "cratedb-key") || !strings.Contains(got, "[REDACTED]") {
		t.Fatalf("message = %q", got)
	}
}
