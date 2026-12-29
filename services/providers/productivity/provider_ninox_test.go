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

const ninoxTestCredentials = `{"apiKey":"ninox-secret"}`

func newNinoxTestExecutor(t *testing.T, handler http.HandlerFunc) *ninoxExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewNinoxExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestNinoxActions(t *testing.T) {
	t.Parallel()

	teamPath := "/teams/t1/databases/d1/tables/tb1"
	cases := []struct {
		action string
		input  map[string]any
		method string
		path   string
		query  string
		body   any
		output string
	}{
		{"ninox.list_workspaces", nil, http.MethodGet, "/teams", "", nil, `[{"id":"t1","name":"Team"}]`},
		{"ninox.get_workspace", map[string]any{"teamId": "t1"}, http.MethodGet, "/teams/t1", "", nil, `{"id":"t1","name":"Team"}`},
		{"ninox.list_databases", map[string]any{"teamId": "t1"}, http.MethodGet, "/teams/t1/databases", "", nil, `[{"id":"d1","name":"DB"}]`},
		{"ninox.get_database", map[string]any{"teamId": "t1", "databaseId": "d1"}, http.MethodGet, "/teams/t1/databases/d1", "", nil, `{"settings":{},"schema":{}}`},
		{"ninox.list_tables", map[string]any{"teamId": "t1", "databaseId": "d1"}, http.MethodGet, "/teams/t1/databases/d1/tables", "", nil, `[{"id":"tb1","name":"Table","fields":[]}]`},
		{"ninox.get_table", map[string]any{"teamId": "t1", "databaseId": "d1", "tableId": "tb1"}, http.MethodGet, teamPath, "", nil, `{"id":"tb1","name":"Table","fields":[]}`},
		{"ninox.list_records", map[string]any{"teamId": "t1", "databaseId": "d1", "tableId": "tb1", "choiceStyle": "caption"}, http.MethodGet, teamPath + "/records", "choiceStyle=caption", nil, `[{"id":10,"fields":{"A":1}}]`},
		{"ninox.get_record", map[string]any{"teamId": "t1", "databaseId": "d1", "tableId": "tb1", "recordId": 10}, http.MethodGet, teamPath + "/records/10", "", nil, `{"id":10,"fields":{"A":1}}`},
		{"ninox.search_record", map[string]any{"teamId": "t1", "databaseId": "d1", "tableId": "tb1", "filters": map[string]any{"A": 1}}, http.MethodPost, teamPath + "/record", "", map[string]any{"filters": map[string]any{"A": float64(1)}}, `[{"id":10,"fields":{"A":1}}]`},
		{"ninox.save_records", map[string]any{"teamId": "t1", "databaseId": "d1", "tableId": "tb1", "records": []any{map[string]any{"fields": map[string]any{"A": 1}}}}, http.MethodPost, teamPath + "/records", "", []any{map[string]any{"fields": map[string]any{"A": float64(1)}}}, `[{"id":11,"fields":{"A":1}}]`},
		{"ninox.delete_record", map[string]any{"teamId": "t1", "databaseId": "d1", "tableId": "tb1", "recordId": 10}, http.MethodDelete, teamPath + "/records/10", "", nil, ``},
		{"ninox.delete_records", map[string]any{"teamId": "t1", "databaseId": "d1", "tableId": "tb1", "recordIds": []any{10, 11}}, http.MethodDelete, teamPath + "/records", "", []any{float64(10), float64(11)}, ``},
	}

	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			called := false
			executor := newNinoxTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				called = true
				if r.Method != tc.method || r.URL.Path != tc.path || r.URL.RawQuery != tc.query {
					t.Errorf("%s %s?%s, want %s %s?%s", r.Method, r.URL.Path, r.URL.RawQuery, tc.method, tc.path, tc.query)
				}
				if r.Header.Get("Authorization") != "Bearer ninox-secret" {
					t.Errorf("missing bearer auth")
				}
				if tc.body != nil {
					var got any
					if err := json.NewDecoder(r.Body).Decode(&got); err != nil {
						t.Fatalf("decode body: %v", err)
					}
					want, _ := json.Marshal(tc.body)
					gotJSON, _ := json.Marshal(got)
					if string(gotJSON) != string(want) {
						t.Errorf("body = %s, want %s", gotJSON, want)
					}
				}
				w.Header().Set("Content-Type", "application/json")
				_, _ = w.Write([]byte(tc.output))
			})
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Input: tc.input, Credentials: ninoxTestCredentials,
			})
			if err != nil {
				t.Fatalf("Execute: %v", err)
			}
			if !called {
				t.Fatal("upstream not called")
			}
			if out == nil {
				t.Fatalf("nil output")
			}
		})
	}
}

func TestNinoxValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newNinoxTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusBadRequest)
		_, _ = w.Write([]byte(`{"message":"ninox-secret is invalid"}`))
	})

	invalid := []struct {
		action string
		input  map[string]any
	}{
		{"ninox.get_workspace", map[string]any{}},
		{"ninox.get_database", map[string]any{"teamId": "t1"}},
		{"ninox.list_records", map[string]any{"teamId": "t1", "databaseId": "d1"}},
		{"ninox.get_record", map[string]any{"teamId": "t1", "databaseId": "d1", "tableId": "tb1", "recordId": 0}},
		{"ninox.search_record", map[string]any{"teamId": "t1", "databaseId": "d1", "tableId": "tb1"}},
		{"ninox.save_records", map[string]any{"teamId": "t1", "databaseId": "d1", "tableId": "tb1", "records": []any{}}},
		{"ninox.delete_records", map[string]any{"teamId": "t1", "databaseId": "d1", "tableId": "tb1", "recordIds": []any{}}},
	}
	for _, tc := range invalid {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: tc.action, Input: tc.input, Credentials: ninoxTestCredentials,
		})
		providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)
	}

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "ninox.list_workspaces", Credentials: `not-json`,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "ninox.list_workspaces", Credentials: ninoxTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, "provider_error")
	if !strings.Contains(err.Error(), "[REDACTED]") || strings.Contains(err.Error(), "ninox-secret") {
		t.Fatalf("secret leaked: %v", err)
	}

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "ninox.unknown", Credentials: ninoxTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)

	rateLimited := newNinoxTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"message":"slow down"}`))
	})
	_, err = rateLimited.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "ninox.list_workspaces", Credentials: ninoxTestCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)
}
