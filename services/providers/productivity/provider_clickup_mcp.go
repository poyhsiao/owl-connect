package productivity

import (
	"context"
	"net/http"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"app/services/contract"
	"app/services/providers"
)

const clickupMcpEndpoint = "https://mcp.clickup.com/mcp"

var clickupMcpTools = map[string]string{
	"search_workspace":        "clickup_search",
	"get_task":                "clickup_get_task",
	"get_workspace_hierarchy": "clickup_get_workspace_hierarchy",
	"get_workspace_members":   "clickup_get_workspace_members",
	"create_task":             "clickup_create_task",
	"update_task":             "clickup_update_task",
	"create_task_comment":     "clickup_create_comment",
	"send_chat_message":       "clickup_send_chat_message",
}

var clickupMcpRequired = map[string][]string{
	"clickup_mcp.create_task":         {"name", "list_id"},
	"clickup_mcp.create_task_comment": {"entity_id", "comment_text"},
	"clickup_mcp.get_task":            {"task_id"},
	"clickup_mcp.send_chat_message":   {"channel_id", "content"},
	"clickup_mcp.update_task":         {"task_id"},
}

type clickupMcpExecutor struct {
	client   *http.Client
	endpoint string
}

func NewClickupMcpExecutor() *clickupMcpExecutor {
	return &clickupMcpExecutor{client: http.DefaultClient, endpoint: clickupMcpEndpoint}
}

func (e *clickupMcpExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	secret, _, _, err := providers.ProviderOAuthCredential(req.Credentials, "ClickUp MCP")
	if err != nil {
		return nil, err
	}
	action := strings.TrimPrefix(req.ActionID, "clickup_mcp.")
	toolName, known := clickupMcpTools[action]
	if !known {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	for _, field := range clickupMcpRequired[req.ActionID] {
		if _, err := providers.ProviderInputString(input, field); err != nil {
			return nil, err
		}
	}

	out, err := providers.MCPClient{
		Client:   e.client,
		Endpoint: e.endpoint,
		Headers:  map[string]string{"authorization": "Bearer " + secret},
		Label:    "ClickUp MCP",
	}.WithSession(ctx, func(session *mcp.ClientSession) (any, error) {
		result, err := session.CallTool(ctx, &mcp.CallToolParams{Name: toolName, Arguments: input})
		if err != nil {
			return nil, err
		}
		if result.IsError {
			return nil, providers.MCPToolError("ClickUp MCP", toolName, result)
		}
		if result.StructuredContent != nil {
			return map[string]any{"result": result.StructuredContent}, nil
		}
		for _, content := range result.Content {
			if text, ok := content.(*mcp.TextContent); ok {
				return map[string]any{"result": text.Text}, nil
			}
		}
		return map[string]any{"result": result.Content}, nil
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}

	return out, nil
}
