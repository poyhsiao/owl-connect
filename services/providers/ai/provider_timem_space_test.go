package ai

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const timemSpaceTestCredentials = `{"apiKey":"timem-secret"}`

func newTimemSpaceTestExecutor(t *testing.T, handler http.HandlerFunc) *timemSpaceExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewTimemSpaceExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestTimemSpaceActions(t *testing.T) {
	t.Parallel()

	cases := []struct {
		action     string
		input      map[string]any
		wantMethod string
		wantName   string
	}{
		{action: "timem_space.list_tools", wantMethod: "tools/list"},
		{action: "timem_space.ready", wantMethod: "tools/call", wantName: "ready"},
		{action: "timem_space.call_tool", input: map[string]any{"toolName": "custom", "arguments": map[string]any{"x": 1}}, wantMethod: "tools/call", wantName: "custom"},
		{action: "timem_space.search_memories", input: map[string]any{"query_text": "owl"}, wantMethod: "tools/call", wantName: "search_memories"},
		{action: "timem_space.create_memory", input: map[string]any{"messages": []any{"hello"}}, wantMethod: "tools/call", wantName: "create_memory"},
		{action: "timem_space.classify_memory_scene", input: map[string]any{"messages": []any{"hello"}}, wantMethod: "tools/call", wantName: "classify_memory_scene"},
		{action: "timem_space.delete_memory", input: map[string]any{"memory_id": "m1"}, wantMethod: "tools/call", wantName: "delete_memory"},
	}

	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			t.Parallel()
			executor := newTimemSpaceTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method != http.MethodPost || r.URL.Path != "/mcp/" {
					t.Errorf("request = %s %s, want POST /mcp/", r.Method, r.URL.Path)
				}
				if got := r.Header.Get("X-API-Key"); got != "timem-secret" {
					t.Errorf("X-API-Key = %q", got)
				}
				var body map[string]any
				if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
					t.Errorf("decode body: %v", err)
				}
				if body["method"] != tc.wantMethod {
					t.Errorf("method = %v, want %s", body["method"], tc.wantMethod)
				}
				if tc.wantName != "" {
					params, _ := body["params"].(map[string]any)
					if params["name"] != tc.wantName {
						t.Errorf("tool name = %v, want %s", params["name"], tc.wantName)
					}
				}
				if tc.wantMethod == "tools/list" {
					_, _ = w.Write([]byte(`{"jsonrpc":"2.0","id":1,"result":{"tools":[{"name":"ready"}]}}`))
					return
				}
				_, _ = w.Write([]byte(`{"jsonrpc":"2.0","id":1,"result":{"content":[{"type":"text","text":"{\"ok\":true}"}]}}`))
			})
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Credentials: timemSpaceTestCredentials, Input: tc.input,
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

func TestTimemSpaceValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newTimemSpaceTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"message":"timem-secret rejected"}`))
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "timem_space.list_tools", Credentials: "bad"})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "timem_space.call_tool", Credentials: timemSpaceTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "timem_space.list_tools", Credentials: timemSpaceTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrProviderRequest.Code)
	if !strings.Contains(err.Error(), "[REDACTED]") || strings.Contains(err.Error(), "timem-secret") {
		t.Fatalf("secret leaked: %v", err)
	}

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "timem_space.unknown", Credentials: timemSpaceTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)
}
