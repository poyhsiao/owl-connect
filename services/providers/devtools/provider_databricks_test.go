package devtools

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

const databricksTestCredentials = `{"apiKey":"db-secret"}`

func newDatabricksTestExecutor(t *testing.T, handler http.HandlerFunc) *databricksExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewDatabricksExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	executor.allowPrivateNetwork = true

	return executor
}

func databricksTestCreds(baseURL string) string {
	return `{"apiKey":"db-secret","host":"` + baseURL + `"}`
}

func TestDatabricksActions(t *testing.T) {
	t.Parallel()

	cases := []struct {
		action, method, path string
		input                map[string]any
		response             string
		want                 string
	}{
		{"databricks.get_current_user", http.MethodGet, "/api/2.0/preview/scim/v2/Me", nil, `{"userName":"ada"}`, "user"},
		{"databricks.list_jobs", http.MethodGet, "/api/2.2/jobs/list", map[string]any{"limit": float64(2), "name": "etl"}, `{"jobs":[{"job_id":1}],"has_more":false}`, "jobs"},
		{"databricks.get_job", http.MethodGet, "/api/2.2/jobs/get", map[string]any{"jobId": float64(7)}, `{"settings":{"name":"etl"}}`, "job"},
		{"databricks.create_job", http.MethodPost, "/api/2.2/jobs/create", map[string]any{"settings": map[string]any{"name": "etl"}}, `{"job_id":7}`, "jobId"},
		{"databricks.update_job_by_id", http.MethodPost, "/api/2.2/jobs/update", map[string]any{"jobId": float64(7), "newSettings": map[string]any{"name": "new"}}, `{}`, "updated"},
		{"databricks.delete_job", http.MethodPost, "/api/2.2/jobs/delete", map[string]any{"jobId": float64(7)}, `{}`, "deleted"},
		{"databricks.run_now_job", http.MethodPost, "/api/2.2/jobs/run-now", map[string]any{"jobId": float64(7)}, `{"run_id":99}`, "runId"},
		{"databricks.list_runs", http.MethodGet, "/api/2.2/jobs/runs/list", map[string]any{"jobId": float64(7)}, `{"runs":[]}`, "runs"},
		{"databricks.get_run_by_id", http.MethodGet, "/api/2.2/jobs/runs/get", map[string]any{"runId": float64(99)}, `{"state":{"life_cycle_state":"TERMINATED"}}`, "run"},
		{"databricks.get_run_output", http.MethodGet, "/api/2.2/jobs/runs/get-output", map[string]any{"runId": float64(99)}, `{"notebook_output":{}}`, "runOutput"},
		{"databricks.cancel_run", http.MethodPost, "/api/2.2/jobs/runs/cancel", map[string]any{"runId": float64(99)}, `{}`, "cancelled"},
		{"databricks.submit_run", http.MethodPost, "/api/2.2/jobs/runs/submit", map[string]any{"run": map[string]any{"tasks": []any{}}}, `{"run_id":100}`, "runId"},
		{"databricks.list_clusters", http.MethodPost, "/api/2.1/clusters/list", map[string]any{"pageSize": float64(5)}, `{"clusters":[]}`, "clusters"},
		{"databricks.get_cluster", http.MethodGet, "/api/2.1/clusters/get", map[string]any{"clusterId": "c1"}, `{"cluster_name":"dev"}`, "cluster"},
		{"databricks.create_cluster", http.MethodPost, "/api/2.1/clusters/create", map[string]any{"cluster": map[string]any{"spark_version": "14.x"}}, `{"cluster_id":"c1"}`, "clusterId"},
		{"databricks.edit_cluster", http.MethodPost, "/api/2.1/clusters/edit", map[string]any{"clusterId": "c1", "cluster": map[string]any{"spark_version": "15.x"}}, `{}`, "edited"},
		{"databricks.start_cluster", http.MethodPost, "/api/2.1/clusters/start", map[string]any{"clusterId": "c1"}, `{}`, "started"},
		{"databricks.permanent_delete_cluster", http.MethodPost, "/api/2.1/clusters/permanent-delete", map[string]any{"clusterId": "c1"}, `{}`, "deleted"},
		{"databricks.list_cluster_node_types", http.MethodGet, "/api/2.1/clusters/list-node-types", nil, `{"node_types":[]}`, "nodeTypes"},
		{"databricks.list_cluster_zones", http.MethodGet, "/api/2.1/clusters/list-zones", nil, `{"zones":["us-east-1a"],"default_zone":"us-east-1a"}`, "zones"},
		{"databricks.list_cluster_spark_versions", http.MethodGet, "/api/2.1/clusters/spark-versions", nil, `{"versions":[]}`, "versions"},
		{"databricks.workspace_list", http.MethodGet, "/api/2.0/workspace/list", map[string]any{"path": "/Shared"}, `{"objects":[]}`, "objects"},
		{"databricks.workspace_get_status", http.MethodGet, "/api/2.0/workspace/get-status", map[string]any{"path": "/Shared/a"}, `{"object_type":"FILE"}`, "object"},
		{"databricks.workspace_export", http.MethodGet, "/api/2.0/workspace/export", map[string]any{"path": "/Shared/a"}, `{"content":"YWJj"}`, "content"},
		{"databricks.workspace_import", http.MethodPost, "/api/2.0/workspace/import", map[string]any{"path": "/Shared/a", "content": "YWJj"}, `{}`, "imported"},
		{"databricks.workspace_mkdirs", http.MethodPost, "/api/2.0/workspace/mkdirs", map[string]any{"path": "/Shared/dir"}, `{}`, "created"},
		{"databricks.workspace_delete", http.MethodPost, "/api/2.0/workspace/delete", map[string]any{"path": "/Shared/dir"}, `{}`, "deleted"},
		{"databricks.create_repo", http.MethodPost, "/api/2.0/repos", map[string]any{"url": "https://github.com/a/b", "branch": "main"}, `{"id":1}`, "repo"},
		{"databricks.update_repo", http.MethodPatch, "/api/2.0/repos/1", map[string]any{"repoId": "1", "branch": "main"}, `{"id":1}`, "repo"},
		{"databricks.delete_repo", http.MethodDelete, "/api/2.0/repos/1", map[string]any{"repoId": "1"}, `{}`, "deleted"},
		{"databricks.list_secret_scopes", http.MethodGet, "/api/2.0/secrets/scopes/list", nil, `{"scopes":[]}`, "scopes"},
		{"databricks.list_secrets", http.MethodGet, "/api/2.0/secrets/list", map[string]any{"scope": "s"}, `{"secrets":[]}`, "secrets"},
		{"databricks.create_secret_scope", http.MethodPost, "/api/2.0/secrets/scopes/create", map[string]any{"scope": "s"}, `{}`, "created"},
		{"databricks.delete_secret_scope", http.MethodPost, "/api/2.0/secrets/scopes/delete", map[string]any{"scope": "s"}, `{}`, "deleted"},
		{"databricks.put_secret", http.MethodPost, "/api/2.0/secrets/put", map[string]any{"scope": "s", "key": "k", "stringValue": "v"}, `{}`, "updated"},
		{"databricks.delete_secret", http.MethodPost, "/api/2.0/secrets/delete", map[string]any{"scope": "s", "key": "k"}, `{}`, "deleted"},
	}

	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			var gotMethod, gotPath, gotAuth string
			var gotQuery url.Values
			executor := newDatabricksTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				gotMethod, gotPath, gotAuth, gotQuery = r.Method, r.URL.Path, r.Header.Get("Authorization"), r.URL.Query()
				_, _ = io.WriteString(w, tc.response)
			})
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Input: tc.input, Credentials: databricksTestCreds(executor.baseURL),
			})
			if err != nil {
				t.Fatalf("%s: %v", tc.action, err)
			}
			if gotMethod != tc.method || gotPath != tc.path || gotAuth != "Bearer db-secret" {
				t.Errorf("request = %s %s auth=%q", gotMethod, gotPath, gotAuth)
			}
			payload, ok := out.(map[string]any)
			if !ok || payload[tc.want] == nil {
				t.Fatalf("%s payload = %#v", tc.action, out)
			}
			if tc.action == "databricks.list_jobs" && gotQuery.Get("limit") != "2" {
				t.Errorf("query = %v", gotQuery)
			}
		})
	}
}

