package devtools

import (
	"context"
	"net/http"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"app/services/contract"
	"app/services/providers"
)

const baizhiMCPEndpoint = "https://agent-toolkit.app.baizhi.cloud/mcp"

var baizhiMCPAllowedTools = map[string]bool{
	"websearch_search": true,
	"web_scrape":       true,
	"web_extract":      true,
}

// baizhiMCPExecutor implements the Baizhi Cloud hosted MCP web tools.
type baizhiMCPExecutor struct {
	client  *http.Client
	baseURL string
}

func NewBaizhiMCPExecutor() *baizhiMCPExecutor {
	return &baizhiMCPExecutor{client: http.DefaultClient, baseURL: baizhiMCPEndpoint}
}

func (e *baizhiMCPExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	switch req.ActionID {
	case "baizhi_mcp.list_tools", "baizhi_mcp.call_tool":
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	_, apiKey, err := providers.ResolveAPIKeySecret(req.Credentials, "Baizhi", providers.APIKeyHeader("Authorization", "Bearer "))
	if err != nil {
		return nil, err
	}
	if strings.HasPrefix(strings.ToLower(strings.TrimSpace(apiKey)), "bearer ") {
		return nil, contract.Errorf(contract.ErrInvalidInput, "Paste the Baizhi API Key without the Bearer prefix")
	}
	auth := providers.APIKeyAuth{HeaderName: "Authorization", HeaderValue: "Bearer " + apiKey}

	var toolName string
	var arguments map[string]any
	if req.ActionID == "baizhi_mcp.call_tool" {
		var err error
		toolName, err = providers.ProviderInputString(req.Input, "toolName")
		if err != nil {
			return nil, err
		}
		if !baizhiMCPAllowedTools[toolName] {
			return nil, contract.Errorf(contract.ErrInvalidInput, "Only Baizhi web search, page reading, and extraction tools are supported")
		}
		arguments = map[string]any{}
		if value, exists := req.Input["arguments"]; exists && value != nil {
			record, ok := value.(map[string]any)
			if !ok {
				return nil, contract.Errorf(contract.ErrInvalidInput, "arguments must be a JSON object.")
			}
			arguments = record
		}
	}

	run := func(session *mcp.ClientSession) (any, error) {
		if req.ActionID == "baizhi_mcp.list_tools" {
			tools, err := e.listTools(ctx, session)
			if err != nil {
				return nil, err
			}
			selected, err := baizhiMCPSelectReadable(tools)
			if err != nil {
				return nil, err
			}
			return map[string]any{"tools": baizhiMCPToolSummaries(selected)}, nil
		}

		tools, err := e.listTools(ctx, session)
		if err != nil {
			return nil, err
		}
		var matches []*mcp.Tool
		for _, tool := range tools {
			if tool.Name == toolName {
				matches = append(matches, tool)
			}
		}
		if len(matches) > 1 {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Baizhi MCP tools/list returned multiple definitions for the requested tool")
		}
		if len(matches) == 0 || !baizhiMCPIsReadable(matches[0]) {
			return nil, contract.Errorf(contract.ErrInvalidInput, "Baizhi MCP tool %s is unavailable or not read-only", toolName)
		}

		result, err := session.CallTool(ctx, &mcp.CallToolParams{Name: toolName, Arguments: arguments})
		if err != nil {
			return nil, err
		}
		if result.IsError {
			return nil, providers.MCPToolError("Baizhi", toolName, result)
		}
		if result.StructuredContent != nil {
			return map[string]any{"result": result.StructuredContent}, nil
		}

		return map[string]any{"result": result}, nil
	}

	out, err := providers.MCPClient{
		Client:   e.client,
		Endpoint: e.baseURL,
		Headers:  map[string]string{auth.HeaderName: auth.HeaderValue},
		Label:    "Baizhi",
	}.WithSession(ctx, run)
	if err != nil {
		return nil, providers.ProviderRedactError(err, apiKey)
	}

	return out, nil
}

// listTools pages through tools/list with bounded page and tool counts.
func (e *baizhiMCPExecutor) listTools(ctx context.Context, session *mcp.ClientSession) ([]*mcp.Tool, error) {
	const maxPages, maxTools = 20, 1000

	var tools []*mcp.Tool
	var cursor string
	seen := map[string]bool{}
	for page := 0; ; page++ {
		if page >= maxPages {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Baizhi MCP tools/list exceeded %d pages", maxPages)
		}
		params := &mcp.ListToolsParams{}
		if cursor != "" {
			params.Cursor = cursor
		}
		result, err := session.ListTools(ctx, params)
		if err != nil {
			return nil, err
		}
		if len(tools)+len(result.Tools) > maxTools {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Baizhi MCP tools/list exceeded %d tools", maxTools)
		}
		tools = append(tools, result.Tools...)
		if result.NextCursor == "" {
			return tools, nil
		}
		if seen[result.NextCursor] {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Baizhi MCP tools/list returned a repeated cursor")
		}
		seen[result.NextCursor] = true
		cursor = result.NextCursor
	}
}

func baizhiMCPSelectReadable(tools []*mcp.Tool) ([]*mcp.Tool, error) {
	selected := make([]*mcp.Tool, 0, len(tools))
	names := map[string]bool{}
	for _, tool := range tools {
		if !baizhiMCPAllowedTools[tool.Name] {
			continue
		}
		if names[tool.Name] {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Baizhi MCP tools/list returned duplicate web tool names")
		}
		names[tool.Name] = true
		selected = append(selected, tool)
	}

	readable := selected[:0]
	for _, tool := range selected {
		if baizhiMCPIsReadable(tool) {
			readable = append(readable, tool)
		}
	}

	return readable, nil
}

// baizhiMCPIsReadable withholds tools that advertise write or destructive
// behavior. Tools without annotations are treated as readable.
func baizhiMCPIsReadable(tool *mcp.Tool) bool {
	if !baizhiMCPAllowedTools[tool.Name] {
		return false
	}
	if tool.Annotations == nil {
		return true
	}
	if tool.Annotations.DestructiveHint != nil && *tool.Annotations.DestructiveHint {
		return false
	}

	return tool.Annotations.ReadOnlyHint
}

func baizhiMCPToolSummaries(tools []*mcp.Tool) []any {
	summaries := make([]any, 0, len(tools))
	for _, tool := range tools {
		summary := map[string]any{"name": tool.Name, "inputSchema": tool.InputSchema}
		if tool.Description != "" {
			summary["description"] = tool.Description
		}
		if tool.Annotations != nil {
			summary["annotations"] = tool.Annotations
		}
		summaries = append(summaries, summary)
	}

	return summaries
}
