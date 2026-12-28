package providers

import (
	"context"
	"net/http"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"app/services/contract"
)

// OAuth2MCPConfig describes an OAuth2-protected streamable-HTTP MCP endpoint.
type OAuth2MCPConfig struct {
	Label    string
	Endpoint string
	TokenURL string
	Exchange OAuth2TokenExchange
}

// OAuth2MCPExecute resolves the OAuth2 bearer token and runs one MCP session,
// redacting credential secrets from any error it returns.
func OAuth2MCPExecute(
	ctx context.Context,
	client *http.Client,
	config OAuth2MCPConfig,
	credentials string,
	run func(*mcp.ClientSession) (any, error),
) (any, error) {
	credential, err := ReadOAuth2Credential(credentials, config.Label)
	if err != nil {
		return nil, err
	}
	secrets := credential.Secrets()
	exchange := config.Exchange
	if exchange.URL == "" {
		exchange.URL = config.TokenURL
	}
	if exchange.URL == "" {
		exchange.URL = credential.TokenURL
	}
	token, err := OAuth2AccessToken(ctx, client, config.Label, exchange, credential)
	if err != nil {
		return nil, err
	}
	endpoint := config.Endpoint
	if strings.TrimSpace(endpoint) == "" {
		return nil, contract.Errorf(contract.ErrProviderRequest, "%s MCP endpoint is not configured.", config.Label)
	}
	out, err := MCPClient{
		Client:   client,
		Endpoint: endpoint,
		Label:    config.Label,
		Headers:  map[string]string{"authorization": "Bearer " + token},
	}.WithSession(ctx, run)
	if err != nil {
		return nil, ProviderRedactAll(err, secrets...)
	}

	return out, nil
}

// OAuth2MCPListTools returns the MCP tool catalog normalized for provider actions.
func OAuth2MCPListTools(ctx context.Context, session *mcp.ClientSession) (any, error) {
	result, err := session.ListTools(ctx, nil)
	if err != nil {
		return nil, err
	}
	tools := make([]any, 0, len(result.Tools))
	for _, tool := range result.Tools {
		summary := map[string]any{"name": tool.Name, "inputSchema": tool.InputSchema}
		if tool.Description != "" {
			summary["description"] = tool.Description
		}
		tools = append(tools, summary)
	}

	return map[string]any{"tools": tools}, nil
}

// OAuth2MCPAction maps one provider action onto an MCP tool call.
type OAuth2MCPAction struct {
	Tool      string
	ListTools bool
	Required  []string
	ArgConst  map[string]any
	ArgMap    map[string]string // input field -> tool argument name
	Arguments func(input map[string]any) (map[string]any, error)
}

func requireMCPInput(input map[string]any, field string) error {
	value, ok := input[field]
	if !ok || value == nil {
		return contract.Errorf(contract.ErrInvalidInput, "%s is required.", field)
	}
	switch typed := value.(type) {
	case string:
		if strings.TrimSpace(typed) == "" {
			return contract.Errorf(contract.ErrInvalidInput, "%s is required.", field)
		}
	case []any:
		if len(typed) == 0 {
			return contract.Errorf(contract.ErrInvalidInput, "%s must not be empty.", field)
		}
	case map[string]any:
		if len(typed) == 0 {
			return contract.Errorf(contract.ErrInvalidInput, "%s must not be empty.", field)
		}
	}

	return nil
}

// OAuth2MCPExecuteAction resolves the action's MCP tool call, performs it, and
// redacts credential secrets from any error.
func OAuth2MCPExecuteAction(
	ctx context.Context,
	client *http.Client,
	config OAuth2MCPConfig,
	credentials, actionID string,
	actions map[string]OAuth2MCPAction,
	input map[string]any,
) (any, error) {
	action, ok := actions[actionID]
	if !ok {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", actionID)
	}
	if input == nil {
		input = map[string]any{}
	}
	for _, field := range action.Required {
		if err := requireMCPInput(input, field); err != nil {
			return nil, err
		}
	}

	return OAuth2MCPExecute(ctx, client, config, credentials, func(session *mcp.ClientSession) (any, error) {
		if action.ListTools {
			return OAuth2MCPListTools(ctx, session)
		}
		arguments := map[string]any{}
		for key, value := range action.ArgConst {
			arguments[key] = value
		}
		for field, key := range action.ArgMap {
			if value, exists := input[field]; exists && value != nil {
				arguments[key] = value
			}
		}
		if action.Arguments != nil {
			built, err := action.Arguments(input)
			if err != nil {
				return nil, err
			}
			for key, value := range built {
				arguments[key] = value
			}
		}
		return OAuth2MCPCallTool(ctx, session, config.Label, action.Tool, arguments)
	})
}

// OAuth2MCPCallTool invokes one MCP tool and returns its normalized result.
func OAuth2MCPCallTool(ctx context.Context, session *mcp.ClientSession, label, toolName string, arguments map[string]any) (any, error) {
	if arguments == nil {
		arguments = map[string]any{}
	}
	result, err := session.CallTool(ctx, &mcp.CallToolParams{Name: toolName, Arguments: arguments})
	if err != nil {
		return nil, err
	}
	if result.IsError {
		return nil, MCPToolError(label, toolName, result)
	}
	if result.StructuredContent != nil {
		return map[string]any{"result": result.StructuredContent}, nil
	}

	return map[string]any{"result": result}, nil
}
