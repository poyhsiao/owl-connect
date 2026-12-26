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

const nocodbTestCredentials = `{"apiKey":"nocodb-secret","baseUrl":"https://app.nocodb.com"}`

func newNocodbTestExecutor(t *testing.T, handler http.HandlerFunc) *nocodbExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewNocodbExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestNocodbActions(t *testing.T) {
	t.Parallel()

	cases := []struct {
		action string
		input  map[string]any
		method string
		path   string
		query  string
		body   any
	}{
		{"nocodb.get_current_user", nil, http.MethodGet, "/api/v1/auth/user/me", "", nil},
		{"nocodb.list_bases", nil, http.MethodGet, "/api/v2/meta/bases/", "", nil},
		{"nocodb.get_base_schema", map[string]any{"baseId": "b1"}, http.MethodGet, "/api/v2/meta/bases/b1", "", nil},
		{"nocodb.list_tables", map[string]any{"baseId": "b1", "sourceId": "s1"}, http.MethodGet, "/api/v2/meta/bases/b1/s1/tables", "", nil},
		{"nocodb.create_table", map[string]any{"baseId": "b1", "title": "Users"}, http.MethodPost, "/api/v3/meta/bases/b1/tables", "", map[string]any{"title": "Users"}},
		{"nocodb.get_table_metadata", map[string]any{"tableId": "t1"}, http.MethodGet, "/api/v2/meta/tables/t1", "", nil},
		{"nocodb.update_table", map[string]any{"baseId": "b1", "tableId": "t1", "title": "People"}, http.MethodPatch, "/api/v3/meta/bases/b1/tables/t1", "", map[string]any{"title": "People"}},
		{"nocodb.delete_table", map[string]any{"baseId": "b1", "tableId": "t1"}, http.MethodDelete, "/api/v3/meta/bases/b1/tables/t1", "", nil},
		{"nocodb.list_table_views", map[string]any{"baseId": "b1", "tableId": "t1"}, http.MethodGet, "/api/v3/meta/bases/b1/tables/t1/views", "", nil},
		{"nocodb.create_table_view", map[string]any{"baseId": "b1", "tableId": "t1", "view": map[string]any{"title": "Grid"}}, http.MethodPost, "/api/v3/meta/bases/b1/tables/t1/views", "", map[string]any{"title": "Grid"}},
		{"nocodb.create_table_field", map[string]any{"baseId": "b1", "tableId": "t1", "field": map[string]any{"title": "Age"}}, http.MethodPost, "/api/v3/meta/bases/b1/tables/t1/fields", "", map[string]any{"title": "Age"}},
		{"nocodb.list_records", map[string]any{"tableId": "t1", "limit": 10, "where": "(Age,gt,20)"}, http.MethodGet, "/api/v2/tables/t1/records", "limit=10&where=%28Age%2Cgt%2C20%29", nil},
		{"nocodb.count_records", map[string]any{"tableId": "t1"}, http.MethodGet, "/api/v2/tables/t1/records/count", "", nil},
		{"nocodb.read_record", map[string]any{"tableId": "t1", "recordId": 7}, http.MethodGet, "/api/v2/tables/t1/records/7", "", nil},
		{"nocodb.create_records", map[string]any{"tableId": "t1", "rows": []any{map[string]any{"Name": "Ada"}}}, http.MethodPost, "/api/v2/tables/t1/records", "", []any{map[string]any{"Name": "Ada"}}},
		{"nocodb.update_records", map[string]any{"tableId": "t1", "rows": []any{map[string]any{"id": 7, "Name": "Ada"}}}, http.MethodPatch, "/api/v2/tables/t1/records", "", []any{map[string]any{"id": float64(7), "Name": "Ada"}}},
		{"nocodb.delete_records", map[string]any{"tableId": "t1", "rows": []any{map[string]any{"id": 7}}}, http.MethodDelete, "/api/v2/tables/t1/records", "", []any{map[string]any{"id": float64(7)}}},
		{"nocodb.list_table_records", map[string]any{"baseId": "b1", "tableId": "t1", "pageSize": 5}, http.MethodGet, "/api/v3/data/b1/t1/records", "pageSize=5", nil},
		{"nocodb.count_table_records", map[string]any{"baseId": "b1", "tableId": "t1"}, http.MethodGet, "/api/v3/data/b1/t1/count", "", nil},
		{"nocodb.read_table_record", map[string]any{"baseId": "b1", "tableId": "t1", "recordId": 7}, http.MethodGet, "/api/v3/data/b1/t1/records/7", "", nil},
		{"nocodb.create_table_records", map[string]any{"baseId": "b1", "tableId": "t1", "records": []any{map[string]any{"Name": "Ada"}}}, http.MethodPost, "/api/v3/data/b1/t1/records", "", []any{map[string]any{"Name": "Ada"}}},
		{"nocodb.update_table_records", map[string]any{"baseId": "b1", "tableId": "t1", "records": []any{map[string]any{"id": 7}}}, http.MethodPatch, "/api/v3/data/b1/t1/records", "", []any{map[string]any{"id": float64(7)}}},
		{"nocodb.delete_table_records", map[string]any{"baseId": "b1", "tableId": "t1", "records": []any{map[string]any{"id": 7}}}, http.MethodDelete, "/api/v3/data/b1/t1/records", "", []any{map[string]any{"id": float64(7)}}},
		{"nocodb.upsert_table_records", map[string]any{"baseId": "b1", "tableId": "t1", "fieldsToMergeOn": []any{"Email"}, "records": []any{map[string]any{"Email": "a@b.com"}}}, http.MethodPost, "/api/v3/data/b1/t1/records/upsert", "", map[string]any{"fieldsToMergeOn": []any{"Email"}, "records": []any{map[string]any{"Email": "a@b.com"}}}},
	}

	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			called := false
			executor := newNocodbTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				called = true
				if r.Method != tc.method || r.URL.Path != tc.path || r.URL.RawQuery != tc.query {
					t.Errorf("%s %s?%s, want %s %s?%s", r.Method, r.URL.Path, r.URL.RawQuery, tc.method, tc.path, tc.query)
				}
				if r.Header.Get("xc-token") != "nocodb-secret" {
					t.Errorf("missing xc-token header")
				}
				if tc.body != nil {
					var got any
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
				_, _ = w.Write([]byte(`{"count":1,"list":[],"records":[],"rows":[]}`))
			})
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Input: tc.input, Credentials: nocodbTestCredentials,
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

func TestNocodbValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newNocodbTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusBadRequest)
		_, _ = w.Write([]byte(`{"msg":"nocodb-secret rejected"}`))
	})

	invalid := []struct {
		action string
		input  map[string]any
	}{
		{"nocodb.get_base_schema", map[string]any{}},
		{"nocodb.create_table", map[string]any{"baseId": "b1"}},
		{"nocodb.update_table", map[string]any{"baseId": "b1", "tableId": "t1"}},
		{"nocodb.create_table_view", map[string]any{"baseId": "b1", "tableId": "t1"}},
		{"nocodb.list_records", map[string]any{}},
		{"nocodb.read_table_record", map[string]any{"baseId": "b1", "tableId": "t1"}},
		{"nocodb.upsert_table_records", map[string]any{"baseId": "b1", "tableId": "t1"}},
	}
	for _, tc := range invalid {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: tc.action, Input: tc.input, Credentials: nocodbTestCredentials,
		})
		providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)
	}

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "nocodb.list_bases", Credentials: `{"apiKey":"nocodb-secret","baseUrl":"http://127.0.0.1:8080"}`,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "nocodb.list_bases", Credentials: `bad`,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "nocodb.list_bases", Credentials: nocodbTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, "provider_error")
	if !strings.Contains(err.Error(), "[REDACTED]") || strings.Contains(err.Error(), "nocodb-secret") {
		t.Fatalf("secret leaked: %v", err)
	}

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "nocodb.unknown", Credentials: nocodbTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)

	limited := newNocodbTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"msg":"slow down"}`))
	})
	_, err = limited.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "nocodb.list_bases", Credentials: nocodbTestCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)
}
