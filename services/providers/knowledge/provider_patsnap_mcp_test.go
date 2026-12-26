package knowledge

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"app/services/contract"
	"app/services/providers/providertest"
)

const patsnapTestCredentials = `{"apiKey":"patsnap-secret"}`

func newPatsnapTestExecutor(t *testing.T, handler http.HandlerFunc, server string) (*patsnapMCPExecutor, string) {
	t.Helper()
	serverHTTP := httptest.NewServer(handler)
	t.Cleanup(serverHTTP.Close)
	executor := NewPatsnapMCPExecutor()
	executor.client, executor.endpoint = serverHTTP.Client(), serverHTTP.URL
	if server != "" {
		executor.server = server
	}

	return executor, patsnapTestCredentials
}

func TestPatsnapMCPAllActions(t *testing.T) {
	raw, err := os.ReadFile("../../catalog/patsnap_mcp.json")
	if err != nil {
		t.Fatalf("read catalog: %v", err)
	}
	var catalog struct {
		Actions []struct {
			ID          string         `json:"id"`
			InputSchema map[string]any `json:"inputSchema"`
		} `json:"actions"`
	}
	if err := json.Unmarshal(raw, &catalog); err != nil {
		t.Fatalf("decode catalog: %v", err)
	}
	called := map[string]bool{}
	fakeMCP := mcp.NewServer(&mcp.Implementation{Name: "fake-patsnap", Version: "1.0"}, nil)
	for _, action := range catalog.Actions {
		server, toolName := patsnapMCPRoute(strings.TrimPrefix(action.ID, "patsnap_mcp."))
		_ = server
		if toolName == "" {
			continue
		}
		name := toolName
		fakeMCP.AddTool(&mcp.Tool{Name: name, InputSchema: map[string]any{"type": "object"}},
			func(_ context.Context, _ *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
				called[name] = true
				return &mcp.CallToolResult{StructuredContent: map[string]any{"tool": name}}, nil
			})
	}
	handler := mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return fakeMCP }, nil)
	var gotAuthorization string
	executor, credentials := newPatsnapTestExecutor(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotAuthorization = r.Header.Get("Authorization")
		handler.ServeHTTP(w, r)
	}), "")

	for _, action := range catalog.Actions {
		t.Run(action.ID, func(t *testing.T) {
			input := map[string]any{}
			if required, ok := action.InputSchema["required"].([]any); ok {
				for _, key := range required {
					input[key.(string)] = "x"
				}
			}
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: action.ID, Credentials: credentials, Input: input,
			})
			if err != nil {
				t.Fatalf("Execute %s: %v", action.ID, err)
			}
			if _, ok := out.(map[string]any); !ok {
				t.Fatalf("output = %T, want object", out)
			}
		})
	}
	if len(catalog.Actions) != 49 {
		t.Fatalf("catalog has %d actions, want 49", len(catalog.Actions))
	}
	if gotAuthorization != "Bearer patsnap-secret" {
		t.Fatalf("authorization = %q", gotAuthorization)
	}
	if len(called) < 40 {
		t.Fatalf("only %d distinct tools invoked", len(called))
	}
}

func TestPatsnapMCPValidationAndErrors(t *testing.T) {
	t.Parallel()
	fakeMCP := mcp.NewServer(&mcp.Implementation{Name: "fake-patsnap", Version: "1.0"}, nil)
	fakeMCP.AddTool(&mcp.Tool{Name: "search_patents", InputSchema: map[string]any{"type": "object"}},
		func(_ context.Context, _ *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
			return &mcp.CallToolResult{StructuredContent: map[string]any{"ok": true}}, nil
		})
	handler := mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return fakeMCP }, nil)
	executor, credentials := newPatsnapTestExecutor(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Authorization-Echo", "patsnap-secret")
		handler.ServeHTTP(w, r)
	}), "")

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "patsnap_mcp.list_tools", Credentials: `bad`})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "patsnap_mcp.search_patents", Credentials: credentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "patsnap_mcp.list_tools", Credentials: credentials, Input: map[string]any{"server": "invalid"}})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "patsnap_mcp.unknown", Credentials: credentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)
}
