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

const quintadbTestCredentials = `{"apiKey":"quintadb-secret"}`

func newQuintadbTestExecutor(t *testing.T, handler http.HandlerFunc) *quintadbExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewQuintadbExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestQuintadbActions(t *testing.T) {
	t.Parallel()

	cases := []struct {
		action     string
		input      map[string]any
		wantMethod string
		wantPath   string
		wantBody   map[string]any
		resultKey  string
	}{
		{action: "quintadb.list_databases", input: map[string]any{"page": 2}, wantPath: "/apps.json", resultKey: "databases"},
		{action: "quintadb.get_database", input: map[string]any{"databaseId": "db/1"}, wantPath: "/apps/db%2F1.json", resultKey: "database"},
		{action: "quintadb.list_forms", input: map[string]any{"databaseId": "db1"}, wantPath: "/apps/db1/entities.json", resultKey: "forms"},
		{action: "quintadb.list_fields", input: map[string]any{"databaseId": "db1", "formId": "f1"}, wantPath: "/apps/db1/entities/f1/properties.json", resultKey: "fields"},
		{action: "quintadb.list_records", input: map[string]any{"databaseId": "db1", "formId": "f1", "perPage": 10, "nameValue": true}, wantPath: "/apps/db1/dtypes/entity/f1.json", resultKey: "records"},
		{action: "quintadb.get_record", input: map[string]any{"databaseId": "db1", "recordId": "r1"}, wantPath: "/apps/db1/dtypes/r1.json", resultKey: "record"},
		{action: "quintadb.create_record", input: map[string]any{"databaseId": "db1", "formId": "f1", "values": map[string]any{"name": "Ada"}}, wantMethod: http.MethodPost, wantPath: "/apps/db1/dtypes.json", wantBody: map[string]any{"values": map[string]any{"entity_id": "f1", "name": "Ada"}}, resultKey: "record"},
		{action: "quintadb.update_record", input: map[string]any{"databaseId": "db1", "recordId": "r1", "values": map[string]any{"name": "Bob"}}, wantMethod: http.MethodPut, wantPath: "/apps/db1/dtypes/r1.json", resultKey: "record"},
		{action: "quintadb.delete_record", input: map[string]any{"databaseId": "db1", "recordId": "r1"}, wantMethod: http.MethodDelete, wantPath: "/apps/db1/dtypes/r1.json", resultKey: "record"},
	}

	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			t.Parallel()
			method := tc.wantMethod
			if method == "" {
				method = http.MethodGet
			}
			executor := newQuintadbTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method != method || r.URL.EscapedPath() != tc.wantPath {
					t.Errorf("request = %s %s, want %s %s", r.Method, r.URL.EscapedPath(), method, tc.wantPath)
				}
				if got := r.URL.Query().Get("rest_api_key"); got != "quintadb-secret" {
					t.Errorf("rest_api_key = %q", got)
				}
				if tc.wantBody != nil {
					var body map[string]any
					if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
						t.Errorf("decode body: %v", err)
					}
					values, _ := body["values"].(map[string]any)
					for key, want := range tc.wantBody["values"].(map[string]any) {
						if values[key] != want {
							t.Errorf("values[%s] = %v, want %v", key, values[key], want)
						}
					}
				}
				if strings.HasSuffix(tc.resultKey, "s") {
					_, _ = w.Write([]byte(`{"databases":[{"id":1}],"forms":[{"id":1}],"fields":[{"id":1}],"records":[{"id":1}]}`))
					return
				}
				_, _ = w.Write([]byte(`{"database":{"id":1},"record":{"id":1}}`))
			})
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Credentials: quintadbTestCredentials, Input: tc.input,
			})
			if err != nil {
				t.Fatalf("Execute: %v", err)
			}
			result, ok := out.(map[string]any)
			if !ok {
				t.Fatalf("output = %T, want object", out)
			}
			if _, ok := result[tc.resultKey]; !ok {
				t.Fatalf("missing %q in %#v", tc.resultKey, result)
			}
		})
	}
}

func TestQuintadbValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newQuintadbTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusBadRequest)
		_, _ = w.Write([]byte(`{"error":"quintadb-secret invalid"}`))
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "quintadb.list_databases", Credentials: `bad`})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "quintadb.create_record", Credentials: quintadbTestCredentials, Input: map[string]any{"databaseId": "db1", "formId": "f1"}})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "quintadb.list_databases", Credentials: quintadbTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)
	if !strings.Contains(err.Error(), "[REDACTED]") || strings.Contains(err.Error(), "quintadb-secret") {
		t.Fatalf("secret leaked: %v", err)
	}

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "quintadb.unknown", Credentials: quintadbTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)

	limited := newQuintadbTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"error":"slow down"}`))
	})
	_, err = limited.Execute(context.Background(), contract.ExecuteRequest{ActionID: "quintadb.list_databases", Credentials: quintadbTestCredentials})
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)
}
