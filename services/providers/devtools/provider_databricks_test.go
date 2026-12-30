package devtools

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/google/jsonschema-go/jsonschema"

	"app/services/contract"
	"app/services/providers/providertest"
)

func databricksOutputSchema(t *testing.T, action string) *jsonschema.Resolved {
	t.Helper()

	raw, err := os.ReadFile("../../catalog/databricks.json")
	if err != nil {
		t.Fatalf("read catalog: %v", err)
	}
	var catalog struct {
		Actions []struct {
			ID           string          `json:"id"`
			OutputSchema json.RawMessage `json:"outputSchema"`
		} `json:"actions"`
	}
	if err := json.Unmarshal(raw, &catalog); err != nil {
		t.Fatalf("parse catalog: %v", err)
	}
	for _, spec := range catalog.Actions {
		if spec.ID != action {
			continue
		}
		var schema jsonschema.Schema
		if err := json.Unmarshal(spec.OutputSchema, &schema); err != nil {
			t.Fatalf("%s output schema: %v", action, err)
		}
		resolved, err := schema.Resolve(nil)
		if err != nil {
			t.Fatalf("%s resolve schema: %v", action, err)
		}
		return resolved
	}
	t.Fatalf("no catalog entry for %s", action)
	return nil
}

const databricksTestCredentials = `{"apiKey":"db-secret"}`

