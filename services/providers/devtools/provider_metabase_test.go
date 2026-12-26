package devtools

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"app/services/contract"
	"app/services/providers/providertest"
)

const metabaseTestCredentials = `{"apiKey":"mb-secret","instanceUrl":"https://mb.example.com"}`

func TestMetabaseExecutorRESTActions(t *testing.T) {
	t.Parallel()

	var lastRequest *http.Request
	status := http.StatusOK
	body := `{}`
	server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		lastRequest = r
		_, _ = io.ReadAll(r.Body)
		w.WriteHeader(status)
		_, _ = io.WriteString(w, body)
	})

	executor := NewMetabaseExecutor()
	executor.client, executor.baseURL, executor.AllowPrivateNetwork = server.Client(), server.URL+"/api", true
	execute := func(action string, creds string, input map[string]any) (any, error) {
		t.Helper()

		return executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID:    action,
			Input:       input,
			Credentials: creds,
		})
	}

	cases := []struct {
		action, path, key, response string
		input                       map[string]any
	}{
		{"metabase.get_current_user", "/api/user/current", "user", `{"id":1,"common_name":"Ada"}`, nil},
		{"metabase.list_databases", "/api/database", "databases", `[{"id":1}]`, map[string]any{"canQuery": true}},
		{"metabase.get_database", "/api/database/1", "database", `{"id":1}`, map[string]any{"id": 1}},
		{"metabase.list_collections", "/api/collection", "collections", `[{"id":2}]`, nil},
		{"metabase.get_collection", "/api/collection/2", "collection", `{"id":2}`, map[string]any{"id": 2}},
		{"metabase.list_cards", "/api/card", "cards", `[{"id":3}]`, nil},
		{"metabase.get_card", "/api/card/3", "card", `{"id":3}`, map[string]any{"id": 3}},
		{"metabase.list_dashboards", "/api/dashboard", "dashboards", `[{"id":4}]`, nil},
		{"metabase.get_dashboard", "/api/dashboard/4", "dashboard", `{"id":4}`, map[string]any{"id": 4}},
		{"metabase.search", "/api/search", "results", `[{"id":5,"name":"Sales"}]`, map[string]any{"query": "Sales"}},
	}
	for _, tc := range cases {
		status, body = http.StatusOK, tc.response
		out, err := execute(tc.action, metabaseTestCredentials, tc.input)
		if err != nil {
			t.Fatalf("%s: %v", tc.action, err)
		}
		if lastRequest.URL.Path != tc.path || lastRequest.Header.Get("x-api-key") != "mb-secret" {
			t.Fatalf("%s = %s %s", tc.action, lastRequest.URL.Path, lastRequest.Header.Get("x-api-key"))
		}
		value, ok := out.(map[string]any)[tc.key]
		if !ok {
			t.Fatalf("%s = %#v", tc.action, out)
		}
		if tc.key == "user" && value.(map[string]any)["common_name"] != "Ada" {
			t.Fatalf("get_current_user = %#v", out)
		}
	}

	status, body = http.StatusUnauthorized, `{"message":"bad key mb-secret"}`
	_, err := execute("metabase.get_current_user", metabaseTestCredentials, nil)
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
	if strings.Contains(err.Error(), "mb-secret") {
		t.Fatalf("secret leaked: %v", err)
	}
	status, body = http.StatusTooManyRequests, `{"message":"slow"}`
	_, err = execute("metabase.get_current_user", metabaseTestCredentials, nil)
	providertest.AssertRuntimeCode(t, err, "rate_limited")
	_, err = execute("metabase.get_current_user", `{}`, nil)
	providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
	_, err = execute("metabase.get_database", metabaseTestCredentials, map[string]any{"id": "a/b"})
	providertest.AssertRuntimeCode(t, err, "invalid_input")
}

