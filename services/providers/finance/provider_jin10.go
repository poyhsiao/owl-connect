package finance

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"app/services/contract"
	"app/services/providers"
)

const (
	jin10DefaultEndpoint = "https://mcp.jin10.com/mcp"
	jin10QuoteCodesURI   = "quote://codes"
)

var jin10ToolActions = map[string]bool{
	"get_quote": true, "get_kline": true, "list_flash": true, "search_flash": true,
	"list_news": true, "search_news": true, "get_news": true, "list_calendar": true,
}

// Jin10Executor implements the Jin10 MCP tools.
type Jin10Executor struct {
	Client   *http.Client
	Endpoint string
}

func NewJin10Executor() *Jin10Executor {
	return &Jin10Executor{Client: http.DefaultClient, Endpoint: jin10DefaultEndpoint}
}

func (e *Jin10Executor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	_, apiKey, err := providers.ResolveAPIKeySecret(req.Credentials, "Jin10", providers.APIKeyHeader("Authorization", "Bearer "))
	if err != nil {
		return nil, err
	}
	action := strings.TrimPrefix(req.ActionID, "jin10.")
	if action != "list_quote_codes" && !jin10ToolActions[action] {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	if err := jin10Validate(action, req.Input); err != nil {
		return nil, err
	}

	endpoint := e.Endpoint
	if strings.TrimSpace(endpoint) == "" {
		endpoint = jin10DefaultEndpoint
	}
	client := providers.MCPClient{
		Client:   e.Client,
		Endpoint: endpoint,
		Headers:  map[string]string{"Authorization": "Bearer " + apiKey},
		Label:    "Jin10",
	}
	out, err := client.WithSession(ctx, func(session *mcp.ClientSession) (any, error) {
		if action == "list_quote_codes" {
			result, err := session.ReadResource(ctx, &mcp.ReadResourceParams{URI: jin10QuoteCodesURI})
			if err != nil {
				return nil, err
			}
			if len(result.Contents) == 0 || result.Contents[0].Text == "" {
				return nil, contract.Errorf(contract.ErrProviderRequest, "jin10 quote code resource returned no text.")
			}
			var value any
			if err := json.Unmarshal([]byte(result.Contents[0].Text), &value); err != nil {
				return nil, contract.Errorf(contract.ErrProviderRequest, "jin10 quote code resource returned invalid JSON.")
			}
			return value, nil
		}
		arguments := make(map[string]any, len(req.Input))
		for key, value := range req.Input {
			if value != nil {
				arguments[key] = value
			}
		}
		result, err := session.CallTool(ctx, &mcp.CallToolParams{Name: action, Arguments: arguments})
		if err != nil {
			return nil, err
		}
		if result.IsError {
			return nil, providers.MCPToolError("jin10 MCP tool "+action, action, result)
		}
		if result.StructuredContent != nil {
			return result.StructuredContent, nil
		}
		return map[string]any{"content": result.Content}, nil
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, apiKey)
	}
	return out, nil
}

func jin10Validate(action string, input map[string]any) error {
	switch action {
	case "get_kline":
		if _, err := providers.ProviderInputString(input, "code"); err != nil {
			return err
		}
		if count, ok, err := providers.ProviderOptionalInt(input, "count"); err != nil {
			return err
		} else if ok && (count < 1 || count > 100) {
			return contract.Errorf(contract.ErrInvalidInput, "count must be between 1 and 100.")
		}
	case "search_news":
		if _, err := providers.ProviderInputString(input, "keyword"); err != nil {
			return err
		}
	}
	return nil
}
