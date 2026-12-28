package marketing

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

const databarAITestCredentials = `{"apiKey":"databar-secret"}`

func newDatabarAITestExecutor(t *testing.T, handler http.HandlerFunc) *databarAIExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewDatabarAIExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	return executor
}

func TestDatabarAIActions(t *testing.T) {
	t.Parallel()

	cases := []struct {
		action, method, path string
		input                map[string]any
		wantQuery            map[string]string
		wantBody             bool
		response             string
		wantField            string
	}{
		{"databar_ai.get_user_info", http.MethodGet, "/v1/user/me", nil, nil, false, `{"email":"ada@example.com","balance":10}`, "user"},
		{"databar_ai.list_tables", http.MethodGet, "/v1/table/", nil, nil, false, `[{"identifier":"tbl_1","name":"People"}]`, "tables"},
		{"databar_ai.create_table", http.MethodPost, "/v1/table/create", map[string]any{"name": "People"}, nil, true, `{"identifier":"tbl_1"}`, "table"},
		{"databar_ai.get_table_columns", http.MethodGet, "/v1/table/tbl_1/columns", map[string]any{"table_uuid": "tbl_1"}, nil, false, `[{"identifier":"col_1"}]`, "columns"},
		{"databar_ai.get_table_rows", http.MethodGet, "/v1/table/tbl_1/rows", map[string]any{"table_uuid": "tbl_1", "page": float64(2), "filter": map[string]any{"a": 1}}, map[string]string{"page": "2", "filter": `{"a":1}`}, false, `{"has_next_page":true,"data":[{"id":1}]}`, "rows"},
		{"databar_ai.insert_rows", http.MethodPost, "/v1/table/tbl_1/rows", map[string]any{"table_uuid": "tbl_1", "rows": []any{map[string]any{"a": 1}}}, nil, true, `{"results":[{"action":"insert","index":0}]}`, "results"},
		{"databar_ai.list_enrichments", http.MethodGet, "/v1/enrichments/", map[string]any{"q": "email", "authorized_only": true}, map[string]string{"q": "email", "authorized_only": "true"}, false, `{"items":[]}`, "result"},
		{"databar_ai.get_enrichment", http.MethodGet, "/v1/enrichments/42", map[string]any{"enrichment_id": float64(42)}, nil, false, `{"id":42}`, "enrichment"},
		{"databar_ai.run_enrichment", http.MethodPost, "/v1/enrichments/42/run", map[string]any{"enrichment_id": float64(42), "params": map[string]any{"email": "a@b.c"}}, nil, true, `{"task_id":"task_1"}`, "task"},
		{"databar_ai.get_task_status", http.MethodGet, "/v1/tasks/task_1", map[string]any{"task_id": "task_1"}, nil, false, `{"task_id":"task_1","status":"done"}`, "task"},
		{"databar_ai.run_waterfall", http.MethodPost, "/v1/waterfalls/wf_1/run", map[string]any{"waterfall_identifier": "wf_1", "params": map[string]any{}, "enrichments": []any{"enr_1"}}, nil, true, `{"task_id":"task_2"}`, "task"},
	}

	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			var gotMethod, gotPath, gotAuth string
			var gotQuery url.Values
			var gotBody map[string]any
			executor := newDatabarAITestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				gotMethod, gotPath, gotAuth, gotQuery = r.Method, r.URL.Path, r.Header.Get("x-apikey"), r.URL.Query()
				_ = json.NewDecoder(r.Body).Decode(&gotBody)
				_, _ = io.WriteString(w, tc.response)
			})
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Input: tc.input, Credentials: databarAITestCredentials,
			})
			if err != nil {
				t.Fatalf("%s: %v", tc.action, err)
			}
			if gotMethod != tc.method || gotPath != tc.path || gotAuth != "databar-secret" {
				t.Errorf("request = %s %s auth=%q", gotMethod, gotPath, gotAuth)
			}
			for key, value := range tc.wantQuery {
				if gotQuery.Get(key) != value {
					t.Errorf("query[%q] = %q, want %q", key, gotQuery.Get(key), value)
				}
			}
			if tc.wantBody && len(gotBody) == 0 {
				t.Error("expected JSON body")
			}
			payload, ok := out.(map[string]any)
			if !ok || payload[tc.wantField] == nil {
				t.Fatalf("payload = %#v", out)
			}
		})
	}
}

func TestDatabarAIErrorsAndRedaction(t *testing.T) {
	t.Parallel()

	executor := newDatabarAITestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = io.WriteString(w, `{"detail":"databar-secret denied"}`)
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "databar_ai.get_enrichment", Input: map[string]any{}, Credentials: databarAITestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "databar_ai.get_enrichment", Input: map[string]any{"enrichment_id": "enr_1"}, Credentials: databarAITestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "databar_ai.get_user_info", Credentials: `{}`,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "databar_ai.unknown", Credentials: databarAITestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "databar_ai.get_user_info", Credentials: databarAITestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, "provider_error")
	if !strings.Contains(err.Error(), "[REDACTED]") || strings.Contains(err.Error(), "databar-secret") {
		t.Fatalf("secret leaked: %v", err)
	}
}
