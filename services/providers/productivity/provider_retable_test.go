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

const retableTestCredentials = `{"apiKey":"retable-secret"}`

func newRetableTestExecutor(t *testing.T, handler http.HandlerFunc) *retableExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewRetableExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestRetableActions(t *testing.T) {
	t.Parallel()

	cases := []struct {
		action     string
		input      map[string]any
		wantMethod string
		wantPath   string
		wantQuery  map[string]string
		wantBody   map[string]any
	}{
		{action: "retable.list_workspaces", wantPath: "/v1/public/workspace"},
		{action: "retable.list_projects", input: map[string]any{"workspaceId": "w1"}, wantPath: "/v1/public/workspace/w1/project"},
		{action: "retable.list_retables", input: map[string]any{"projectId": "p1"}, wantPath: "/v1/public/project/p1/retable"},
		{action: "retable.get_retable", input: map[string]any{"retableId": "r1"}, wantPath: "/v1/public/retable/r1"},
		{action: "retable.list_rows", input: map[string]any{"retableId": "r1", "rowIds": []any{float64(1), float64(2)}}, wantPath: "/v1/public/retable/r1/data", wantQuery: map[string]string{"row_id": "1,2"}},
		{action: "retable.search_rows", input: map[string]any{"retableId": "r1", "columnId": "c1", "term": "ada", "limit": float64(5)}, wantPath: "/v1/public/retable/r1/search", wantQuery: map[string]string{"columnID": "c1", "term": "ada", "limit": "5"}},
		{action: "retable.insert_rows", input: map[string]any{"retableId": "r1", "rows": []any{map[string]any{"name": "Ada"}}}, wantMethod: http.MethodPost, wantPath: "/v1/public/retable/r1/data", wantBody: map[string]any{"data": []any{map[string]any{"name": "Ada"}}}},
		{action: "retable.update_rows", input: map[string]any{"retableId": "r1", "rows": []any{map[string]any{"id": float64(1)}}}, wantMethod: http.MethodPut, wantPath: "/v1/public/retable/r1/data"},
		{action: "retable.delete_rows", input: map[string]any{"retableId": "r1", "rowIds": []any{float64(1)}}, wantMethod: http.MethodDelete, wantPath: "/v1/public/retable/r1/data", wantBody: map[string]any{"row_ids": []any{float64(1)}}},
	}

	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			t.Parallel()
			method := tc.wantMethod
			if method == "" {
				method = http.MethodGet
			}
			executor := newRetableTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method != method || r.URL.Path != tc.wantPath {
					t.Errorf("request = %s %s, want %s %s", r.Method, r.URL.Path, method, tc.wantPath)
				}
				if got := r.Header.Get("ApiKey"); got != "retable-secret" {
					t.Errorf("ApiKey = %q", got)
				}
				for key, want := range tc.wantQuery {
					if got := r.URL.Query().Get(key); got != want {
						t.Errorf("query[%s] = %q, want %q", key, got, want)
					}
				}
				if tc.wantBody != nil {
					var body map[string]any
					if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
						t.Errorf("decode body: %v", err)
					}
					for key, want := range tc.wantBody {
						if body[key] != nil && jsonString(body[key]) != jsonString(want) {
							t.Errorf("body[%s] = %v, want %v", key, body[key], want)
						}
					}
				}
				switch tc.action {
				case "retable.delete_rows":
					_, _ = w.Write([]byte(`{"data":{"deleted_row_count":1}}`))
				case "retable.list_rows", "retable.search_rows":
					_, _ = w.Write([]byte(`{"data":{"rows":[],"count":0}}`))
				case "retable.get_retable":
					_, _ = w.Write([]byte(`{"data":{"id":"r1"}}`))
				case "retable.list_workspaces", "retable.list_projects", "retable.list_retables":
					_, _ = w.Write([]byte(`{"data":{"workspaces":[],"projects":[],"retables":[]}}`))
				default:
					_, _ = w.Write([]byte(`{"data":{"ok":true}}`))
				}
			})
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Credentials: retableTestCredentials, Input: tc.input,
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

func jsonString(value any) string {
	raw, _ := json.Marshal(value)
	return string(raw)
}

func TestRetableValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newRetableTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"message":"retable-secret rejected"}`))
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "retable.list_workspaces", Credentials: "bad"})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "retable.get_retable", Credentials: retableTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "retable.search_rows", Credentials: retableTestCredentials, Input: map[string]any{"retableId": "r1"}})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "retable.list_workspaces", Credentials: retableTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrProviderRequest.Code)
	if !strings.Contains(err.Error(), "[REDACTED]") || strings.Contains(err.Error(), "retable-secret") {
		t.Fatalf("secret leaked: %v", err)
	}

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "retable.unknown", Credentials: retableTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)
}