func newDatabricksTestExecutor(t *testing.T, handler http.HandlerFunc) *databricksExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewDatabricksExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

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
		want                 map[string]any
	}{
		{"databricks.get_current_user", http.MethodGet, "/api/2.0/preview/scim/v2/Me", nil, `{"userName":"ada"}`, map[string]any{"user": map[string]any{"userName": "ada"}}},
		{"databricks.list_jobs", http.MethodGet, "/api/2.2/jobs/list", map[string]any{"limit": float64(2), "name": "etl"}, `{"jobs":[{"job_id":1}],"has_more":false}`, map[string]any{"jobs": []any{map[string]any{"job_id": float64(1)}}, "hasMore": false}},
		{"databricks.get_job", http.MethodGet, "/api/2.2/jobs/get", map[string]any{"jobId": float64(7)}, `{"settings":{"name":"etl"},"next_page_token":"p2"}`, map[string]any{"job": map[string]any{"settings": map[string]any{"name": "etl"}, "next_page_token": "p2"}, "nextPageToken": "p2"}},
		{"databricks.create_job", http.MethodPost, "/api/2.2/jobs/create", map[string]any{"settings": map[string]any{"name": "etl"}}, `{"job_id":7}`, map[string]any{"jobId": float64(7)}},
		{"databricks.update_job_by_id", http.MethodPost, "/api/2.2/jobs/update", map[string]any{"jobId": float64(7), "newSettings": map[string]any{"name": "new"}}, `{}`, map[string]any{"jobId": 7, "updated": true}},
		{"databricks.delete_job", http.MethodPost, "/api/2.2/jobs/delete", map[string]any{"jobId": float64(7)}, `{}`, map[string]any{"jobId": 7, "deleted": true}},
		{"databricks.run_now_job", http.MethodPost, "/api/2.2/jobs/run-now", map[string]any{"jobId": float64(7)}, `{"run_id":99,"number_in_job":3}`, map[string]any{"runId": float64(99), "numberInJob": float64(3)}},
		{"databricks.list_runs", http.MethodGet, "/api/2.2/jobs/runs/list", map[string]any{"jobId": float64(7), "pageToken": "p1"}, `{"runs":[],"has_more":true,"next_page_token":"p2"}`, map[string]any{"runs": []any{}, "hasMore": true, "nextPageToken": "p2"}},
		{"databricks.get_run_by_id", http.MethodGet, "/api/2.2/jobs/runs/get", map[string]any{"runId": float64(99)}, `{"state":{"life_cycle_state":"TERMINATED"}}`, map[string]any{"run": map[string]any{"state": map[string]any{"life_cycle_state": "TERMINATED"}}}},
		{"databricks.get_run_output", http.MethodGet, "/api/2.2/jobs/runs/get-output", map[string]any{"runId": float64(99)}, `{"notebook_output":{}}`, map[string]any{"runOutput": map[string]any{"notebook_output": map[string]any{}}}},
		{"databricks.cancel_run", http.MethodPost, "/api/2.2/jobs/runs/cancel", map[string]any{"runId": float64(99)}, `{}`, map[string]any{"runId": 99, "cancelled": true}},
		{"databricks.submit_run", http.MethodPost, "/api/2.2/jobs/runs/submit", map[string]any{"run": map[string]any{"tasks": []any{}}}, `{"run_id":100}`, map[string]any{"runId": float64(100)}},
		{"databricks.list_clusters", http.MethodPost, "/api/2.1/clusters/list", map[string]any{"pageSize": float64(5)}, `{"clusters":[]}`, map[string]any{"clusters": []any{}}},
		{"databricks.get_cluster", http.MethodGet, "/api/2.1/clusters/get", map[string]any{"clusterId": "c1"}, `{"cluster_name":"dev"}`, map[string]any{"cluster": map[string]any{"cluster_name": "dev"}}},
		{"databricks.create_cluster", http.MethodPost, "/api/2.1/clusters/create", map[string]any{"cluster": map[string]any{"spark_version": "14.x"}}, `{"cluster_id":"c1"}`, map[string]any{"clusterId": "c1"}},
		{"databricks.edit_cluster", http.MethodPost, "/api/2.1/clusters/edit", map[string]any{"clusterId": "c1", "cluster": map[string]any{"spark_version": "15.x"}}, `{}`, map[string]any{"clusterId": "c1", "edited": true}},
		{"databricks.start_cluster", http.MethodPost, "/api/2.1/clusters/start", map[string]any{"clusterId": "c1"}, `{}`, map[string]any{"clusterId": "c1", "started": true}},
		{"databricks.permanent_delete_cluster", http.MethodPost, "/api/2.1/clusters/permanent-delete", map[string]any{"clusterId": "c1"}, `{}`, map[string]any{"clusterId": "c1", "deleted": true}},
		{"databricks.list_cluster_node_types", http.MethodGet, "/api/2.1/clusters/list-node-types", nil, `{"node_types":[]}`, map[string]any{"nodeTypes": []any{}}},
		{"databricks.list_cluster_zones", http.MethodGet, "/api/2.1/clusters/list-zones", nil, `{"zones":["us-east-1a"],"default_zone":"us-east-1a"}`, map[string]any{"zones": []any{"us-east-1a"}, "defaultZone": "us-east-1a"}},
		{"databricks.list_cluster_spark_versions", http.MethodGet, "/api/2.1/clusters/spark-versions", nil, `{"versions":[]}`, map[string]any{"versions": []any{}}},
		{"databricks.workspace_list", http.MethodGet, "/api/2.0/workspace/list", map[string]any{"path": "/Shared"}, `{"objects":[]}`, map[string]any{"objects": []any{}}},
		{"databricks.workspace_get_status", http.MethodGet, "/api/2.0/workspace/get-status", map[string]any{"path": "/Shared/a"}, `{"object_type":"FILE"}`, map[string]any{"object": map[string]any{"object_type": "FILE"}}},
		{"databricks.workspace_export", http.MethodGet, "/api/2.0/workspace/export", map[string]any{"path": "/Shared/a"}, `{"content":"YWJj","file_type":"SOURCE"}`, map[string]any{"content": "YWJj", "fileType": "SOURCE"}},
		{"databricks.workspace_import", http.MethodPost, "/api/2.0/workspace/import", map[string]any{"path": "/Shared/a", "content": "YWJj"}, `{}`, map[string]any{"path": "/Shared/a", "imported": true}},
		{"databricks.workspace_mkdirs", http.MethodPost, "/api/2.0/workspace/mkdirs", map[string]any{"path": "/Shared/dir"}, `{}`, map[string]any{"path": "/Shared/dir", "created": true}},
		{"databricks.workspace_delete", http.MethodPost, "/api/2.0/workspace/delete", map[string]any{"path": "/Shared/dir"}, `{}`, map[string]any{"path": "/Shared/dir", "deleted": true}},
		{"databricks.create_repo", http.MethodPost, "/api/2.0/repos", map[string]any{"url": "https://github.com/a/b", "branch": "main"}, `{"id":1}`, map[string]any{"repo": map[string]any{"id": float64(1)}}},
		{"databricks.update_repo", http.MethodPatch, "/api/2.0/repos/1", map[string]any{"repoId": "1", "branch": "main"}, `{"id":1}`, map[string]any{"repo": map[string]any{"id": float64(1)}}},
		{"databricks.delete_repo", http.MethodDelete, "/api/2.0/repos/1", map[string]any{"repoId": "1"}, `{}`, map[string]any{"repoId": "1", "deleted": true}},
		{"databricks.list_secret_scopes", http.MethodGet, "/api/2.0/secrets/scopes/list", nil, `{"scopes":[]}`, map[string]any{"scopes": []any{}}},
		{"databricks.list_secrets", http.MethodGet, "/api/2.0/secrets/list", map[string]any{"scope": "s"}, `{"secrets":[]}`, map[string]any{"secrets": []any{}}},
		{"databricks.create_secret_scope", http.MethodPost, "/api/2.0/secrets/scopes/create", map[string]any{"scope": "s"}, `{}`, map[string]any{"scope": "s", "created": true}},
		{"databricks.delete_secret_scope", http.MethodPost, "/api/2.0/secrets/scopes/delete", map[string]any{"scope": "s"}, `{}`, map[string]any{"scope": "s", "deleted": true}},
		{"databricks.put_secret", http.MethodPost, "/api/2.0/secrets/put", map[string]any{"scope": "s", "key": "k", "stringValue": "v"}, `{}`, map[string]any{"scope": "s", "key": "k", "updated": true}},
		{"databricks.delete_secret", http.MethodPost, "/api/2.0/secrets/delete", map[string]any{"scope": "s", "key": "k"}, `{}`, map[string]any{"scope": "s", "key": "k", "deleted": true}},
	}

	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			var gotMethod, gotPath, gotAuth string
			var gotQuery url.Values
			executor := newDatabricksTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				gotMethod, gotPath, gotAuth, gotQuery = r.Method, r.URL.Path, r.Header.Get("Authorization"), r.URL.Query()
				_, _ = io.WriteString(w, tc.response)
			})
			out, err := executor.Execute(devtoolsAllowPrivateContext(), contract.ExecuteRequest{
				ActionID: tc.action, Input: tc.input, Credentials: databricksTestCreds(executor.baseURL),
			})
			if err != nil {
				t.Fatalf("%s: %v", tc.action, err)
			}
			if gotMethod != tc.method || gotPath != tc.path || gotAuth != "Bearer db-secret" {
				t.Errorf("request = %s %s auth=%q", gotMethod, gotPath, gotAuth)
			}
			payload, ok := out.(map[string]any)
			if !ok {
				t.Fatalf("%s payload = %#v", tc.action, out)
			}
			if err := databricksOutputSchema(t, tc.action).Validate(payload); err != nil {
				t.Errorf("%s payload = %#v violates catalog output schema: %v", tc.action, payload, err)
			}
			for key, want := range tc.want {
				if !reflect.DeepEqual(payload[key], want) {
					t.Errorf("%s[%q] = %#v (%T), want %#v (%T)", tc.action, key, payload[key], payload[key], want, want)
				}
			}
			if tc.action == "databricks.list_jobs" && gotQuery.Get("limit") != "2" {
				t.Errorf("query = %v", gotQuery)
			}
			if tc.action == "databricks.list_runs" && gotQuery.Get("page_token") != "p1" {
				t.Errorf("query = %v", gotQuery)
			}
		})
	}
}

