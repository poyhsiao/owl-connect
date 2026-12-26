package marketing

import (
	"context"
	"encoding/json"
	"net/http"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"app/services/contract"
	"app/services/providers"
)

const tiktokBusinessMCPEndpoint = "https://business-api.tiktok.com/open_mcp/tt-ads-mcp-flat"

// TikTokBusinessMCPExecutor calls the TikTok for Business MCP server over streamable HTTP.
type TikTokBusinessMCPExecutor struct {
	client   *http.Client
	baseURL  string
	tokenURL string
}

func NewTikTokBusinessMCPExecutor() *TikTokBusinessMCPExecutor {
	return &TikTokBusinessMCPExecutor{
		client:   http.DefaultClient,
		baseURL:  tiktokBusinessMCPEndpoint,
		tokenURL: "https://business-api.tiktok.com/open_mcp/tt-ads-mcp-flat/oauth/token",
	}
}

func (e *TikTokBusinessMCPExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	if req.ActionID != "tiktok_business_mcp.list_tools" && req.ActionID != "tiktok_business_mcp.call_tool" {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	credential, err := providers.ReadOAuth2Credential(req.Credentials, "TikTok for Business MCP")
	if err != nil {
		return nil, err
	}
	secrets := credential.Secrets()
	tokenEndpoint := e.tokenURL
	if credential.TokenURL != "" {
		tokenEndpoint = credential.TokenURL
	}
	token, err := providers.OAuth2AccessToken(ctx, e.client, "TikTok for Business MCP", providers.OAuth2TokenExchange{
		URL:       tokenEndpoint,
		GrantType: "client_credentials",
	}, credential)
	if err != nil {
		return nil, err
	}

	var toolName string
	var arguments map[string]any
	if req.ActionID == "tiktok_business_mcp.call_tool" {
		toolName, err = providers.ProviderInputString(req.Input, "toolName")
		if err != nil {
			return nil, err
		}
		if value, ok := req.Input["arguments"]; ok && value != nil {
			record, ok := value.(map[string]any)
			if !ok {
				return nil, contract.Errorf(contract.ErrInvalidInput, "arguments must be an object.")
			}
			arguments = record
		} else {
			arguments = map[string]any{}
		}
	}

	out, err := providers.MCPClient{
		Client:   e.client,
		Endpoint: e.baseURL,
		Headers:  map[string]string{"authorization": "Bearer " + token},
		Label:    "TikTok for Business MCP",
	}.WithSession(ctx, func(session *mcp.ClientSession) (any, error) {
		if req.ActionID == "tiktok_business_mcp.list_tools" {
			result, err := session.ListTools(ctx, &mcp.ListToolsParams{})
			if err != nil {
				return nil, err
			}
			return map[string]any{"tools": tiktokBusinessMCPValue(result.Tools)}, nil
		}
		result, err := session.CallTool(ctx, &mcp.CallToolParams{Name: toolName, Arguments: arguments})
		if err != nil {
			return nil, err
		}
		if result.IsError {
			return nil, providers.MCPToolError("TikTok for Business MCP", toolName, result)
		}
		if result.StructuredContent != nil {
			return map[string]any{"result": result.StructuredContent}, nil
		}
		return map[string]any{"result": tiktokBusinessMCPValue(result)}, nil
	})
	if err != nil {
		return nil, providers.ProviderRedactAll(err, secrets...)
	}

	return out, nil
}

func tiktokBusinessMCPValue(value any) any {
	raw, err := json.Marshal(value)
	if err != nil {
		return value
	}
	var decoded any
	if err := json.Unmarshal(raw, &decoded); err != nil {
		return value
	}
	return decoded
}