func TestDatabricksHostValidation(t *testing.T) {
	t.Parallel()

	executor := NewDatabricksExecutor()
	executor.allowPrivateNetwork = false
	for _, creds := range []string{
		databricksTestCreds(""),
		`{"apiKey":"db-secret","host":"http://example.com"}`,
		`{"apiKey":"db-secret","host":"https://user:pass@example.com"}`,
		`{"apiKey":"db-secret","host":"https://example.com/api/2.0"}`,
		`{"apiKey":"db-secret","host":"https://127.0.0.1"}`,
	} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "databricks.get_current_user", Credentials: creds,
		})
		if err == nil {
			t.Errorf("expected host rejection for %s", creds)
		}
	}
}

func TestDatabricksValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newDatabricksTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusForbidden)
		_, _ = io.WriteString(w, `{"error_code":"FORBIDDEN","message":"denied db-secret"}`)
	})

	cases := []struct {
		action string
		input  map[string]any
	}{
		{"databricks.get_job", map[string]any{"jobId": "not-an-int"}},
		{"databricks.create_repo", map[string]any{"url": "https://github.com/a/b", "branch": "main", "tag": "v1"}},
		{"databricks.put_secret", map[string]any{"scope": "s", "key": "k"}},
		{"databricks.update_job_by_id", map[string]any{"jobId": float64(7)}},
		{"databricks.workspace_import", map[string]any{"path": "/Shared/a"}},
	}
	for _, tc := range cases {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: tc.action, Input: tc.input, Credentials: databricksTestCreds(executor.baseURL),
		})
		providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)
	}

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "databricks.get_current_user", Credentials: `{}`,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "databricks.unknown", Credentials: databricksTestCreds(executor.baseURL),
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "databricks.get_current_user", Credentials: databricksTestCreds(executor.baseURL),
	})
	providertest.AssertRuntimeCode(t, err, "provider_error")
	if !strings.Contains(err.Error(), "[REDACTED]") || strings.Contains(err.Error(), "db-secret") {
		t.Fatalf("secret leaked: %v", err)
	}

	var gotBody map[string]any
	okExecutor := newDatabricksTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewDecoder(r.Body).Decode(&gotBody)
		_, _ = io.WriteString(w, `{}`)
	})
	_, err = okExecutor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "databricks.edit_cluster",
		Input:       map[string]any{"clusterId": "c1", "cluster": map[string]any{"cluster_id": "evil", "spark_version": "14.x"}},
		Credentials: databricksTestCreds(okExecutor.baseURL),
	})
	if err != nil {
		t.Fatalf("edit_cluster: %v", err)
	}
	if gotBody["cluster_id"] != "c1" {
		t.Errorf("cluster_id override = %#v", gotBody)
	}
}
