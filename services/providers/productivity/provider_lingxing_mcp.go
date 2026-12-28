package productivity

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

const lingxingMcpEndpoint = "https://openmcp.lingxing.com"

type lingxingMcpCredential struct {
	ServerURL string `json:"serverUrl"`
	McpKey    string `json:"mcpKey"`
}

type lingxingMcpExecutor struct {
	client   *http.Client
	endpoint string
}

func NewLingxingMcpExecutor() *lingxingMcpExecutor {
	return &lingxingMcpExecutor{client: http.DefaultClient, endpoint: lingxingMcpEndpoint}
}

func (e *lingxingMcpExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	var credential lingxingMcpCredential
	if err := readJSONCredential(req.Credentials, &credential, "Lingxing MCP"); err != nil {
		return nil, err
	}
	credential.ServerURL = strings.TrimSpace(credential.ServerURL)
	credential.McpKey = strings.TrimSpace(credential.McpKey)
	if credential.McpKey == "" {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "Lingxing MCP x-mcp-key is required.")
	}
	if err := validateLingxingEndpoint(credential.ServerURL); err != nil {
		return nil, err
	}
	endpoint := e.endpoint
	if endpoint == "" {
		endpoint = credential.ServerURL
	}

	out, err := providers.MCPClient{
		Client:   e.client,
		Endpoint: endpoint,
		Headers:  map[string]string{"x-mcp-key": credential.McpKey},
		Label:    "Lingxing MCP",
	}.WithSession(ctx, func(session *mcp.ClientSession) (any, error) {
		switch req.ActionID {
		case "lingxing_mcp.list_tools":
			result, err := session.ListTools(ctx, &mcp.ListToolsParams{})
			if err != nil {
				return nil, err
			}
			tools := make([]any, 0, len(result.Tools))
			for _, tool := range result.Tools {
				entry := map[string]any{"name": tool.Name, "inputSchema": tool.InputSchema}
				if tool.Description != "" {
					entry["description"] = tool.Description
				}
				tools = append(tools, entry)
			}
			return map[string]any{"tools": tools}, nil
		case "lingxing_mcp.call_tool":
			toolName, err := providers.ProviderInputString(req.Input, "toolName")
			if err != nil {
				return nil, err
			}
			arguments := map[string]any{}
			if raw, ok := req.Input["arguments"]; ok && raw != nil {
				decoded, ok := raw.(map[string]any)
				if !ok {
					return nil, contract.Errorf(contract.ErrInvalidInput, "arguments must be a JSON object.")
				}
				arguments = decoded
			}
			result, err := session.CallTool(ctx, &mcp.CallToolParams{Name: toolName, Arguments: arguments})
			if err != nil {
				return nil, err
			}
			if result.IsError {
				return nil, providers.MCPToolError("Lingxing MCP", toolName, result)
			}
			if result.StructuredContent != nil {
				if err := checkLingxingEnvelope(providers.MCPNormalizeValue(result.StructuredContent)); err != nil {
					return nil, err
				}
				return map[string]any{"result": providers.MCPNormalizeValue(result.StructuredContent)}, nil
			}
			if err := checkLingxingEnvelope(result); err != nil {
				return nil, err
			}
			var text string
			for _, item := range result.Content {
				if content, ok := item.(*mcp.TextContent); ok {
					text = content.Text
					break
				}
			}
			var decoded any
			if text != "" && json.Unmarshal([]byte(text), &decoded) == nil {
				return map[string]any{"result": decoded}, nil
			}
			return map[string]any{"result": result}, nil
		default:
			return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
		}
	})

	return out, providers.ProviderRedactAll(err, credential.McpKey, credential.ServerURL)
}

func checkLingxingEnvelope(primary any) error {
	record, ok := primary.(map[string]any)
	if !ok || record["success"] != false {
		return nil
	}
	code, hasCode := providers.ProviderInteger(record["code"])
	message := providers.ProviderOptionalString(record, "msg")
	if !hasCode || strings.TrimSpace(message) == "" {
		return nil
	}
	if code == 102 && strings.HasPrefix(message, "MCP Key无效或已失效") {
		return contract.Errorf(contract.ErrCredentialInvalid, "%s", message)
	}
	if code == 429 && message == "认证请求过于频繁，请稍后重试" {
		return &contract.RuntimeError{Code: "rate_limited", Status: http.StatusTooManyRequests, Message: message}
	}

	return contract.Errorf(contract.ErrProviderRequest, "Lingxing MCP tool failed (%d): %s", code, message)
}

func readJSONCredential(raw string, target any, label string) error {
	if strings.TrimSpace(raw) == "" {
		return contract.Errorf(contract.ErrCredentialInvalid, "The %s Connection credential is required.", label)
	}
	if err := json.Unmarshal([]byte(raw), target); err != nil {
		return contract.Errorf(contract.ErrCredentialInvalid, "The %s Connection credential must be a JSON object.", label)
	}

	return nil
}

func validateLingxingEndpoint(raw string) error {
	parsed, err := url.Parse(raw)
	if err != nil || parsed.Scheme != "https" || parsed.Hostname() != "openmcp.lingxing.com" ||
		(parsed.Port() != "" && parsed.Port() != "443") || parsed.User != nil {
		return contract.Errorf(contract.ErrCredentialInvalid, "Lingxing MCP Server URL must be https://openmcp.lingxing.com without credentials.")
	}

	return nil
}
