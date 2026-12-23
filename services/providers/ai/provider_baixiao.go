package ai

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"app/services/contract"
	"app/services/providers"
)

const baixiaoMcpEndpoint = "https://mcp.know-pa.cn/mcp"

const baixiaoMcpTimeout = 60 * time.Second

// baixiaoToolNames maps catalog actions onto the Baixiao MCP tool names.
var baixiaoToolNames = map[string]string{
	"corpus_search":        "baixiao_corpus_search",
	"get_pdf":              "baixiao_get_pdf",
	"external_search":      "baixiao_external_search",
	"citation_graph":       "baixiao_citation_graph",
	"verify_reference":     "baixiao_verify_reference",
	"fetch_metadata":       "baixiao_fetch_metadata",
	"journal_fit":          "baixiao_journal_fit",
	"find_reviewers":       "baixiao_find_reviewers",
	"advanced_search":      "baixiao_advanced_search",
	"verify_references":    "baixiao_verify_references",
	"fetch_metadata_batch": "baixiao_fetch_metadata_batch",
	"my_kb_search":         "baixiao_my_kb_search",
	"list_my_kbs":          "baixiao_list_my_kbs",
	"policy_search":        "baixiao_policy_search",
	"xi_thought_search":    "baixiao_xi_thought_search",
	"hk_grants_search":     "baixiao_hk_grants_search",
	"grants_cfp_search":    "baixiao_grants_cfp_search",
	"grants_award_search":  "baixiao_grants_award_search",
}

// baixiaoExecutor implements the Baixiao MCP tool actions.
type baixiaoExecutor struct {
	client   *http.Client
	endpoint string
}

func NewBaixiaoExecutor() *baixiaoExecutor {
	return &baixiaoExecutor{client: http.DefaultClient, endpoint: baixiaoMcpEndpoint}
}

func (e *baixiaoExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, err := providers.ResolveAPIKey(req.Credentials, "Baixiao MCP", providers.APIKeyHeader("Authorization", "Bearer "))
	if err != nil {
		return nil, err
	}

	name := strings.TrimPrefix(req.ActionID, "baixiao.")
	if name == req.ActionID {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	switch name {
	case "list_tools":
		return e.withSession(ctx, auth, func(session *mcp.ClientSession) (any, error) {
			return baixiaoListTools(ctx, session)
		})
	case "call_tool":
		toolName, err := providers.ProviderInputString(req.Input, "toolName")
		if err != nil {
			return nil, err
		}
		arguments, err := baixiaoArguments(req.Input)
		if err != nil {
			return nil, err
		}

		return e.withSession(ctx, auth, func(session *mcp.ClientSession) (any, error) {
			return baixiaoCallTool(ctx, session, toolName, arguments)
		})
	}

	toolName, ok := baixiaoToolNames[name]
	if !ok {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	arguments := req.Input
	if arguments == nil {
		arguments = map[string]any{}
	}

	return e.withSession(ctx, auth, func(session *mcp.ClientSession) (any, error) {
		return baixiaoCallTool(ctx, session, toolName, arguments)
	})
}

func (e *baixiaoExecutor) withSession(
	ctx context.Context,
	auth providers.APIKeyAuth,
	run func(*mcp.ClientSession) (any, error),
) (any, error) {
	return providers.MCPClient{
		Client:   e.client,
		Endpoint: e.endpoint,
		Headers:  map[string]string{auth.HeaderName: auth.HeaderValue},
		Label:    "Baixiao MCP",
		Timeout:  baixiaoMcpTimeout,
	}.WithSession(ctx, run)
}

func baixiaoArguments(input map[string]any) (map[string]any, error) {
	arguments := map[string]any{}
	if value, exists := input["arguments"]; exists && value != nil {
		record, ok := value.(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrInvalidInput, "arguments must be a JSON object.")
		}
		arguments = record
	}

	return arguments, nil
}

func baixiaoListTools(ctx context.Context, session *mcp.ClientSession) (any, error) {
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
		if tool.Annotations != nil {
			summary["annotations"] = tool.Annotations
		}
		tools = append(tools, summary)
	}

	return map[string]any{"tools": tools}, nil
}