func TestDatabricksOutputSchemaRejectsExtraFields(t *testing.T) {
	t.Parallel()

	err := databricksOutputSchema(t, "databricks.delete_job").Validate(map[string]any{
		"jobId": 7, "deleted": true, "extra": "unexpected",
	})
	if err == nil {
		t.Fatal("expected extra field to fail catalog output schema validation")
	}
}

func TestDatabricksRepoIDAcceptsStringOrInteger(t *testing.T) {
	t.Parallel()

	var gotPath string
	executor := newDatabricksTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		_, _ = io.WriteString(w, `{}`)
	})
	for _, tc := range []struct {
		action, wantPath string
		repoID           any
	}{
		{"databricks.update_repo", "/api/2.0/repos/17", float64(17)},
		{"databricks.delete_repo", "/api/2.0/repos/17", float64(17)},
		{"databricks.update_repo", "/api/2.0/repos/ref", "ref"},
		{"databricks.delete_repo", "/api/2.0/repos/ref", "ref"},
	} {
		input := map[string]any{"repoId": tc.repoID}
		if tc.action == "databricks.update_repo" {
			input["branch"] = "main"
		}
		_, err := executor.Execute(devtoolsAllowPrivateContext(), contract.ExecuteRequest{
			ActionID: tc.action, Input: input, Credentials: databricksTestCreds(executor.baseURL),
		})
		if err != nil {
			t.Fatalf("%s(%v): %v", tc.action, tc.repoID, err)
		}
		if gotPath != tc.wantPath {
			t.Errorf("%s(%v) path = %q, want %q", tc.action, tc.repoID, gotPath, tc.wantPath)
		}
	}
	for _, repoID := range []any{"", "  ", float64(0), float64(1.5), true} {
		_, err := executor.Execute(devtoolsAllowPrivateContext(), contract.ExecuteRequest{
			ActionID: "databricks.delete_repo", Input: map[string]any{"repoId": repoID},
			Credentials: databricksTestCreds(executor.baseURL),
		})
		providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)
	}
}

