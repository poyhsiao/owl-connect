package ai

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"app/services/contract"
	"app/services/providers/providertest"
)

func newWandbTestServer(t *testing.T, fail bool) (*httptest.Server, *string) {
	t.Helper()
	var gotAuthorization string
	server := mcp.NewServer(&mcp.Implementation{Name: "fake-wandb", Version: "1.0"}, nil)
	for _, tool := range wandbToolNames {
		name := tool
		mcp.AddTool(server, &mcp.Tool{Name: name},
			func(_ context.Context, _ *mcp.CallToolRequest, _ map[string]any) (*mcp.CallToolResult, map[string]any, error) {
				if fail {
					return nil, nil, errors.New("wb-secret upstream failure")
				}
				return nil, map[string]any{"ok": true, "tool": name}, nil
			})
	}
	handler := mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return server }, nil)
	httpServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotAuthorization = r.Header.Get("Authorization")
		handler.ServeHTTP(w, r)
	}))
	t.Cleanup(httpServer.Close)
	return httpServer, &gotAuthorization
}

func TestWandbActions(t *testing.T) {
	t.Parallel()
	httpServer, gotAuthorization := newWandbTestServer(t, false)
	executor := NewWandbExecutor()
	executor.client, executor.endpoint = httpServer.Client(), httpServer.URL
	const creds = `{"apiKey":"wb-secret"}`

	defaults := map[string]any{
		"artifact_name_a": "model:v1", "artifact_name_b": "model:v2",
		"artifact_name": "model:v1", "collection_name": "model",
		"entity_name": "team", "project_name": "proj", "run_id": "r1",
		"run_id_a": "r1", "run_id_b": "r2", "title": "Report",
		"analysis_name": "analysis", "data": map[string]any{"a": 1},
		"query": "SELECT 1", "trace_ids": []any{"t1"}, "registry_name": "reg",
	}
	for action, tool := range wandbToolNames {
		t.Run(action, func(t *testing.T) {
			input := map[string]any{}
			for _, field := range wandbRequiredFields[action] {
				input[field] = defaults[field]
			}
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: action, Credentials: creds, Input: input,
			})
			if err != nil {
				t.Fatalf("Execute(%s): %v", action, err)
			}
			record, ok := out.(map[string]any)
			if !ok || record["ok"] != true || record["tool"] != tool {
				t.Fatalf("Execute(%s) = %#v", action, out)
			}
			if *gotAuthorization != "Bearer wb-secret" {
				t.Fatalf("authorization = %q", *gotAuthorization)
			}
		})
	}
}

func TestWandbValidationAndErrors(t *testing.T) {
	t.Parallel()
	httpServer, _ := newWandbTestServer(t, false)
	executor := NewWandbExecutor()
	executor.client, executor.endpoint = httpServer.Client(), httpServer.URL
	const creds = `{"apiKey":"wb-secret"}`

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "wandb.list_entities", Credentials: "bad"})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "wandb.list_entities", Credentials: `{"apiKey":"wb-secret","mcpEndpoint":"file:///etc/passwd"}`})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "wandb.query_wandb", Credentials: creds})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "wandb.unknown", Credentials: creds})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)

	failing, _ := newWandbTestServer(t, true)
	bad := NewWandbExecutor()
	bad.client, bad.endpoint = failing.Client(), failing.URL
	_, err = bad.Execute(context.Background(), contract.ExecuteRequest{ActionID: "wandb.list_entities", Credentials: creds})
	if err == nil || strings.Contains(err.Error(), "wb-secret") {
		t.Fatalf("error = %v", err)
	}
	providertest.AssertRuntimeCode(t, err, "provider_error")
}
