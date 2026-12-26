package productivity

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const softrTestCredentials = `{"apiKey":"softr-secret"}`

func newSoftrTestExecutor(t *testing.T, handler http.HandlerFunc) *softrExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewSoftrExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestSoftrActions(t *testing.T) {
	t.Parallel()

	tableBase := "/databases/db1/tables/tb1"
	cases := []struct {
		action     string
		input      map[string]any
		wantMethod string
		wantPath   string
		wantKey    string
		response   string
	}{
		{action: "softr.list_databases", wantPath: "/databases", wantKey: "databases", response: `{"data":[{"id":"db1"}]}`},
		{action: "softr.get_database", input: map[string]any{"databaseId": "db1"}, wantPath: "/databases/db1", wantKey: "database", response: `{"data":{"id":"db1"}}`},
		{action: "softr.list_tables", input: map[string]any{"databaseId": "db1"}, wantPath: "/databases/db1/tables", wantKey: "tables", response: `{"data":[{"id":"tb1"}]}`},
		{action: "softr.get_table", input: map[string]any{"databaseId": "db1", "tableId": "tb1"}, wantPath: tableBase, wantKey: "table", response: `{"data":{"id":"tb1"}}`},
		{action: "softr.list_table_views", input: map[string]any{"databaseId": "db1", "tableId": "tb1"}, wantPath: tableBase + "/views", wantKey: "views", response: `{"data":[{"id":"v1"}]}`},
		{action: "softr.get_table_field", input: map[string]any{"databaseId": "db1", "tableId": "tb1", "fieldId": "f1"}, wantPath: tableBase + "/fields/f1", wantKey: "field", response: `{"data":{"id":"f1"}}`},
		{action: "softr.list_records", input: map[string]any{"databaseId": "db1", "tableId": "tb1", "limit": 5}, wantPath: tableBase + "/records", wantKey: "records", response: `{"data":[{"id":"r1"}],"metadata":{"total":1}}`},
		{action: "softr.search_records", input: map[string]any{"databaseId": "db1", "tableId": "tb1", "filter": map[string]any{"a": 1}},
			wantMethod: http.MethodPost, wantPath: tableBase + "/records/search", wantKey: "records", response: `{"data":[{"id":"r1"}]}`},
		{action: "softr.get_record", input: map[string]any{"databaseId": "db1", "tableId": "tb1", "recordId": "r1"}, wantPath: tableBase + "/records/r1", wantKey: "record", response: `{"data":{"id":"r1"}}`},
		{action: "softr.create_record", input: map[string]any{"databaseId": "db1", "tableId": "tb1", "fields": map[string]any{"Name": "A"}},
			wantMethod: http.MethodPost, wantPath: tableBase + "/records", wantKey: "record", response: `{"data":{"id":"r2"}}`},
		{action: "softr.update_record", input: map[string]any{"databaseId": "db1", "tableId": "tb1", "recordId": "r1", "fields": map[string]any{"Name": "B"}},
			wantMethod: http.MethodPatch, wantPath: tableBase + "/records/r1", wantKey: "record", response: `{"data":{"id":"r1"}}`},
		{action: "softr.delete_record", input: map[string]any{"databaseId": "db1", "tableId": "tb1", "recordId": "r1"},
			wantMethod: http.MethodDelete, wantPath: tableBase + "/records/r1", wantKey: "deleted", response: ``},
	}

	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			t.Parallel()
			method := tc.wantMethod
			if method == "" {
				method = http.MethodGet
			}
			executor := newSoftrTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method != method || r.URL.Path != tc.wantPath {
					t.Errorf("request = %s %s, want %s %s", r.Method, r.URL.Path, method, tc.wantPath)
				}
				if got := r.Header.Get("softr-api-key"); got != "softr-secret" {
					t.Errorf("softr-api-key = %q", got)
				}
				if method == http.MethodPost || method == http.MethodPatch {
					var body map[string]any
					if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
						t.Errorf("decode body: %v", err)
					}
				}
				_, _ = w.Write([]byte(tc.response))
			})
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Credentials: softrTestCredentials, Input: tc.input,
			})
			if err != nil {
				t.Fatalf("Execute: %v", err)
			}
			result, ok := out.(map[string]any)
			if !ok {
				t.Fatalf("output = %T, want object", out)
			}
			if _, ok := result[tc.wantKey]; !ok {
				t.Fatalf("missing %q in %#v", tc.wantKey, result)
			}
		})
	}
}

func TestSoftrValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newSoftrTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusBadRequest)
		_, _ = w.Write([]byte(`{"message":"invalid softr-secret"}`))
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "softr.list_databases", Credentials: `bad`})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "softr.get_database", Credentials: softrTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "softr.create_record",
		Credentials: softrTestCredentials, Input: map[string]any{"databaseId": "db1", "tableId": "tb1"}})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "softr.unknown", Credentials: softrTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "softr.list_databases", Credentials: softrTestCredentials})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadRequest)
	if strings.Contains(err.Error(), "softr-secret") || !strings.Contains(err.Error(), "[REDACTED]") {
		t.Fatalf("secret leaked: %v", err)
	}

	limited := newSoftrTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"message":"slow down"}`))
	})
	_, err = limited.Execute(context.Background(), contract.ExecuteRequest{ActionID: "softr.list_databases", Credentials: softrTestCredentials})
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)
}