func TestDatabricksQueryIdentity(t *testing.T) {
	t.Parallel()

	executor := newDatabricksTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/2.0/preview/scim/v2/Me" || r.Header.Get("Authorization") != "Bearer db-secret" {
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = io.WriteString(w, `{"message":"invalid db-secret"}`)
			return
		}
		_, _ = io.WriteString(w, `{"userName":"ada@example.com"}`)
	})
	identity, err := executor.QueryIdentity(devtoolsAllowPrivateContext(), databricksTestCreds(executor.baseURL))
	if err != nil || identity != "ada@example.com" {
		t.Fatalf("identity = %q, %v", identity, err)
	}
	_, err = executor.QueryIdentity(devtoolsAllowPrivateContext(), `{"apiKey":"bad","host":"`+executor.baseURL+`"}`)
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)
}

func TestDatabricksRedirectDestinationPolicy(t *testing.T) {
	t.Parallel()

	executor := newDatabricksTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "http://169.254.169.254/latest/meta-data", http.StatusFound)
	})
	_, err := executor.Execute(devtoolsAllowPrivateContext(), contract.ExecuteRequest{
		ActionID: "databricks.get_current_user", Credentials: databricksTestCreds(executor.baseURL),
	})
	providertest.AssertRuntimeCode(t, err, "provider_error")
}

func TestDatabricksHostValidation(t *testing.T) {
	t.Parallel()

	executor := NewDatabricksExecutor()
	for _, creds := range []string{
		databricksTestCreds(""),
		`{"apiKey":"db-secret","host":"http://example.com"}`,
		`{"apiKey":"db-secret","host":"https://user:pass@example.com"}`,
		`{"apiKey":"db-secret","host":"https://example.com/api/2.0"}`,
		`{"apiKey":"db-secret","host":"https://127.0.0.1"}`,
	} {
		_, err := executor.Execute(devtoolsBlockPrivateContext(), contract.ExecuteRequest{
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
		_, err := executor.Execute(devtoolsAllowPrivateContext(), contract.ExecuteRequest{
			ActionID: tc.action, Input: tc.input, Credentials: databricksTestCreds(executor.baseURL),
		})
		providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)
	}

	_, err := executor.Execute(devtoolsAllowPrivateContext(), contract.ExecuteRequest{
		ActionID: "databricks.get_current_user", Credentials: `{}`,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(devtoolsAllowPrivateContext(), contract.ExecuteRequest{
		ActionID: "databricks.unknown", Credentials: databricksTestCreds(executor.baseURL),
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)

	_, err = executor.Execute(devtoolsAllowPrivateContext(), contract.ExecuteRequest{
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
	_, err = okExecutor.Execute(devtoolsAllowPrivateContext(), contract.ExecuteRequest{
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

func TestDatabricksRedirectDoesNotForwardCredential(t *testing.T) {
	t.Parallel()

	var leaked atomic.Int32
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "" {
			leaked.Add(1)
		}
		_, _ = io.WriteString(w, `{}`)
	}))
	t.Cleanup(target.Close)

	executor := newDatabricksTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, target.URL+databricksCurrentUserPath, http.StatusFound)
	})
	_, err := executor.Execute(devtoolsAllowPrivateContext(), contract.ExecuteRequest{
		ActionID: "databricks.get_current_user", Credentials: databricksTestCreds(executor.baseURL),
	})
	providertest.AssertRuntimeCode(t, err, "provider_error")
	if leaked.Load() != 0 {
		t.Fatal("redirect forwarded the Authorization header to another origin")
	}
}