func baixiaoCallTool(ctx context.Context, session *mcp.ClientSession, toolName string, arguments map[string]any) (any, error) {
	result, err := session.CallTool(ctx, &mcp.CallToolParams{Name: toolName, Arguments: arguments})
	if err != nil {
		return nil, err
	}
	if result.IsError {
		message := providers.MCPContentText(result)
		if strings.HasPrefix(message, "MCP error -32601:") || strings.HasPrefix(message, "MCP error -32602:") {
			return nil, contract.Errorf(contract.ErrInvalidInput, "Baixiao MCP tool %s rejected the input: %s", toolName, message)
		}

		return nil, providers.MCPToolError("Baixiao MCP", toolName, result)
	}
	if code, message := baixiaoResultError(result); code != "" {
		status := http.StatusBadGateway
		if code == "unauthorized" {
			status = http.StatusUnauthorized
		}
		if message == "" {
			message = "Baixiao MCP returned " + code
		}

		return nil, providers.ProviderStatusError(status, message)
	}
	if result.StructuredContent != nil {
		return map[string]any{"result": result.StructuredContent}, nil
	}

	return map[string]any{"result": result}, nil
}

// baixiaoResultError reads the tool's structured content or JSON text content
// for an {"error": ...} payload, matching how Baixiao reports tool failures.
func baixiaoResultError(result *mcp.CallToolResult) (string, string) {
	candidates := make([]any, 0, 1+len(result.Content))
	if result.StructuredContent != nil {
		candidates = append(candidates, result.StructuredContent)
	}
	for _, content := range result.Content {
		text, ok := content.(*mcp.TextContent)
		if !ok {
			continue
		}
		var decoded any
		if err := json.Unmarshal([]byte(text.Text), &decoded); err == nil {
			candidates = append(candidates, decoded)
		}
	}
	for _, candidate := range candidates {
		record, ok := candidate.(map[string]any)
		if !ok {
			continue
		}
		code, _ := record["error"].(string)
		if strings.TrimSpace(code) == "" {
			continue
		}
		message, _ := record["message"].(string)

		return strings.TrimSpace(code), strings.TrimSpace(message)
	}

	return "", ""
}

// baixiaoProxy forwards caller requests to the Baixiao MCP endpoint with the
// stored bearer key.
type baixiaoProxy struct {
	forward *providers.HTTPProxyExecutor
	origin  string
}

func NewBaixiaoProxy() *baixiaoProxy {
	return &baixiaoProxy{
		forward: &providers.HTTPProxyExecutor{
			MaxResponseBytes: contract.DefaultProxyMaxResponseBytes,
			Authorize:        func(apiKey string) (string, string) { return "Authorization", "Bearer " + apiKey },
			Headers: func(string) map[string]string {
				return map[string]string{
					"accept":       "application/json, text/event-stream",
					"content-type": "application/json",
				}
			},
		},
		origin: strings.TrimSuffix(baixiaoMcpEndpoint, "/mcp"),
	}
}

func (p *baixiaoProxy) Proxy(ctx context.Context, req contract.ProxyRequest) (*contract.ProxyResponse, error) {
	if strings.TrimSuffix(req.Path, "/") != "/mcp" || len(req.Query) > 0 {
		return nil, contract.Errorf(contract.ErrInvalidInput, "Baixiao proxy only supports the official /mcp endpoint without query parameters")
	}
	auth, _, err := providers.ResolveAPIKeySecret(req.Credentials, "Baixiao MCP", providers.APIKeyHeader("Authorization", "Bearer "))
	if err != nil {
		return nil, err
	}
	forwarded, err := json.Marshal(map[string]string{"baseUrl": p.origin, "apiKey": auth.HeaderValue})
	if err != nil {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The Baixiao MCP Connection credential is invalid.")
	}
	req.Credentials = string(forwarded)

	return p.forward.Proxy(ctx, req)
}
