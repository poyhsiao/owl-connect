package providers

import (
	"context"
	"net/http"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"app/services/contract"
)

// OAuthMCPSpec maps provider actions to hosted MCP tools behind an OAuth2 bearer token.
type OAuthMCPSpec struct {
	Label          string
	Tools          map[string]string
	Required       map[string][]string
	FixedArguments map[string]map[string]any
}

// ExecuteOAuthMCP calls one MCP tool with the OAuth2 credential injected as a
// bearer token and redacts the secret from transport and tool errors.
func ExecuteOAuthMCP(
	ctx context.Context,
	client *http.Client,
	endpoint string,
	spec OAuthMCPSpec,
	req contract.ExecuteRequest,
) (any, error) {
	tool, ok := spec.Tools[req.ActionID]
	if !ok {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	secret, tokenType, _, err := ProviderOAuthCredential(req.Credentials, spec.Label)
	if err != nil {
		return nil, err
	}
	if tokenType == "" {
		tokenType = "Bearer"
	}

	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	for _, field := range spec.Required[req.ActionID] {
		if err := mcpRequireField(input, field); err != nil {
			return nil, err
		}
	}

	arguments := ProviderCompactMap(input)
	for key, value := range spec.FixedArguments[req.ActionID] {
		arguments[key] = value
	}

	run := func(session *mcp.ClientSession) (any, error) {
		result, err := session.CallTool(ctx, &mcp.CallToolParams{Name: tool, Arguments: arguments})
		if err != nil {
			return nil, err
		}
		if result.IsError {
			return nil, MCPToolError(spec.Label, tool, result)
		}
		if result.StructuredContent != nil {
			return map[string]any{"result": result.StructuredContent}, nil
		}

		return map[string]any{"result": result}, nil
	}

	out, err := MCPClient{
		Client:   client,
		Endpoint: endpoint,
		Headers:  map[string]string{"authorization": tokenType + " " + secret},
		Label:    spec.Label,
	}.WithSession(ctx, run)
	if err != nil {
		return nil, ProviderRedactError(err, secret)
	}

	return out, nil
}

func mcpRequireField(input map[string]any, name string) error {
	value, ok := input[name]
	if !ok || value == nil {
		return contract.Errorf(contract.ErrInvalidInput, "%s is required.", name)
	}
	if text, ok := value.(string); ok && text == "" {
		return contract.Errorf(contract.ErrInvalidInput, "%s is required.", name)
	}

	return nil
}
