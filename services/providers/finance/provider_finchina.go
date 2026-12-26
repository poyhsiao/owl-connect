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

const finchinaDefaultEndpoint = "https://mcp.finchina.com/finchina-data-mcp-server/mcp"

type finchinaExecutor struct {
	client   *http.Client
	endpoint string
}

func NewFinchinaExecutor() *finchinaExecutor {
	return &finchinaExecutor{client: http.DefaultClient, endpoint: finchinaDefaultEndpoint}
}

func (e *finchinaExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "FinChina", providers.APIKeyHeader("x-api-key", ""))
	if err != nil {
		return nil, err
	}

	action := strings.TrimPrefix(req.ActionID, "finchina.")
	toolName, arguments, err := finchinaBuildToolCall(action, req.ActionID, req.Input)
	if err != nil {
		return nil, err
	}

	client := providers.MCPClient{
		Client:   e.client,
		Endpoint: e.endpoint,
		Headers:  map[string]string{auth.HeaderName: auth.HeaderValue},
		Label:    "FinChina",
	}
	out, err := client.WithSession(ctx, func(session *mcp.ClientSession) (any, error) {
		if action == "list_tools" {
			response, err := session.ListTools(ctx, &mcp.ListToolsParams{})
			if err != nil {
				return nil, err
			}
			tools := make([]any, 0, len(response.Tools))
			for _, tool := range response.Tools {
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

		result, err := session.CallTool(ctx, &mcp.CallToolParams{Name: toolName, Arguments: arguments})
		if err != nil {
			return nil, err
		}
		if result.IsError {
			message := finchinaToolText(result)
			if message == "" {
				message = "FinChina tool failed."
			}
			return nil, providers.ProviderStatusError(http.StatusBadGateway, message)
		}

		decoded, err := finchinaDecodeResult(result)
		if err != nil {
			return nil, err
		}
		if action == "execute_tool" || action == "get_company_basic_info" || action == "get_company_financial_metrics" {
			if err := finchinaBusinessError(decoded); err != nil {
				return nil, err
			}
			envelope, ok := decoded.(map[string]any)
			if !ok {
				return nil, contract.Errorf(contract.ErrProviderRequest, "FinChina query result is not an object.")
			}
			if _, hasData := envelope["data"]; !hasData {
				return nil, contract.Errorf(contract.ErrProviderRequest, "FinChina query result is missing data.")
			}

			return envelope, nil
		}

		return map[string]any{"result": decoded}, nil
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}

	return out, nil
}

func finchinaBuildToolCall(action, actionID string, input map[string]any) (string, map[string]any, error) {
	switch action {
	case "list_tools":
		return "", nil, nil
	case "discover_tools":
		toolName, err := providers.ProviderInputString(input, "toolName")
		if err != nil {
			return "", nil, err
		}
		if !strings.HasPrefix(toolName, "query_") && !strings.HasPrefix(toolName, "screen_") {
			return "", nil, contract.Errorf(contract.ErrInvalidInput, "toolName must be a query_* or screen_* navigation tool.")
		}
		return toolName, map[string]any{}, nil
	case "get_metadata":
		arguments := map[string]any{}
		if raw, ok := input["arguments"].(map[string]any); ok {
			arguments = raw
		}
		return "caihui_mcp_metadata", arguments, nil
	case "execute_tool":
		toolName, err := providers.ProviderInputString(input, "toolName")
		if err != nil {
			return "", nil, err
		}
		arguments := map[string]any{}
		if raw, ok := input["arguments"].(map[string]any); ok {
			arguments = raw
		}
		return "execute_tool", map[string]any{"tool_name": toolName, "arguments": arguments}, nil
	case "get_company_basic_info", "get_company_financial_metrics":
		query := map[string]any{}
		if raw, ok := input["additionalArguments"].(map[string]any); ok {
			for key, value := range raw {
				query[key] = value
			}
		}
		for source, target := range map[string]string{
			"companies": "target_company", "indicators": "indicator_name", "date": "date",
		} {
			if value, ok := input[source]; ok && value != nil {
				if _, exists := query[target]; exists {
					return "", nil, contract.Errorf(contract.ErrInvalidInput, "additionalArguments must not repeat %s.", target)
				}
				query[target] = value
			}
		}
		if sort, ok := input["sort"].([]any); ok {
			if _, exists := query["sort_list"]; exists {
				return "", nil, contract.Errorf(contract.ErrInvalidInput, "additionalArguments must not repeat sort_list.")
			}
			rules := make([]any, 0, len(sort))
			for _, item := range sort {
				rule, ok := item.(map[string]any)
				if !ok {
					return "", nil, contract.Errorf(contract.ErrInvalidInput, "sort items must be objects.")
				}
				field, err := providers.ProviderInputString(rule, "field")
				if err != nil {
					return "", nil, err
				}
				order, ok := rule["order"].(string)
				if !ok || (order != "asc" && order != "desc") {
					return "", nil, contract.Errorf(contract.ErrInvalidInput, "sort.order must be asc or desc.")
				}
				rules = append(rules, map[string]any{"sort_by": field, "order": order})
			}
			query["sort_list"] = rules
		}
		return "execute_tool", map[string]any{"tool_name": action, "arguments": query}, nil
	default:
		return "", nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", actionID)
	}
}

func finchinaBusinessError(decoded any) error {
	record, ok := decoded.(map[string]any)
	if !ok {
		return nil
	}
	status, ok := record["status"].(map[string]any)
	if !ok {
		return nil
	}
	code, ok, err := providers.ProviderOptionalNumber(status, "code")
	if err != nil || !ok || code < 100 {
		return nil
	}
	message := ""
	if errRecord, ok := status["error"].(map[string]any); ok {
		message, _ = errRecord["message"].(string)
	}
	if message == "" {
		message, _ = status["error"].(string)
	}
	if message == "" {
		message, _ = status["message"].(string)
	}
	if message == "" {
		message = "FinChina query failed."
	}
	if code == 100 || code == 300 || code == 400 {
		return contract.Errorf(contract.ErrInvalidInput, "%s", message)
	}
	if code == 200 {
		return &contract.RuntimeError{Code: "provider_error", Status: http.StatusForbidden, Message: message}
	}

	return &contract.RuntimeError{Code: "provider_error", Status: http.StatusBadGateway, Message: message}
}

func finchinaDecodeResult(result *mcp.CallToolResult) (any, error) {
	if result.StructuredContent != nil {
		return result.StructuredContent, nil
	}
	if len(result.Content) > 0 {
		if text, ok := result.Content[0].(*mcp.TextContent); ok {
			var payload any
			if err := json.Unmarshal([]byte(text.Text), &payload); err == nil {
				if record, ok := payload.(map[string]any); ok {
					return record, nil
				}
			}
			return text.Text, nil
		}
	}

	return map[string]any{}, nil
}

func finchinaToolText(result *mcp.CallToolResult) string {
	if len(result.Content) > 0 {
		if text, ok := result.Content[0].(*mcp.TextContent); ok {
			return text.Text
		}
	}

	return ""
}
