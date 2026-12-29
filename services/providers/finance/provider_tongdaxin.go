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
	tongdaxinEndpoint        = "https://txmcp.tdx.com.cn:3001/txmcp"
	tongdaxinMaxArgsBytes    = 64 * 1024
	tongdaxinInsufficientMsg = "MCP error -32603: Your usage quota has been reached"
)

var tongdaxinReadOnlyTools = map[string]bool{
	"tdx_lookup_stock": true, "tdx_quotes": true, "tdx_kline": true,
	"tdx_indicator_select": true, "tdx_screener": true, "tdx_api_data": true,
	"wenda_news_query": true, "wenda_notice_query": true,
	"wenda_report_query": true, "wenda_macro_query": true,
}

type tongdaxinExecutor struct {
	client   *http.Client
	endpoint string
}

func NewTongdaxinExecutor() *tongdaxinExecutor {
	return &tongdaxinExecutor{client: http.DefaultClient, endpoint: tongdaxinEndpoint}
}

func (e *tongdaxinExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	secret, err := providers.ParseAPIKeyCredential(req.Credentials, "Tongdaxin")
	if err != nil {
		return nil, err
	}
	input := req.Input
	if input == nil {
		input = map[string]any{}
	}

	action := strings.TrimPrefix(req.ActionID, "tongdaxin.")
	toolName := ""
	arguments := map[string]any{}
	named := false
	switch action {
	case "list_tools":
	case "call_tool":
		toolName, err = providers.ProviderInputString(input, "toolName")
		if err != nil {
			return nil, err
		}
		if raw, ok := input["arguments"]; ok && raw != nil {
			record, ok := raw.(map[string]any)
			if !ok {
				return nil, contract.Errorf(contract.ErrInvalidInput, "arguments must be a JSON object.")
			}
			arguments = record
		}
	default:
		toolName, arguments, err = tongdaxinNamedToolCall(action, input)
		if err != nil {
			return nil, err
		}
		named = true
	}
	if err := tongdaxinCheckArgsSize(arguments); err != nil {
		return nil, err
	}

	client := &http.Client{Transport: tongdaxinNoRedirect{base: e.client.Transport}}
	out, err := providers.MCPClient{
		Client:   client,
		Endpoint: e.endpoint,
		Headers: map[string]string{
			"Authorization": "Bearer " + secret,
			"accept":        "application/json, text/event-stream",
			"user-agent":    providers.ProviderUserAgent,
		},
		Label:            "Tongdaxin",
		MaxResponseBytes: 10 << 20,
	}.WithSession(ctx, func(session *mcp.ClientSession) (any, error) {
		if !named && action == "list_tools" {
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

		if named {
			tools, err := session.ListTools(ctx, nil)
			if err != nil {
				return nil, err
			}
			var found *mcp.Tool
			for _, tool := range tools.Tools {
				if tool.Name == toolName {
					found = tool
					break
				}
			}
			if found == nil && toolName != "wenda_macro_query" {
				return nil, contract.Errorf(contract.ErrProviderRequest, "Tongdaxin action %s is unavailable because this connection does not expose %s", req.ActionID, toolName)
			}
			if found != nil && (!tongdaxinReadOnlyTools[found.Name] ||
				found.Annotations == nil || !found.Annotations.ReadOnlyHint ||
				(found.Annotations.DestructiveHint != nil && *found.Annotations.DestructiveHint)) {
				return nil, contract.Errorf(contract.ErrPolicyDenied, "Tongdaxin MCP does not currently affirm %s as a non-destructive read-only tool", found.Name)
			}
		}

		result, err := session.CallTool(ctx, &mcp.CallToolParams{Name: toolName, Arguments: arguments})
		if err != nil {
			return nil, err
		}
		if result.IsError {
			if strings.Contains(providers.MCPContentText(result), tongdaxinInsufficientMsg) {
				return nil, contract.Errorf(contract.ErrProviderRequest, "Tongdaxin AI points are insufficient. Recharge the account before retrying.")
			}
			return nil, providers.MCPToolError("Tongdaxin MCP", toolName, result)
		}
		if !named {
			if result.StructuredContent != nil {
				return map[string]any{"result": result.StructuredContent}, nil
			}
			return map[string]any{"result": result}, nil
		}
		normalized, err := tongdaxinNormalizeOutput(action, result)
		if err != nil {
			return nil, err
		}
		return normalized, nil
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	return out, nil
}

type tongdaxinNoRedirect struct{ base http.RoundTripper }

func (t tongdaxinNoRedirect) RoundTrip(request *http.Request) (*http.Response, error) {
	transport := t.base
	if transport == nil {
		transport = http.DefaultTransport
	}
	response, err := transport.RoundTrip(request)
	if err != nil {
		return nil, err
	}
	if response.StatusCode >= http.StatusMultipleChoices && response.StatusCode < http.StatusBadRequest {
		_ = response.Body.Close()
		return nil, contract.Errorf(contract.ErrProviderRequest, "Tongdaxin MCP returned an unexpected redirect.")
	}
	return response, nil
}

func tongdaxinCheckArgsSize(arguments map[string]any) error {
	raw, err := json.Marshal(arguments)
	if err != nil || len(raw) > tongdaxinMaxArgsBytes {
		return contract.Errorf(contract.ErrInvalidInput, "arguments must not exceed 65536 JSON bytes.")
	}
	return nil
}

func tongdaxinResultObject(result *mcp.CallToolResult) (map[string]any, error) {
	var parsed any
	switch {
	case result.StructuredContent != nil:
		parsed = result.StructuredContent
	default:
		text := providers.MCPContentText(result)
		if text == "" {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Tongdaxin named action result is missing.")
		}
		if err := json.Unmarshal([]byte(text), &parsed); err != nil {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Tongdaxin named action result must be a JSON object.")
		}
	}
	record, ok := parsed.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Tongdaxin named action result must be an object.")
	}
	if record["ok"] == false {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Tongdaxin returned an unsuccessful tool result")
	}
	if response, ok := record["response"].(map[string]any); ok && response["ok"] == false {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Tongdaxin returned an unsuccessful tool result")
	}
	return record, nil
}

func tongdaxinNormalizeOutput(action string, result *mcp.CallToolResult) (any, error) {
	record, err := tongdaxinResultObject(result)
	if err != nil {
		return nil, err
	}
	switch action {
	case "lookup_security":
		items, err := tongdaxinObjectArray(record["data"], "Tongdaxin lookup data")
		if err != nil {
			return nil, err
		}
		matches := make([]any, 0, len(items))
		for _, entry := range items {
			match, ok := entry.(map[string]any)
			if !ok {
				return nil, contract.Errorf(contract.ErrProviderRequest, "Tongdaxin lookup data must contain objects")
			}
			code, ok := match["code"].(string)
			if !ok || code == "" {
				return nil, contract.Errorf(contract.ErrProviderRequest, "Tongdaxin lookup code must be a string")
			}
			if match["setcode"] == nil {
				return nil, contract.Errorf(contract.ErrProviderRequest, "Tongdaxin lookup setcode is required")
			}
			copyMatch := map[string]any{}
			for k, v := range match {
				copyMatch[k] = v
			}
			copyMatch["code"] = code
			copyMatch["marketCode"] = providers.ProviderQueryString(match["setcode"])
			matches = append(matches, copyMatch)
		}
		return map[string]any{"matches": matches, "result": record}, nil
	case "get_quotes":
		for _, key := range []string{"BaseInfo", "HQInfo", "ExtInfo"} {
			if _, ok := record[key].(map[string]any); !ok {
				return nil, contract.Errorf(contract.ErrProviderRequest, "Tongdaxin quote %s must be an object", key)
			}
		}
		orderBook := []any{}
		if record["BspInfo"] != nil {
			items, err := tongdaxinObjectArray(record["BspInfo"], "Tongdaxin quote BspInfo")
			if err != nil {
				return nil, err
			}
			orderBook = items
		}
		out := map[string]any{
			"baseInformation":         record["BaseInfo"],
			"quote":                   record["HQInfo"],
			"extendedInformation":     record["ExtInfo"],
			"orderBook":               orderBook,
			"professionalInformation": map[string]any{},
			"financialInformation":    map[string]any{},
			"statistics":              map[string]any{},
			"result":                  record,
		}
		for key, target := range map[string]string{"ProInfo": "professionalInformation", "CwInfo": "financialInformation", "StatInfo": "statistics"} {
			if record[key] != nil {
				obj, ok := record[key].(map[string]any)
				if !ok {
					return nil, contract.Errorf(contract.ErrProviderRequest, "Tongdaxin quote %s must be an object", key)
				}
				out[target] = obj
			}
		}
		return out, nil
	case "get_kline":
		period := record["Period"]
		if period == nil {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Tongdaxin K-line Period is required")
		}
		code, ok := record["Code"].(string)
		if !ok || code == "" {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Tongdaxin K-line Code must be a string")
		}
		rows, err := tongdaxinObjectArray(record["Rows"], "Tongdaxin K-line Rows")
		if err != nil {
			return nil, err
		}
		stats, ok := record["Stats"].(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Tongdaxin K-line Stats must be an object")
		}
		return map[string]any{"code": code, "period": period, "rows": rows, "statistics": stats, "result": record}, nil
	case "query_indicators":
		items, ok := record["data"].([]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Tongdaxin indicator data must be an array")
		}
		return map[string]any{"data": items, "result": record}, nil
	case "screen_stocks", "screen_hk_stocks", "screen_funds", "screen_indices", "screen_fund_managers":
		meta, ok := record["meta"].(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Tongdaxin screening meta must be an object")
		}
		headers, err := tongdaxinStringArray(record["headers"], "Tongdaxin screening headers")
		if err != nil {
			return nil, err
		}
		data, err := tongdaxinObjectArray(record["data"], "Tongdaxin screening data")
		if err != nil {
			return nil, err
		}
		summary, _ := record["summary"].(string)
		return map[string]any{"summary": summary, "metadata": meta, "headers": headers, "data": data, "result": record}, nil
	case "search_news", "search_announcements", "search_reports", "query_macro_data":
		if _, exists := record["data"]; !exists {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Tongdaxin search data is required")
		}
		query, _ := record["query"].(string)
		okFlag := any(nil)
		if value, exists := record["ok"].(bool); exists {
			okFlag = value
		}
		return map[string]any{"ok": okFlag, "query": query, "data": record["data"], "result": record}, nil
	default:
		response, ok := record["response"].(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Tongdaxin F10 response must be an object")
		}
		return response["transformed"], nil
	}
}

func tongdaxinObjectArray(value any, label string) ([]any, error) {
	items, ok := value.([]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "%s must be an array", label)
	}
	for _, item := range items {
		if _, ok := item.(map[string]any); !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "%s must contain objects", label)
		}
	}
	return items, nil
}

func tongdaxinStringArray(value any, label string) ([]any, error) {
	items, ok := value.([]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "%s must be an array", label)
	}
	for _, item := range items {
		if _, ok := item.(string); !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "%s must contain strings", label)
		}
	}
	return items, nil
}
