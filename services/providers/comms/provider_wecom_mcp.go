package comms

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

const wecomMCPHost = "qyapi.weixin.qq.com"

type wecomMCPCredential struct {
	MCPURL string `json:"mcpUrl"`
}

type wecomMCPExecutor struct {
	client       *http.Client
	testEndpoint bool
}

func NewWeComMCPExecutor() *wecomMCPExecutor {
	return &wecomMCPExecutor{client: http.DefaultClient}
}

func (e *wecomMCPExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	switch req.ActionID {
	case "wecom_mcp.list_tools", "wecom_mcp.call_tool":
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	var credential wecomMCPCredential
	if strings.TrimSpace(req.Credentials) == "" {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The WeCom MCP Connection credential is required.")
	}
	if err := json.Unmarshal([]byte(req.Credentials), &credential); err != nil {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The WeCom MCP Connection credential must be a JSON object.")
	}
	endpoint, err := wecomMCPEndpoint(credential.MCPURL, e.testEndpoint)
	if err != nil {
		return nil, err
	}

	var toolName string
	var arguments map[string]any
	if req.ActionID == "wecom_mcp.call_tool" {
		toolName, err = providers.ProviderInputString(req.Input, "toolName")
		if err != nil {
			return nil, err
		}
		if value, exists := req.Input["arguments"]; exists && value != nil {
			record, ok := value.(map[string]any)
			if !ok {
				return nil, contract.Errorf(contract.ErrInvalidInput, "arguments must be a JSON object.")
			}
			arguments = record
		} else {
			arguments = map[string]any{}
		}
	}

	client := providers.MCPClient{Client: e.client, Endpoint: endpoint, Label: "WeCom MCP"}
	out, err := client.WithSession(ctx, func(session *mcp.ClientSession) (any, error) {
		if req.ActionID == "wecom_mcp.list_tools" {
			result, err := session.ListTools(ctx, &mcp.ListToolsParams{})
			if err != nil {
				return nil, err
			}
			tools := make([]map[string]any, 0, len(result.Tools))
			for _, tool := range result.Tools {
				summary := map[string]any{
					"name":        tool.Name,
					"description": tool.Description,
					"inputSchema": tool.InputSchema,
				}
				if tool.Annotations != nil {
					annotation := map[string]any{}
					if tool.Annotations.Title != "" {
						annotation["title"] = tool.Annotations.Title
					}
					if tool.Annotations.ReadOnlyHint {
						annotation["readOnlyHint"] = true
					}
					if tool.Annotations.DestructiveHint != nil {
						annotation["destructiveHint"] = *tool.Annotations.DestructiveHint
					}
					if tool.Annotations.IdempotentHint {
						annotation["idempotentHint"] = true
					}
					if tool.Annotations.OpenWorldHint != nil {
						annotation["openWorldHint"] = *tool.Annotations.OpenWorldHint
					}
					summary["annotations"] = annotation
				}
				tools = append(tools, summary)
			}
			return map[string]any{"tools": tools}, nil
		}

		result, err := session.CallTool(ctx, &mcp.CallToolParams{Name: toolName, Arguments: arguments})
		if err != nil {
			return nil, err
		}
		if result.IsError {
			return nil, providers.MCPToolError("WeCom MCP", toolName, result)
		}
		if result.StructuredContent != nil {
			return map[string]any{"result": result.StructuredContent}, nil
		}
		return map[string]any{"result": result}, nil
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, credential.MCPURL)
	}

	return out, nil
}

func wecomMCPEndpoint(raw string, allowTest bool) (string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "", contract.Errorf(contract.ErrCredentialInvalid, "WeCom MCP Server URL is required.")
	}
	parsed, err := url.Parse(trimmed)
	if err != nil || parsed.Scheme == "" || parsed.Host == "" {
		return "", contract.Errorf(contract.ErrCredentialInvalid, "WeCom MCP Server URL must be a valid URL.")
	}
	if parsed.User != nil {
		return "", contract.Errorf(contract.ErrCredentialInvalid, "WeCom MCP Server URL must not include username or password.")
	}
	if !allowTest && (parsed.Scheme != "https" || parsed.Hostname() != wecomMCPHost || (parsed.Port() != "" && parsed.Port() != "443")) {
		return "", contract.Errorf(contract.ErrCredentialInvalid, "WeCom MCP Server URL must use https://%s", wecomMCPHost)
	}
	parsed.Fragment = ""
	return parsed.String(), nil
}
