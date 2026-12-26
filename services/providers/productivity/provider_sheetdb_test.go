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

const sheetdbTestCredentials = `{"apiKey":"sheetdb-secret","apiId":"abc123"}`

func newSheetdbTestExecutor(t *testing.T, handler http.HandlerFunc) *sheetdbExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewSheetdbExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestSheetdbActions(t *testing.T) {
	t.Parallel()

	cases := []struct {
		action     string
		input      map[string]any
		wantMethod string
		wantPath   string
		wantBody   map[string]any
		response   string
	}{
		{"sheetdb.list_rows", map[string]any{"limit": 5}, http.MethodGet, "/api/v1/abc123", nil, `[{"name":"Owl"}]`},
		{"sheetdb.get_keys", nil, http.MethodGet, "/api/v1/abc123/keys", nil, `["name","age"]`},
		{"sheetdb.get_document_name", nil, http.MethodGet, "/api/v1/abc123/name", nil, `{"name":"Sheet"}`},
		{"sheetdb.count_rows", nil, http.MethodGet, "/api/v1/abc123/count", nil, `{"rows":3}`},
		{"sheetdb.search_rows", map[string]any{"query": map[string]any{"name": "Owl"}}, http.MethodGet, "/api/v1/abc123/search", nil, `[{"name":"Owl"}]`},
		{"sheetdb.create_rows", map[string]any{"rows": []any{map[string]any{"name": "Owl"}}}, http.MethodPost, "/api/v1/abc123", map[string]any{"data": []any{map[string]any{"name": "Owl"}}}, `{"created":1,"rows":[{"name":"Owl"}]}`},
		{"sheetdb.update_rows", map[string]any{"searchColumn": "name", "searchValue": "Owl", "data": map[string]any{"age": 2}}, http.MethodPatch, "/api/v1/abc123/name/Owl", map[string]any{"data": map[string]any{"age": float64(2)}}, `{"updated":1}`},
		{"sheetdb.delete_rows", map[string]any{"searchColumn": "name", "searchValue": "Owl"}, http.MethodDelete, "/api/v1/abc123/name/Owl", nil, `{"deleted":1}`},
	}

	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			t.Parallel()
			executor := newSheetdbTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method != tc.wantMethod || r.URL.Path != tc.wantPath {
					t.Errorf("request = %s %s, want %s %s", r.Method, r.URL.Path, tc.wantMethod, tc.wantPath)
				}
				if got := r.Header.Get("Authorization"); got != "Bearer sheetdb-secret" {
					t.Errorf("authorization = %q", got)
				}
				if tc.action == "sheetdb.list_rows" && r.URL.Query().Get("limit") != "5" {
					t.Errorf("query = %v", r.URL.Query())
				}
				if tc.wantBody != nil {
					var body map[string]any
					if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
						t.Errorf("decode body: %v", err)
					}
					for key, want := range tc.wantBody {
						gotJSON, _ := json.Marshal(body[key])
						wantJSON, _ := json.Marshal(want)
						if string(gotJSON) != string(wantJSON) {
							t.Errorf("body[%s] = %s, want %s", key, gotJSON, wantJSON)
						}
					}
				}
				_, _ = w.Write([]byte(tc.response))
			})
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Credentials: sheetdbTestCredentials, Input: tc.input,
			})
			if err != nil {
				t.Fatalf("Execute: %v", err)
			}
			if _, ok := out.(map[string]any); !ok {
				t.Fatalf("output = %T, want object", out)
			}
		})
	}
}

func TestSheetdbValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newSheetdbTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"error":"sheetdb-secret rejected"}`))
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "sheetdb.get_document_name", Credentials: `bad`})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "sheetdb.get_document_name", Credentials: `{"apiKey":"sheetdb-secret"}`})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "sheetdb.create_rows", Credentials: sheetdbTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "sheetdb.get_document_name", Credentials: sheetdbTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrProviderRequest.Code)
	if !strings.Contains(err.Error(), "[REDACTED]") || strings.Contains(err.Error(), "sheetdb-secret") {
		t.Fatalf("secret leaked: %v", err)
	}

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "sheetdb.unknown", Credentials: sheetdbTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)

	limited := newSheetdbTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"message":"slow down"}`))
	})
	_, err = limited.Execute(context.Background(), contract.ExecuteRequest{ActionID: "sheetdb.get_document_name", Credentials: sheetdbTestCredentials})
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)
}
