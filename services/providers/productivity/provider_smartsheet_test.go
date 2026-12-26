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

const smartsheetTestCredentials = `{"apiKey":"smartsheet-secret"}`

func newSmartsheetTestExecutor(t *testing.T, handler http.HandlerFunc) *smartsheetExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewSmartsheetExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestSmartsheetActions(t *testing.T) {
	t.Parallel()

	cases := []struct {
		action     string
		input      map[string]any
		wantMethod string
		wantPath   string
		wantKey    string
		arrayBody  bool
		response   string
	}{
		{action: "smartsheet.list_sheets", wantPath: "/sheets", wantKey: "sheets", response: `{"pageNumber":1,"data":[{"id":1,"name":"Roadmap"}]}`},
		{action: "smartsheet.get_sheet", input: map[string]any{"sheetId": 12}, wantPath: "/sheets/12", wantKey: "sheet", response: `{"id":12,"name":"Roadmap","columns":[],"rows":[]}`},
		{action: "smartsheet.add_rows", input: map[string]any{"sheetId": 12, "rows": []any{map[string]any{"to": 1}}},
			wantMethod: http.MethodPost, wantPath: "/sheets/12/rows", wantKey: "rows", arrayBody: true,
			response: `{"message":"SUCCESS","resultCode":0,"result":[{"id":9}]}`},
		{action: "smartsheet.update_rows", input: map[string]any{"sheetId": 12, "rows": []any{map[string]any{"id": 9}}},
			wantMethod: http.MethodPut, wantPath: "/sheets/12/rows", wantKey: "rows", arrayBody: true,
			response: `{"message":"SUCCESS","result":[{"id":9}]}`},
		{action: "smartsheet.delete_rows", input: map[string]any{"sheetId": 12, "rowIds": []any{9, 10}},
			wantMethod: http.MethodDelete, wantPath: "/sheets/12/rows", wantKey: "deletedRowIds", response: `{"message":"SUCCESS","resultCode":0}`},
	}

	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			t.Parallel()
			method := tc.wantMethod
			if method == "" {
				method = http.MethodGet
			}
			executor := newSmartsheetTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method != method || r.URL.Path != tc.wantPath {
					t.Errorf("request = %s %s, want %s %s", r.Method, r.URL.Path, method, tc.wantPath)
				}
				if got := r.Header.Get("Authorization"); got != "Bearer smartsheet-secret" {
					t.Errorf("authorization = %q", got)
				}
				if tc.action == "smartsheet.delete_rows" && r.URL.Query().Get("ids") != "9,10" {
					t.Errorf("ids = %q", r.URL.Query().Get("ids"))
				}
				if tc.arrayBody {
					var body []any
					if err := json.NewDecoder(r.Body).Decode(&body); err != nil || len(body) != 1 {
						t.Errorf("array body = %v, err = %v", body, err)
					}
				}
				_, _ = w.Write([]byte(tc.response))
			})
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Credentials: smartsheetTestCredentials, Input: tc.input,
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

func TestSmartsheetValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newSmartsheetTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusBadRequest)
		_, _ = w.Write([]byte(`{"message":"invalid smartsheet-secret"}`))
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "smartsheet.list_sheets", Credentials: `bad`})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "smartsheet.get_sheet", Credentials: smartsheetTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "smartsheet.add_rows", Credentials: smartsheetTestCredentials, Input: map[string]any{"sheetId": 1, "rows": []any{}}})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "smartsheet.unknown", Credentials: smartsheetTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "smartsheet.list_sheets", Credentials: smartsheetTestCredentials})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadRequest)
	if strings.Contains(err.Error(), "smartsheet-secret") || !strings.Contains(err.Error(), "[REDACTED]") {
		t.Fatalf("secret leaked: %v", err)
	}

	limited := newSmartsheetTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"message":"slow down"}`))
	})
	_, err = limited.Execute(context.Background(), contract.ExecuteRequest{ActionID: "smartsheet.list_sheets", Credentials: smartsheetTestCredentials})
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)
}
