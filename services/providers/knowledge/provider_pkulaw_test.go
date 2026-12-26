package knowledge

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"app/services/contract"
	"app/services/providers/providertest"
)

const pkulawTestCredentials = `{"apiKey":"pkulaw-secret"}`

func newPkulawTestExecutor(t *testing.T) (*pkulawExecutor, *string) {
	t.Helper()
	var gotAuthorization string
	server := mcp.NewServer(&mcp.Implementation{Name: "fake-pkulaw", Version: "1.0"}, nil)
	register := func(name string, content string) {
		server.AddTool(&mcp.Tool{Name: name, InputSchema: map[string]any{"type": "object"}},
			func(_ context.Context, _ *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
				return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: content}}}, nil
			})
	}
	register("search_article", `{"articles":[{"title":"民法典","number":"第一条"}]}`)
	register("get_article", `{"article":{"title":"民法典","number":"第一条","text":"为了保护民事主体..."}}`)
	register("get_law_list", `{"laws":[{"title":"民法典"}]}`)
	register("search_case", `{"cases":[{"title":"案例一"}]}`)
	register("get_case_list", `{"cases":[{"title":"案例二"}]}`)
	handler := mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return server }, nil)
	httpServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotAuthorization = r.Header.Get("authorization")
		handler.ServeHTTP(w, r)
	}))
	t.Cleanup(httpServer.Close)
	executor := NewPkulawExecutor()
	executor.client, executor.baseURL = httpServer.Client(), httpServer.URL
	return executor, &gotAuthorization
}

func TestPkulawActions(t *testing.T) {
	t.Parallel()
	cases := []struct {
		action   string
		input    map[string]any
		wantKey  string
		wantSize int
	}{
		{"pkulaw.list_tools", map[string]any{"serverId": "law-semantic"}, "tools", 5},
		{"pkulaw.call_tool", map[string]any{"serverId": "law-semantic", "toolName": "get_law_list", "arguments": map[string]any{}}, "result", 0},
		{"pkulaw.search_law_articles", map[string]any{"query": "合同違約"}, "articles", 1},
		{"pkulaw.get_law_article", map[string]any{"title": "民法典", "number": "第一條"}, "article", 0},
		{"pkulaw.search_laws", map[string]any{"title": "民法典"}, "laws", 1},
		{"pkulaw.search_cases", map[string]any{"text": "租賃糾紛"}, "cases", 1},
		{"pkulaw.search_case_documents", map[string]any{"fulltext": "侵權"}, "cases", 1},
	}
	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			t.Parallel()
			executor, gotAuthorization := newPkulawTestExecutor(t)
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Credentials: pkulawTestCredentials, Input: tc.input,
			})
			if err != nil {
				t.Fatalf("Execute: %v", err)
			}
			if *gotAuthorization != "Bearer pkulaw-secret" {
				t.Fatalf("authorization = %q", *gotAuthorization)
			}
			value := out.(map[string]any)[tc.wantKey]
			if tc.wantSize > 0 && len(value.([]any)) != tc.wantSize {
				t.Fatalf("%s = %v", tc.wantKey, value)
			}
		})
	}
}

func TestPkulawErrors(t *testing.T) {
	t.Parallel()
	executor, _ := newPkulawTestExecutor(t)
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "pkulaw.list_tools"})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "pkulaw.search_laws", Credentials: pkulawTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "pkulaw.unknown", Credentials: pkulawTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, "bad pkulaw-secret", http.StatusUnauthorized)
	}))
	t.Cleanup(server.Close)
	bad := NewPkulawExecutor()
	bad.client, bad.baseURL = server.Client(), server.URL
	_, err = bad.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "pkulaw.list_tools", Credentials: pkulawTestCredentials,
		Input: map[string]any{"serverId": "law-semantic"},
	})
	if err == nil {
		t.Fatal("expected upstream error")
	}
	providertest.AssertRuntimeCode(t, err, "provider_error")
	if strings.Contains(err.Error(), "pkulaw-secret") {
		t.Fatalf("secret leaked: %v", err)
	}

}
