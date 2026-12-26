package marketing

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"app/services/contract"
	"app/services/providers"
)

const sifMcpEndpoint = "https://mcp.sif.com/mcp"

type sifExecutor struct {
	client   *http.Client
	endpoint string
}

func NewSifExecutor() *sifExecutor {
	return &sifExecutor{client: http.DefaultClient, endpoint: sifMcpEndpoint}
}

var sifActions = map[string]bool{
	"sif.call_tool":                           true,
	"sif.list_tools":                          true,
	"sif.market_discover_competitors":         true,
	"sif.market_get_asin_aba_footprint":       true,
	"sif.market_get_asin_keyword_signals":     true,
	"sif.market_get_asin_profile":             true,
	"sif.market_get_keyword_competition":      true,
	"sif.market_get_keyword_demand":           true,
	"sif.market_get_keyword_history":          true,
	"sif.market_get_keyword_root_competitors": true,
	"sif.market_get_keyword_root_trend":       true,
	"sif.market_screen_keyword_opportunities": true,
}

var sifControlTools = map[string]bool{"ping": true, "sif_catalog": true}

func (e *sifExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	if !sifActions[req.ActionID] {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	secret, err := providers.ParseAPIKeyCredential(req.Credentials, "Sif")
	if err != nil {
		return nil, err
	}

	toolName := strings.TrimPrefix(req.ActionID, "sif.")
	arguments := map[string]any{}
	listTools := toolName == "list_tools"
	if toolName == "call_tool" {
		name, err := providers.ProviderInputString(req.Input, "toolName")
		if err != nil {
			return nil, err
		}
		toolName = name
		if value, exists := req.Input["arguments"]; exists && value != nil {
			object, ok := value.(map[string]any)
			if !ok {
				return nil, contract.Errorf(contract.ErrInvalidInput, "arguments must be a JSON object.")
			}
			arguments = object
		}
	} else if !listTools && req.Input != nil {
		arguments = req.Input
	}

	out, err := providers.MCPClient{
		Client:   e.client,
		Endpoint: e.endpoint,
		Headers:  map[string]string{"secret-key": secret},
		Label:    "Sif",
	}.WithSession(ctx, func(session *mcp.ClientSession) (any, error) {
		if listTools {
			return sifListTools(ctx, session)
		}
		return sifCallTool(ctx, session, toolName, arguments)
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	return out, nil
}

func sifListTools(ctx context.Context, session *mcp.ClientSession) (any, error) {
	result, err := session.ListTools(ctx, nil)
	if err != nil {
		return nil, err
	}
	tools := make([]any, 0, len(result.Tools))
	for _, tool := range result.Tools {
		if sifControlTools[tool.Name] {
			continue
		}
		tools = append(tools, map[string]any{"name": tool.Name, "inputSchema": tool.InputSchema})
	}
	return map[string]any{"tools": tools}, nil
}

func sifCallTool(ctx context.Context, session *mcp.ClientSession, toolName string, arguments map[string]any) (any, error) {
	result, err := session.CallTool(ctx, &mcp.CallToolParams{Name: toolName, Arguments: arguments})
	if err != nil {
		return nil, err
	}
	if result.IsError {
		return nil, providers.MCPToolError("Sif", toolName, result)
	}
	if result.StructuredContent != nil {
		return map[string]any{"result": result.StructuredContent}, nil
	}
	for _, item := range result.Content {
		text, ok := item.(*mcp.TextContent)
		if !ok || strings.TrimSpace(text.Text) == "" {
			continue
		}
		var decoded any
		if err := json.Unmarshal([]byte(text.Text), &decoded); err == nil {
			return map[string]any{"result": decoded}, nil
		}
		return map[string]any{"result": text.Text}, nil
	}
	return map[string]any{"result": result}, nil
}
