package finance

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

const (
	gildataOrigin             = "https://api.gildata.com"
	gildataMaxResponseBytes   = 16 << 20
	gildataMaxToolArguments   = 1_000_000
	gildataMaxErrorMessageLen = 2000
)

var gildataToolEndpoint = map[string]string{
	"tool": "https://api.gildata.com/mcp-servers/aidata-assistant-srv-tool",
	"api":  "https://api.gildata.com/mcp-servers/aidata-assistant-srv-api",
}

var gildataCuratedTool = map[string]string{
	"gildata.query_financial_data":               "FinQuery",
	"gildata.screen_stocks":                      "StockMultipleFactorFilter",
	"gildata.screen_funds":                       "FundMultipleFactorFilter",
	"gildata.get_macro_data":                     "MacroIndustryData",
	"gildata.search_research_reports":            "FinancialResearchReport",
	"gildata.get_stock_overview":                 "FinQuery",
	"gildata.compare_stocks":                     "FinQuery",
	"gildata.get_company_news_and_announcements": "FinQuery",
}

type gildataExecutor struct {
	client *http.Client
	origin string
}

func NewGildataExecutor() *gildataExecutor {
	return &gildataExecutor{client: http.DefaultClient, origin: gildataOrigin}
}

func (e *gildataExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	_, apiKey, err := providers.ResolveAPIKeySecret(req.Credentials, "Gildata Data Map", providers.APIKeyQuery("token"))
	if err != nil {
		return nil, err
	}
	serverType := "tool"
	if v, ok := req.Input["serverType"].(string); ok && (v == "tool" || v == "api") {
		serverType = v
	} else if v, exists := req.Input["serverType"]; exists && v != nil {
		return nil, contract.Errorf(contract.ErrInvalidInput, "serverType must be tool or api.")
	}
	if err := gildataValidateInput(req.ActionID, req.Input); err != nil {
		return nil, err
	}

	runMCP := func(fn func(*mcp.ClientSession) (any, error)) (any, error) {
		endpoint, err := url.Parse(e.endpoint(serverType))
		if err != nil {
			return nil, providers.ProviderStatusError(http.StatusBadGateway, "Gildata Data Map endpoint is invalid.")
		}
		query := endpoint.Query()
		query.Set("token", apiKey)
		endpoint.RawQuery = query.Encode()
		out, err := (providers.MCPClient{
			Client:           e.client,
			Endpoint:         endpoint.String(),
			Label:            "Gildata Data Map",
			MaxResponseBytes: gildataMaxResponseBytes,
		}).WithSession(ctx, fn)
		if err != nil {
			return nil, gildataRedactError(err, apiKey)
		}
		return out, nil
	}

	switch req.ActionID {
	case "gildata.list_tools":
		out, err := runMCP(func(session *mcp.ClientSession) (any, error) {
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
				tools = append(tools, summary)
			}
			return tools, nil
		})
		if err != nil {
			return nil, err
		}
		return map[string]any{"serverType": serverType, "tools": out}, nil
	case "gildata.call_tool":
		toolName, err := providers.ProviderInputString(req.Input, "toolName")
		if err != nil {
			return nil, err
		}
		arguments := map[string]any{}
		if raw, exists := req.Input["arguments"]; exists && raw != nil {
			var ok bool
			arguments, ok = raw.(map[string]any)
			if !ok {
				return nil, contract.Errorf(contract.ErrInvalidInput, "arguments must be a JSON object.")
			}
		}
		if err := gildataCheckArgumentBudget(arguments); err != nil {
			return nil, err
		}
		out, err := runMCP(func(session *mcp.ClientSession) (any, error) {
			return gildataCallTool(ctx, session, strings.TrimSpace(toolName), arguments, apiKey)
		})
		if err != nil {
			return nil, err
		}
		return map[string]any{"result": out}, nil
	default:
		toolName, ok := gildataCuratedTool[req.ActionID]
		if !ok {
			return nil, contract.Errorf(contract.ErrActionNotFound, "Action %q is not supported by gildata.", req.ActionID)
		}
		query := gildataCuratedQuery(req.ActionID, req.Input)
		out, err := runMCP(func(session *mcp.ClientSession) (any, error) {
			return gildataCallTool(ctx, session, toolName, map[string]any{"query": query}, apiKey)
		})
		if err != nil {
			return nil, err
		}
		return map[string]any{"result": out}, nil
	}
}

func (e *gildataExecutor) endpoint(serverType string) string {
	if e.origin != gildataOrigin {
		return e.origin + "/mcp-servers/aidata-assistant-srv-" + serverType
	}
	return gildataToolEndpoint[serverType]
}

func gildataCallTool(ctx context.Context, session *mcp.ClientSession, toolName string, arguments map[string]any, apiKey string) (any, error) {
	result, err := session.CallTool(ctx, &mcp.CallToolParams{Name: toolName, Arguments: arguments})
	if err != nil {
		return nil, gildataRedactError(err, apiKey)
	}
	if result.IsError {
		return nil, gildataRedactError(providers.MCPToolError("Gildata Data Map", toolName, result), apiKey)
	}
	if result.StructuredContent != nil {
		return result.StructuredContent, nil
	}
	text := providers.MCPContentText(result)
	if text == "" {
		return map[string]any{}, nil
	}
	var parsed any
	if err := json.Unmarshal([]byte(text), &parsed); err == nil {
		return parsed, nil
	}
	return map[string]any{"text": text}, nil
}

