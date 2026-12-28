package productivity

import (
	"context"
	"net/http"

	"app/services/contract"
	"app/services/providers"
)

const notionMCPEndpoint = "https://mcp.notion.com/mcp"

var notionMCPSpec = providers.OAuthMCPSpec{
	Label: "Notion MCP",
	Tools: map[string]string{
		"notion_mcp.get_self":       "notion-get-users",
		"notion_mcp.search":         "notion-search",
		"notion_mcp.fetch_page":     "notion-fetch",
		"notion_mcp.list_comments":  "notion-get-comments",
		"notion_mcp.tool_access":    "notion-get-tool-access",
		"notion_mcp.create_pages":   "notion-create-pages",
		"notion_mcp.update_page":    "notion-update-page",
		"notion_mcp.create_comment": "notion-create-comment",
	},
	Required: map[string][]string{
		"notion_mcp.fetch_page":     {"id"},
		"notion_mcp.list_comments":  {"page_id"},
		"notion_mcp.create_pages":   {"pages"},
		"notion_mcp.update_page":    {"page_id", "command"},
		"notion_mcp.create_comment": {"page_id", "markdown"},
	},
	FixedArguments: map[string]map[string]any{
		"notion_mcp.get_self": {"user_id": "self"},
	},
}

type NotionMCPExecutor struct {
	client   *http.Client
	endpoint string
}

func NewNotionMCPExecutor() *NotionMCPExecutor {
	return &NotionMCPExecutor{client: http.DefaultClient, endpoint: notionMCPEndpoint}
}

func (e *NotionMCPExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	return providers.ExecuteOAuthMCP(ctx, e.client, e.endpoint, notionMCPSpec, req)
}