func TestMetabaseExecutorMCPActions(t *testing.T) {
	t.Parallel()

	server := mcp.NewServer(&mcp.Implementation{Name: "fake-metabase-mcp", Version: "1.0"}, nil)
	register := func(name string, structured map[string]any) {
		server.AddTool(&mcp.Tool{Name: name, InputSchema: map[string]any{"type": "object"}},
			func(context.Context, *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
				raw, err := json.Marshal(structured)
				if err != nil {
					return nil, err
				}
				return &mcp.CallToolResult{
					Content:           []mcp.Content{&mcp.TextContent{Text: string(raw)}},
					StructuredContent: structured,
				}, nil
			})
	}
	queryResult := map[string]any{
		"status":       "completed",
		"row_count":    1,
		"running_time": 5,
		"data": map[string]any{
			"cols": []any{map[string]any{"name": "id", "display_name": "ID", "base_type": "type/Integer"}},
			"rows": []any{[]any{1}},
		},
	}
	cardResult := map[string]any{
		"id": 9, "name": "Q", "collection_id": nil, "collection_path": "/Root",
		"description": nil, "display": "table", "url": "http://mb/question/9", "archived": false,
	}
	dashboardResult := map[string]any{
		"id": 8, "name": "D", "collection_id": nil, "collection_path": "/Root",
		"description": nil, "dashcard_ids": []any{1}, "url": "http://mb/dashboard/8", "archived": false,
	}
	register("construct_query", map[string]any{"query_handle": "123e4567-e89b-12d3-a456-426614174000"})
	register("construct_native_query", map[string]any{"query_handle": "123e4567-e89b-12d3-a456-426614174000"})
	register("query", queryResult)
	register("execute_query", queryResult)
	register("execute_sql", queryResult)
	register("execute_question", queryResult)
	register("create_question", cardResult)
	register("update_question", cardResult)
	register("create_metric", cardResult)
	register("update_metric", cardResult)
	register("create_dashboard", dashboardResult)
	register("update_dashboard", dashboardResult)
	register("create_collection", map[string]any{"id": 3, "name": "C", "parent_id": nil, "location": "/", "description": nil})
	register("search", map[string]any{"data": []any{map[string]any{
		"id": 1, "type": "table", "name": "Orders", "display_name": nil, "description": nil,
		"database_id": 1, "database_schema": nil,
	}}, "total_count": 1})
	register("read_resource", map[string]any{
		"resources": []any{map[string]any{"uri": "metabase://docs/1", "content": "docs"}},
		"output":    "ok",
	})
	server.AddResource(&mcp.Resource{URI: "metabase://docs/1", Name: "Docs", MIMEType: "text/plain"},
		func(_ context.Context, req *mcp.ReadResourceRequest) (*mcp.ReadResourceResult, error) {
			return &mcp.ReadResourceResult{Contents: []*mcp.ResourceContents{
				{URI: req.Params.URI, MIMEType: "text/plain", Text: "documentation"},
			}}, nil
		})

	httpMCP := mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return server }, nil)
	httpServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/api/metabase-mcp") {
			httpMCP.ServeHTTP(w, r)
			return
		}
		w.WriteHeader(http.StatusOK)
		_, _ = io.WriteString(w, `{}`)
	}))
	t.Cleanup(httpServer.Close)

	executor := NewMetabaseExecutor()
	executor.client, executor.baseURL, executor.AllowPrivateNetwork = httpServer.Client(), httpServer.URL+"/api", true
	credentials := `{"apiKey":"mb-secret","instanceUrl":"` + httpServer.URL + `"}`
	execute := func(action string, input map[string]any) (any, error) {
		t.Helper()

		return executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID:    action,
			Input:       input,
			Credentials: credentials,
		})
	}

	out, err := execute("metabase.construct_query", map[string]any{"query": "orders"})
	if err != nil {
		t.Fatalf("construct_query: %v", err)
	}
	if out.(map[string]any)["queryHandle"] != "123e4567-e89b-12d3-a456-426614174000" {
		t.Fatalf("construct_query = %#v", out)
	}
	if _, err := execute("metabase.construct_native_query", map[string]any{"databaseId": 1, "sql": "select 1"}); err != nil {
		t.Fatalf("construct_native_query: %v", err)
	}
	for _, action := range []string{"metabase.query", "metabase.execute_query", "metabase.execute_sql", "metabase.execute_question"} {
		out, err := execute(action, map[string]any{"queryHandle": "123e4567-e89b-12d3-a456-426614174000"})
		if err != nil {
			t.Fatalf("%s: %v", action, err)
		}
		if out.(map[string]any)["rowCount"] != 1 {
			t.Fatalf("%s = %#v", action, out)
		}
	}
	for _, action := range []string{"metabase.create_question", "metabase.update_question", "metabase.create_metric", "metabase.update_metric"} {
		out, err := execute(action, map[string]any{"name": "Q"})
		if err != nil {
			t.Fatalf("%s: %v", action, err)
		}
		if out.(map[string]any)["id"] != 9 {
			t.Fatalf("%s = %#v", action, out)
		}
	}
	for _, action := range []string{"metabase.create_dashboard", "metabase.update_dashboard"} {
		out, err := execute(action, map[string]any{"name": "D"})
		if err != nil {
			t.Fatalf("%s: %v", action, err)
		}
		if out.(map[string]any)["id"] != 8 {
			t.Fatalf("%s = %#v", action, out)
		}
	}
	if _, err := execute("metabase.create_collection", map[string]any{"name": "C"}); err != nil {
		t.Fatalf("create_collection: %v", err)
	}
	out, err = execute("metabase.search_content", map[string]any{"termQueries": []any{"orders"}})
	if err != nil {
		t.Fatalf("search_content: %v", err)
	}
	if out.(map[string]any)["totalCount"] != 1 {
		t.Fatalf("search_content = %#v", out)
	}
	if _, err := execute("metabase.read_resource", map[string]any{"uris": []any{"metabase://docs/1"}}); err != nil {
		t.Fatalf("read_resource: %v", err)
	}
	if _, err := execute("metabase.list_mcp_tools", nil); err != nil {
		t.Fatalf("list_mcp_tools: %v", err)
	}
	if _, err := execute("metabase.list_mcp_resources", nil); err != nil {
		t.Fatalf("list_mcp_resources: %v", err)
	}
	if _, err := execute("metabase.read_mcp_resource", map[string]any{"uri": "metabase://docs/1"}); err != nil {
		t.Fatalf("read_mcp_resource: %v", err)
	}

	_, err = execute("metabase.query", map[string]any{"query": "a", "queryHandle": "b"})
	providertest.AssertRuntimeCode(t, err, "invalid_input")
	_, err = execute("metabase.read_mcp_resource", map[string]any{"uri": "https://evil.example.com"})
	providertest.AssertRuntimeCode(t, err, "invalid_input")
	_, err = execute("metabase.execute_query", nil)
	providertest.AssertRuntimeCode(t, err, "invalid_input")
}
