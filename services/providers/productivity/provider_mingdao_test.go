package productivity

import (
	"context"
	"io"
	"net/http"
	"strconv"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const mingdaoTestCredentials = `{"apiKey":"mingdao-appkey","sign":"mingdao-sign"}`

func newMingdaoTestExecutor(t *testing.T, handler http.HandlerFunc) *mingdaoExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewMingdaoExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	return executor
}

func TestMingdaoActions(t *testing.T) {
	t.Parallel()

	cases := []struct {
		action, method, path, query string
		input                       map[string]any
	}{
		{"mingdao.get_app", http.MethodGet, "/v3/app", "", map[string]any{}},
		{"mingdao.get_record", http.MethodGet, "/v3/app/worksheets/ws1/rows/r1", "limit=5", map[string]any{"worksheetId": "ws1", "rowId": "r1", "limit": 5}},
		{"mingdao.create_record", http.MethodPost, "/v3/app/worksheets/ws1/rows", "", map[string]any{"worksheetId": "ws1", "rowData": map[string]any{"name": "A"}}},
		{"mingdao.batch_create_custom_actions", http.MethodPost, "/v3/app/worksheets/ws1/custom-actions/batch", "", map[string]any{"worksheetId": "ws1", "actions": []any{"a"}}},
		{"mingdao.list_knowledge", http.MethodPost, "/v3/app/knowledge/list", "", map[string]any{}},
		{"mingdao.trigger_workflow", http.MethodPost, "/v3/app/workflow/hooks/p1", "", map[string]any{"processId": "p1", "parameters": map[string]any{"key": "v"}}},
		{"mingdao.get_related_records", http.MethodGet, "/v3/app/worksheets/ws1/rows/r1/relations/field1", "", map[string]any{"worksheetId": "ws1", "rowId": "r1", "field": "field1"}},
		{"mingdao.delete_role", http.MethodDelete, "/v3/app/roles/role1", "", map[string]any{"roleId": "role1"}},
	}

	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			var gotMethod, gotPath, gotQuery, gotAppKey, gotSign string
			executor := newMingdaoTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				gotMethod, gotPath, gotQuery = r.Method, r.URL.Path, r.URL.RawQuery
				gotAppKey, gotSign = r.Header.Get("HAP-Appkey"), r.Header.Get("HAP-Sign")
				code := 1
				if r.URL.Path == "/v3/app/knowledge/list" || r.URL.Path == "/v3/app/knowledge/search" {
					code = 0
				}
				_, _ = io.WriteString(w, `{"success":true,"error_code":`+strconv.Itoa(code)+`,"data":{"ok":true}}`)
			})
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Input: tc.input, Credentials: mingdaoTestCredentials,
			})
			if err != nil {
				t.Fatalf("%s: %v", tc.action, err)
			}
			if gotMethod != tc.method || gotPath != tc.path || gotQuery != tc.query || gotAppKey != "mingdao-appkey" || gotSign != "mingdao-sign" {
				t.Errorf("request = %s %s?%s key=%q sign=%q", gotMethod, gotPath, gotQuery, gotAppKey, gotSign)
			}
			payload, ok := out.(map[string]any)
			if !ok {
				t.Fatalf("payload = %#v", out)
			}
			data, ok := payload["data"].(map[string]any)
			if !ok || data["ok"] != true {
				t.Fatalf("payload = %#v", out)
			}
		})
	}
}

func TestMingdaoAllActionsRouted(t *testing.T) {
	t.Parallel()

	executor := newMingdaoTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		code := 1
		if r.URL.Path == "/v3/app/knowledge/list" || r.URL.Path == "/v3/app/knowledge/search" {
			code = 0
		}
		_, _ = io.WriteString(w, `{"success":true,"error_code":`+strconv.Itoa(code)+`,"data":{}}`)
	})
	for action, route := range mingdaoRoutes {
		input := map[string]any{"parameters": map[string]any{"a": 1}}
		for _, key := range route.pathKeys {
			input[key] = "item-1"
		}
		if _, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: action, Input: input, Credentials: mingdaoTestCredentials,
		}); err != nil {
			t.Errorf("%s: %v", action, err)
		}
	}
	if len(mingdaoRoutes) != 47 {
		t.Fatalf("mingdao route count = %d, want 47", len(mingdaoRoutes))
	}
}

func TestMingdaoValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newMingdaoTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusForbidden)
		_, _ = io.WriteString(w, `{"success":false,"error_code":90000,"error_msg":"denied mingdao-sign"}`)
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "mingdao.get_record",
		Input:    map[string]any{"worksheetId": "..", "rowId": "r1"}, Credentials: mingdaoTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "mingdao.trigger_workflow",
		Input:    map[string]any{"processId": "p1"}, Credentials: mingdaoTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "mingdao.get_app", Credentials: `{"apiKey":"mingdao-appkey"}`,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "mingdao.unknown", Credentials: mingdaoTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "mingdao.get_app", Credentials: mingdaoTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, "rate_limited")
	if !strings.Contains(err.Error(), "[REDACTED]") || strings.Contains(err.Error(), "mingdao-sign") {
		t.Fatalf("secret leaked: %v", err)
	}
}