func gildataValidateInput(action string, input map[string]any) error {
	if action == "gildata.list_tools" || action == "gildata.call_tool" {
		if v, exists := input["serverType"]; exists && v != nil {
			text, ok := v.(string)
			if !ok || (text != "tool" && text != "api") {
				return contract.Errorf(contract.ErrInvalidInput, "serverType must be tool or api.")
			}
		} else if action == "gildata.list_tools" || action == "gildata.call_tool" {
			return contract.Errorf(contract.ErrInvalidInput, "serverType is required.")
		}
	}
	if action == "gildata.call_tool" {
		if _, err := providers.ProviderInputString(input, "toolName"); err != nil {
			return err
		}
	}
	switch action {
	case "gildata.query_financial_data", "gildata.get_macro_data", "gildata.search_research_reports":
		if _, err := providers.ProviderInputString(input, "query"); err != nil {
			return err
		}
	case "gildata.screen_stocks", "gildata.screen_funds":
		if _, err := providers.ProviderInputString(input, "criteria"); err != nil {
			return err
		}
	case "gildata.get_stock_overview", "gildata.get_company_news_and_announcements":
		if _, err := providers.ProviderInputString(input, "security"); err != nil {
			return err
		}
	case "gildata.compare_stocks":
		securities := gildataSecurities(input["securities"])
		if len(securities) == 0 {
			return contract.Errorf(contract.ErrInvalidInput, "securities must contain at least one stock.")
		}
		seen := map[string]bool{}
		for _, item := range securities {
			if seen[item] {
				return contract.Errorf(contract.ErrInvalidInput, "securities must not contain duplicate stocks.")
			}
			seen[item] = true
		}
	}
	start, _ := input["startDate"].(string)
	end, _ := input["endDate"].(string)
	if start != "" && end != "" && start > end {
		return contract.Errorf(contract.ErrInvalidInput, "endDate must be greater than or equal to startDate.")
	}
	if raw, ok := input["arguments"]; ok && raw != nil {
		object, ok := raw.(map[string]any)
		if !ok {
			return contract.Errorf(contract.ErrInvalidInput, "arguments must be a JSON object.")
		}
		if err := gildataCheckArgumentBudget(object); err != nil {
			return err
		}
	}
	return nil
}

func gildataCheckArgumentBudget(arguments map[string]any) error {
	raw, err := json.Marshal(arguments)
	if err != nil {
		return contract.Errorf(contract.ErrInvalidInput, "arguments must be JSON serializable.")
	}
	if len(raw) > gildataMaxToolArguments {
		return contract.Errorf(contract.ErrInvalidInput, "arguments must not exceed 1000000 JSON bytes.")
	}
	return nil
}

func gildataCuratedQuery(action string, input map[string]any) string {
	switch action {
	case "gildata.query_financial_data", "gildata.get_macro_data", "gildata.search_research_reports":
		query, _ := input["query"].(string)
		return strings.TrimSpace(query)
	case "gildata.screen_stocks", "gildata.screen_funds":
		criteria, _ := input["criteria"].(string)
		return strings.TrimSpace(criteria)
	case "gildata.get_stock_overview":
		security, _ := input["security"].(string)
		return gildataAppendFocus("查询"+security+"的个股概览，包含公司基本资料、主营业务、最新行情、最近财务表现、估值、行业对比、机构一致预期，并标明数据日期。", input)
	case "gildata.compare_stocks":
		securities := gildataSecurities(input["securities"])
		return gildataAppendFocus("对比"+strings.Join(securities, "、")+"的公司基本面、营收与利润增长、盈利能力、现金流、估值、行业与市场表现，并标明数据日期。", input)
	case "gildata.get_company_news_and_announcements":
		security, _ := input["security"].(string)
		return gildataAppendFocus("查询"+security+gildataDateRange(input)+"的公司新闻、交易所公告和业绩预告，按时间倒序并标明来源和发布时间。", input)
	}
	return ""
}

func gildataSecurities(value any) []string {
	items, _ := value.([]any)
	out := make([]string, 0, len(items))
	for _, item := range items {
		if text, ok := item.(string); ok && strings.TrimSpace(text) != "" {
			out = append(out, strings.TrimSpace(text))
		}
	}
	return out
}

func gildataAppendFocus(base string, input map[string]any) string {
	focus, _ := input["focus"].(string)
	if strings.TrimSpace(focus) == "" {
		return base
	}
	return base + "重点关注：" + strings.TrimSpace(focus) + "。"
}

func gildataDateRange(input map[string]any) string {
	start, _ := input["startDate"].(string)
	end, _ := input["endDate"].(string)
	switch {
	case start != "" && end != "":
		return "在" + start + "至" + end + "期间"
	case start != "":
		return "自" + start + "以来"
	case end != "":
		return "截至" + end
	default:
		return "最近"
	}
}

func gildataRedactError(err error, apiKey string) error {
	redacted := providers.ProviderRedactKey(err.Error(), apiKey)
	redacted = providers.ProviderRedactKey(redacted, strings.ReplaceAll(url.QueryEscape(apiKey), "+", "%20"))
	if len(redacted) > gildataMaxErrorMessageLen {
		redacted = redacted[:gildataMaxErrorMessageLen]
	}
	return providers.ProviderStatusError(http.StatusBadGateway, redacted)
}
