package productivity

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

const n8nTestCredentials = `{"apiKey":"n8n-secret","instanceUrl":"https://n8n.example.com"}`

func newN8nTestExecutor(t *testing.T, handler http.HandlerFunc) *n8nExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewN8nExecutor()
	executor.client = server.Client()
	executor.baseURLForInstance = func(_ string) (string, error) { return server.URL, nil }

	return executor
}

func TestN8nActions(t *testing.T) {
	t.Parallel()

	var gotMethod, gotPath, gotKey string
	var gotBody map[string]any
	executor := newN8nTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		gotMethod, gotPath, gotKey = r.Method, r.URL.Path, r.Header.Get("X-N8n-API-Key")
		_ = json.NewDecoder(r.Body).Decode(&gotBody)
		_, _ = io.WriteString(w, `{"id":"1","data":[]}`)
	})

	idInput := map[string]any{"workflowId": "wf1"}
	execInput := map[string]any{"executionId": float64(42)}
	tableInput := map[string]any{"dataTableId": "dt1"}
	rowInput := map[string]any{"dataTableId": "dt1", "filter": map[string]any{"a": "b"}, "data": map[string]any{"c": "d"}}
	cases := []struct {
		action, method, path string
		input                map[string]any
	}{
		{"n8n.activate_workflow", http.MethodPost, "/workflows/wf1/activate", idInput},
		{"n8n.archive_workflow", http.MethodPost, "/workflows/wf1/archive", idInput},
		{"n8n.deactivate_workflow", http.MethodPost, "/workflows/wf1/deactivate", idInput},
		{"n8n.unarchive_workflow", http.MethodPost, "/workflows/wf1/unarchive", idInput},
		{"n8n.create_data_table", http.MethodPost, "/data-tables", map[string]any{"name": "t", "columns": []any{map[string]any{"name": "a"}}}},
		{"n8n.create_data_table_column", http.MethodPost, "/data-tables/dt1/columns", map[string]any{"dataTableId": "dt1", "name": "a", "type": "string"}},
		{"n8n.create_tag", http.MethodPost, "/tags", map[string]any{"name": "vip"}},
		{"n8n.create_variable", http.MethodPost, "/variables", map[string]any{"key": "k", "value": "v"}},
		{"n8n.delete_data_table", http.MethodDelete, "/data-tables/dt1", tableInput},
		{"n8n.delete_data_table_column", http.MethodDelete, "/data-tables/dt1/columns/col1", map[string]any{"dataTableId": "dt1", "columnId": "col1"}},
		{"n8n.delete_tag", http.MethodDelete, "/tags/tag1", map[string]any{"tagId": "tag1"}},
		{"n8n.delete_variable", http.MethodDelete, "/variables/var1", map[string]any{"variableId": "var1"}},
		{"n8n.get_data_table", http.MethodGet, "/data-tables/dt1", tableInput},
		{"n8n.get_execution", http.MethodGet, "/executions/42", execInput},
		{"n8n.get_execution_tags", http.MethodGet, "/executions/42/tags", execInput},
		{"n8n.get_insights_summary", http.MethodGet, "/insights/summary", map[string]any{}},
		{"n8n.get_workflow", http.MethodGet, "/workflows/wf1", idInput},
		{"n8n.get_workflow_tags", http.MethodGet, "/workflows/wf1/tags", idInput},
		{"n8n.insert_data_table_rows", http.MethodPost, "/data-tables/dt1/rows", map[string]any{"dataTableId": "dt1", "data": []any{map[string]any{"a": "b"}}}},
		{"n8n.list_data_table_columns", http.MethodGet, "/data-tables/dt1/columns", tableInput},
		{"n8n.list_data_table_rows", http.MethodGet, "/data-tables/dt1/rows", tableInput},
		{"n8n.list_data_tables", http.MethodGet, "/data-tables", map[string]any{}},
		{"n8n.list_executions", http.MethodGet, "/executions", map[string]any{}},
		{"n8n.list_tags", http.MethodGet, "/tags", map[string]any{}},
		{"n8n.list_variables", http.MethodGet, "/variables", map[string]any{}},
		{"n8n.list_workflows", http.MethodGet, "/workflows", map[string]any{"active": true, "tags": []any{"a", "b"}}},
		{"n8n.retry_execution", http.MethodPost, "/executions/42/retry", execInput},
		{"n8n.stop_execution", http.MethodPost, "/executions/42/stop", execInput},
		{"n8n.update_data_table", http.MethodPatch, "/data-tables/dt1", map[string]any{"dataTableId": "dt1", "name": "new"}},
		{"n8n.update_data_table_column", http.MethodPatch, "/data-tables/dt1/columns/col1", map[string]any{"dataTableId": "dt1", "columnId": "col1", "name": "x"}},
		{"n8n.update_data_table_rows", http.MethodPatch, "/data-tables/dt1/rows/update", rowInput},
		{"n8n.update_execution_tags", http.MethodPut, "/executions/42/tags", map[string]any{"executionId": float64(42), "tagIds": []any{"tag1"}}},
		{"n8n.update_tag", http.MethodPut, "/tags/tag1", map[string]any{"tagId": "tag1", "name": "new"}},
		{"n8n.update_variable", http.MethodPut, "/variables/var1", map[string]any{"variableId": "var1", "key": "k", "value": "v"}},
		{"n8n.update_workflow_tags", http.MethodPut, "/workflows/wf1/tags", map[string]any{"workflowId": "wf1", "tagIds": []any{"tag1"}}},
		{"n8n.upsert_data_table_row", http.MethodPost, "/data-tables/dt1/rows/upsert", rowInput},
	}
	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			gotBody = nil
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Input: tc.input, Credentials: n8nTestCredentials,
			})
			if err != nil {
				t.Fatalf("%s: %v", tc.action, err)
			}
			if gotMethod != tc.method || gotPath != tc.path || gotKey != "n8n-secret" || out == nil {
				t.Errorf("got %s %s key=%q out=%#v", gotMethod, gotPath, gotKey, out)
			}
		})
	}
}

func TestN8nCredentialNormalization(t *testing.T) {
	t.Parallel()

	base, err := n8nNormalizeApiBaseURL("https://93.184.216.34/subpath/api/v1/")
	if err != nil || base != "https://93.184.216.34/subpath/api/v1" {
		t.Fatalf("base=%q err=%v", base, err)
	}
	if _, err := n8nNormalizeApiBaseURL("93.184.216.34"); err != nil {
		t.Fatalf("scheme default: %v", err)
	}
	for _, bad := range []string{"", "http://93.184.216.34", "https://user:pass@93.184.216.34", "https://127.0.0.1"} {
		if _, err := n8nNormalizeApiBaseURL(bad); err == nil {
			t.Errorf("expected error for %q", bad)
		}
	}
}

func TestN8nErrorsAndRedaction(t *testing.T) {
	t.Parallel()

	executor := newN8nTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = io.WriteString(w, `{"message":"invalid n8n-secret"}`)
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "n8n.get_workflow", Credentials: n8nTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "n8n.get_execution", Input: map[string]any{"executionId": "abc"}, Credentials: n8nTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "n8n.list_workflows", Credentials: `not-json`,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "n8n.unknown", Credentials: n8nTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "n8n.list_workflows", Credentials: n8nTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, "provider_error")
	if !strings.Contains(err.Error(), "[REDACTED]") || strings.Contains(err.Error(), "n8n-secret") {
		t.Fatalf("secret leaked: %v", err)
	}
}
