package ai

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const promptlayerTestCredentials = `{"apiKey":"pl-secret"}`

func newPromptlayerTestExecutor(t *testing.T, handler http.HandlerFunc) *promptlayerExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewPromptlayerExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestPromptlayerActions(t *testing.T) {
	t.Parallel()

	cases := []struct {
		action string
		input  map[string]any
		method string
		path   string
		query  string
	}{
		{"promptlayer.get_request", map[string]any{"requestId": "req/1"}, http.MethodGet, "/api/public/v2/requests/req%2F1", ""},
		{"promptlayer.list_prompt_templates", map[string]any{"page": 2, "perPage": 5, "tags": []any{"prod", "beta"}}, http.MethodGet, "/prompt-templates", "page=2&per_page=5&tags=prod&tags=beta"},
		{"promptlayer.get_prompt_template", map[string]any{"identifier": "my prompt", "version": 3}, http.MethodPost, "/prompt-templates/my%20prompt", ""},
		{"promptlayer.list_tables", map[string]any{"folderId": 7, "limit": 10}, http.MethodGet, "/api/public/v2/tables", "folder_id=7&limit=10"},
		{"promptlayer.list_table_sheets", map[string]any{"tableId": "t1", "cursor": "c1"}, http.MethodGet, "/api/public/v2/tables/t1/sheets", "cursor=c1"},
		{"promptlayer.list_table_sheet_rows", map[string]any{"tableId": "t1", "sheetId": "s1", "includeRowCount": true, "limit": 3}, http.MethodGet, "/api/public/v2/tables/t1/sheets/s1/rows", "include_row_count=true&limit=3"},
	}
	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			called := false
			executor := newPromptlayerTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				called = true
				if r.Method != tc.method || r.URL.EscapedPath() != tc.path || r.URL.RawQuery != tc.query {
					t.Errorf("%s %s?%s, want %s %s?%s", r.Method, r.URL.EscapedPath(), r.URL.RawQuery, tc.method, tc.path, tc.query)
				}
				if r.Header.Get("X-API-KEY") != "pl-secret" {
					t.Error("missing X-API-KEY")
				}
				w.Header().Set("Content-Type", "application/json")
				_, _ = w.Write([]byte(`{"items":[],"data":[],"has_more":false}`))
			})
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Input: tc.input, Credentials: promptlayerTestCredentials,
			})
			if err != nil || !called || out == nil {
				t.Fatalf("Execute: out=%v err=%v called=%v", out, err, called)
			}
		})
	}
}

func TestPromptlayerValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newPromptlayerTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"message":"pl-secret rejected"}`))
	})
	for _, tc := range []struct {
		action string
		input  map[string]any
	}{
		{"promptlayer.get_request", map[string]any{}},
		{"promptlayer.get_prompt_template", map[string]any{}},
		{"promptlayer.list_tables", map[string]any{"folderId": "not-a-number"}},
	} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: tc.action, Input: tc.input, Credentials: promptlayerTestCredentials,
		})
		providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)
	}
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "promptlayer.list_tables", Credentials: `bad`,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "promptlayer.list_tables", Credentials: promptlayerTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, "provider_error")
	if !strings.Contains(err.Error(), "[REDACTED]") || strings.Contains(err.Error(), "pl-secret") {
		t.Fatalf("secret leaked: %v", err)
	}
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "promptlayer.unknown", Credentials: promptlayerTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)
	limited := newPromptlayerTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"message":"slow down"}`))
	})
	_, err = limited.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "promptlayer.list_tables", Credentials: promptlayerTestCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)
}
