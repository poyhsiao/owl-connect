package productivity

import (
	"context"
	"net/http"

	"app/services/contract"
	"app/services/providers"
)

const linearMCPEndpoint = "https://mcp.linear.app/mcp"

var linearMCPSpec = providers.OAuthMCPSpec{
	Label: "Linear MCP",
	Tools: map[string]string{
		"linear_mcp.get_self":            "get_user",
		"linear_mcp.list_issues":         "list_issues",
		"linear_mcp.get_issue":           "get_issue",
		"linear_mcp.list_comments":       "list_comments",
		"linear_mcp.list_teams":          "list_teams",
		"linear_mcp.list_projects":       "list_projects",
		"linear_mcp.list_issue_statuses": "list_issue_statuses",
		"linear_mcp.list_issue_labels":   "list_issue_labels",
		"linear_mcp.create_issue":        "save_issue",
		"linear_mcp.update_issue":        "save_issue",
		"linear_mcp.create_comment":      "save_comment",
	},
	Required: map[string][]string{
		"linear_mcp.get_issue":           {"id"},
		"linear_mcp.list_comments":       {"issueId"},
		"linear_mcp.list_issue_statuses": {"team"},
		"linear_mcp.create_issue":        {"title", "team"},
		"linear_mcp.update_issue":        {"id"},
		"linear_mcp.create_comment":      {"issueId", "body"},
	},
	FixedArguments: map[string]map[string]any{
		"linear_mcp.get_self": {"query": "me"},
	},
}

type LinearMCPExecutor struct {
	client   *http.Client
	endpoint string
}

func NewLinearMCPExecutor() *LinearMCPExecutor {
	return &LinearMCPExecutor{client: http.DefaultClient, endpoint: linearMCPEndpoint}
}

func (e *LinearMCPExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	return providers.ExecuteOAuthMCP(ctx, e.client, e.endpoint, linearMCPSpec, req)
}
