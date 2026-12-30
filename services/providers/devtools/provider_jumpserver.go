package devtools

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"app/services/contract"
	"app/services/providers"
)

const jumpServerDefaultPath = "/sse"

var jumpServerToolNames = map[string]string{
	"jumpserver.assets_assets_list":           "assets_assets_list",
	"jumpserver.assets_nodes_list":            "assets_nodes_list",
	"jumpserver.accounts_accounts_list":       "accounts_accounts_list",
	"jumpserver.users_users_list":             "users_users_list",
	"jumpserver.perms_asset_permissions_list": "perms_asset_permissions_list",
	"jumpserver.terminal_sessions_list":       "terminal_sessions_list",
}

type jumpServerCredential struct {
	Endpoint string `json:"mcpEndpoint"`
	Token    string `json:"token"`
}

type jumpServerExecutor struct {
	client *http.Client
}

func NewJumpServerExecutor() *jumpServerExecutor {
	return &jumpServerExecutor{client: http.DefaultClient}
}

func (e *jumpServerExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	toolName, ok := jumpServerToolNames[req.ActionID]
	if !ok {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	var credential jumpServerCredential
	if err := jumpServerReadCredential(req.Credentials, &credential, "JumpServer"); err != nil {
		return nil, err
	}
	credential.Endpoint = strings.TrimSpace(credential.Endpoint)
	credential.Token = strings.TrimSpace(credential.Token)
	if credential.Token == "" {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "JumpServer token is required.")
	}
	endpoint, err := normalizeJumpServerEndpoint(ctx, credential.Endpoint)
	if err != nil {
		return nil, err
	}
	arguments := make(map[string]any, len(req.Input))
	for key, value := range req.Input {
		arguments[key] = value
	}
	out, err := providers.MCPClient{
		Client:    e.client,
		Endpoint:  endpoint,
		Transport: "sse",
		Headers:   map[string]string{"authorization": "Bearer " + credential.Token, "accept": "application/json, text/event-stream"},
		Label:     "JumpServer MCP",
	}.WithSession(ctx, func(session *mcp.ClientSession) (any, error) {
		result, err := session.CallTool(ctx, &mcp.CallToolParams{Name: toolName, Arguments: arguments})
		if err != nil {
			return nil, err
		}
		if result.IsError {
			return nil, providers.MCPToolError("JumpServer MCP", toolName, result)
		}
		if result.StructuredContent != nil {
			return providers.MCPNormalizeValue(result.StructuredContent), nil
		}
		texts := make([]string, 0, len(result.Content))
		for _, item := range result.Content {
			if text, ok := item.(*mcp.TextContent); ok {
				texts = append(texts, text.Text)
			}
		}
		if len(texts) == 1 {
			var decoded any
			if err := json.Unmarshal([]byte(texts[0]), &decoded); err == nil {
				return providers.MCPNormalizeValue(decoded), nil
			}
		}
		return result, nil
	})

	return out, providers.ProviderRedactError(err, credential.Token)
}

func normalizeJumpServerEndpoint(ctx context.Context, raw string) (string, error) {
	parsed, err := url.Parse(raw)
	if err != nil || (parsed.Scheme != "https" && parsed.Scheme != "http") || parsed.Host == "" {
		return "", contract.Errorf(contract.ErrCredentialInvalid, "mcpEndpoint must be a valid HTTP or HTTPS URL.")
	}
	if parsed.User != nil {
		return "", contract.Errorf(contract.ErrCredentialInvalid, "mcpEndpoint must not include credentials.")
	}
	allowPrivate := providers.AllowPrivateNetworkForContext(ctx)
	if !allowPrivate {
		if err := providers.CheckPublicProviderTarget(parsed.Hostname()); err != nil {
			return "", contract.Errorf(contract.ErrCredentialInvalid, "mcpEndpoint must resolve to a public address.")
		}
		if parsed.Scheme != "https" {
			return "", contract.Errorf(contract.ErrCredentialInvalid, "http mcpEndpoint URLs require private-network access to be enabled.")
		}
	}
	parsed.RawQuery = ""
	parsed.Fragment = ""
	parsed.Path = strings.TrimRight(parsed.Path, "/")
	if parsed.Path == "" {
		parsed.Path = jumpServerDefaultPath
	}

	return parsed.String(), nil
}

func jumpServerReadCredential(raw string, target any, label string) error {
	if strings.TrimSpace(raw) == "" {
		return contract.Errorf(contract.ErrCredentialInvalid, "The %s Connection credential is required.", label)
	}
	if err := json.Unmarshal([]byte(raw), target); err != nil {
		return contract.Errorf(contract.ErrCredentialInvalid, "The %s Connection credential must be a JSON object.", label)
	}

	return nil
}
