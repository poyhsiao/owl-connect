package finance

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"app/services/contract"
	"app/services/providers"
)

const (
	aifinmarketOrigin                = "https://mcp.wind.com.cn"
	aifinmarketActionTimeout         = 28 * time.Second
	aifinmarketMaxResponseBytes      = 16 << 20
	aifinmarketMaxToolPages          = 100
	aifinmarketMaxTools              = 10_000
	aifinmarketMaxToolArgumentsBytes = 1_000_000
	aifinmarketMaxErrorMessageLength = 2_000
	aifinmarketDefaultKlinePeriod    = "1d"
	aifinmarketStockDataServer       = "stock_data"
	aifinmarketFundDataServer        = "fund_data"
	aifinmarketIndexDataServer       = "index_data"
	aifinmarketBondDataServer        = "bond_data"
	aifinmarketFinancialDocsServer   = "financial_docs"
	aifinmarketEconomicDataServer    = "economic_data"
	aifinmarketAnalyticsDataServer   = "analytics_data"
	aifinmarketListToolsAction       = "list_tools"
	aifinmarketCallToolAction        = "call_tool"
	aifinmarketEDBAction             = "natural_language_get_edb_data"
	aifinmarketLabel                 = "Wind AIFin Market"
	aifinmarketKlineActionSuffix     = "_kline"
)

var aifinmarketServerTypes = []string{
	aifinmarketStockDataServer,
	aifinmarketFundDataServer,
	aifinmarketIndexDataServer,
	aifinmarketBondDataServer,
	aifinmarketFinancialDocsServer,
	aifinmarketEconomicDataServer,
	aifinmarketAnalyticsDataServer,
}

var aifinmarketServerTypeByAction = map[string]string{
	"get_stock_price_indicators": aifinmarketStockDataServer,
	"get_stock_kline":            aifinmarketStockDataServer,
	"search_stocks":              aifinmarketStockDataServer,
	"get_stock_fundamentals":     aifinmarketStockDataServer,
	"get_fund_price_indicators":  aifinmarketFundDataServer,
	"get_fund_kline":             aifinmarketFundDataServer,
	"search_funds":               aifinmarketFundDataServer,
	"get_fund_performance":       aifinmarketFundDataServer,
	"get_index_price_indicators": aifinmarketIndexDataServer,
	"get_index_kline":            aifinmarketIndexDataServer,
	"get_company_announcements":  aifinmarketFinancialDocsServer,
	"get_financial_news":         aifinmarketFinancialDocsServer,
	aifinmarketEDBAction:         aifinmarketEconomicDataServer,
}

var aifinmarketKlinePeriods = map[string]string{
	"1min": "1", "5min": "3", "10min": "4", "15min": "5", "30min": "6", "60min": "7",
	"120min": "8", "240min": "9", "1d": "10", "1w": "11", "1mo": "12", "1y": "13",
	"1q": "14", "6mo": "15",
}

var (
	aifinmarketHKCodePattern      = regexp.MustCompile(`^0\d{4}\.HK$`)
	aifinmarketShortHKPattern     = regexp.MustCompile(`^\d{4}\.HK$`)
	aifinmarketMainlandPattern    = regexp.MustCompile(`^\d{6}\.(SH|SZ|BJ|OF)$`)
	aifinmarketForeignCodePattern = regexp.MustCompile(`^[A-Z]{1,5}\.(O|N|A|HK|SH|SZ|BJ)$`)
	aifinmarketBearerPattern      = regexp.MustCompile(`(?i)\bBearer\s+[^\s,;"']+`)
	aifinmarketWindKeyPattern     = regexp.MustCompile(`(?i)\bWIND_API_KEY\s*[:=]\s*[^\s,;"']+`)
)

// aifinmarketExecutor implements the Wind AIFin Market MCP tool actions and
// the Wind proxy.
type aifinmarketExecutor struct {
	client *http.Client
	origin string
}

func NewAifinmarketExecutor() *aifinmarketExecutor {
	return &aifinmarketExecutor{client: http.DefaultClient, origin: aifinmarketOrigin}
}

func (e *aifinmarketExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, apiKey, err := providers.ResolveAPIKeySecret(req.Credentials, aifinmarketLabel, providers.APIKeyHeader("Authorization", "Bearer "))
	if err != nil {
		return nil, err
	}

	actionName := strings.TrimPrefix(req.ActionID, "aifinmarket.")
	switch {
	case actionName == aifinmarketListToolsAction:
		serverType, err := aifinmarketReadServerType(req.Input["serverType"])
		if err != nil {
			return nil, err
		}

		return e.listTools(ctx, auth, apiKey, serverType)
	case actionName == aifinmarketCallToolAction:
		return e.callTool(ctx, auth, apiKey, actionName, req.Input)
	default:
		if _, ok := aifinmarketServerTypeByAction[actionName]; !ok {
			return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
		}

		return e.callTool(ctx, auth, apiKey, actionName, req.Input)
	}
}

func (e *aifinmarketExecutor) endpoint(serverType string) string {
	return e.origin + "/vserver_" + serverType + "/mcp/"
}

func (e *aifinmarketExecutor) session(serverType string, auth providers.APIKeyAuth, timeout time.Duration) providers.MCPClient {
	return providers.MCPClient{
		Client:           e.client,
		Endpoint:         e.endpoint(serverType),
		Headers:          map[string]string{auth.HeaderName: auth.HeaderValue},
		Label:            aifinmarketLabel,
		Timeout:          timeout,
		MaxResponseBytes: aifinmarketMaxResponseBytes,
	}
}

func (e *aifinmarketExecutor) listTools(ctx context.Context, auth providers.APIKeyAuth, apiKey, serverType string) (any, error) {
	tools, err := e.listToolsForServer(ctx, auth, apiKey, serverType, aifinmarketActionTimeout)
	if err != nil {
		return nil, err
	}

	return map[string]any{"serverType": serverType, "tools": tools}, nil
}

func (e *aifinmarketExecutor) listToolsForServer(ctx context.Context, auth providers.APIKeyAuth, apiKey, serverType string, timeout time.Duration) ([]any, error) {
	out, err := aifinmarketRunRequest(apiKey, func() (any, error) {
		return e.session(serverType, auth, timeout).WithSession(ctx, func(session *mcp.ClientSession) (any, error) {
			return aifinmarketListToolPages(ctx, session)
		})
	})
	if err != nil {
		return nil, err
	}
	tools, _ := out.([]any)

	return tools, nil
}

func aifinmarketListToolPages(ctx context.Context, session *mcp.ClientSession) (any, error) {
	output := make([]any, 0)
	seenCursors := map[string]bool{}
	totalBytes := 0
	cursor := ""
	for range aifinmarketMaxToolPages {
		params := &mcp.ListToolsParams{}
		if cursor != "" {
			params.Cursor = cursor
		}
		response, err := session.ListTools(ctx, params)
		if err != nil {
			return nil, err
		}
		encoded, _ := json.Marshal(response.Tools)
		totalBytes += len(encoded)
		if totalBytes > aifinmarketMaxResponseBytes {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Wind AIFin Market tool listing exceeds %d bytes", aifinmarketMaxResponseBytes)
		}
		for _, tool := range response.Tools {
			summary := map[string]any{"name": tool.Name, "inputSchema": tool.InputSchema}
			if tool.Description != "" {
				summary["description"] = tool.Description
			}
			if tool.Annotations != nil {
				summary["annotations"] = tool.Annotations
			}
			output = append(output, summary)
		}
		if len(output) > aifinmarketMaxTools {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Wind AIFin Market exposed more than %d tools", aifinmarketMaxTools)
		}
		cursor = response.NextCursor
		if cursor == "" {
			return output, nil
		}
		if seenCursors[cursor] {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Wind AIFin Market tool listing returned a repeated cursor")
		}
		seenCursors[cursor] = true
	}

	return nil, contract.Errorf(contract.ErrProviderRequest, "Wind AIFin Market tool listing exceeded %d pages", aifinmarketMaxToolPages)
}

func (e *aifinmarketExecutor) callTool(ctx context.Context, auth providers.APIKeyAuth, apiKey, actionName string, input map[string]any) (any, error) {
	dynamic := actionName == aifinmarketCallToolAction
	serverType := aifinmarketServerTypeByAction[actionName]
	toolName := actionName
	var arguments map[string]any
	var err error
	if dynamic {
		serverType, err = aifinmarketReadServerType(input["serverType"])
		if err != nil {
			return nil, err
		}
		toolName, err = providers.ProviderInputString(input, "toolName")
		if err != nil {
			return nil, err
		}
		toolName = strings.TrimSpace(toolName)
		arguments, err = aifinmarketReadArguments(input)
		if err != nil {
			return nil, err
		}
	} else {
		arguments, err = aifinmarketNormalizeNamedArguments(actionName, input)
		if err != nil {
			return nil, err
		}
	}
	if err := aifinmarketAssertArgumentBudget(arguments); err != nil {
		return nil, err
	}

	out, err := aifinmarketRunRequest(apiKey, func() (any, error) {
		return e.session(serverType, auth, aifinmarketActionTimeout).WithSession(ctx, func(session *mcp.ClientSession) (any, error) {
			result, err := session.CallTool(ctx, &mcp.CallToolParams{Name: toolName, Arguments: arguments})
			if err != nil {
				return nil, err
			}
			if result.IsError {
				message := aifinmarketToolErrorMessage(result)
				if message == "" {
					message = fmt.Sprintf("Wind AIFin Market tool %s returned an error", toolName)
				}

				return nil, contract.Errorf(contract.ErrProviderRequest, "%s", message)
			}

			return aifinmarketTransformResult(result, apiKey)
		})
	})
	if err != nil {
		return nil, err
	}

	return map[string]any{"result": out}, nil
}

func aifinmarketReadServerType(value any) (string, error) {
	text, ok := value.(string)
	if !ok {
		return "", contract.Errorf(contract.ErrInvalidInput, "serverType is invalid")
	}
	for _, serverType := range aifinmarketServerTypes {
		if text == serverType {
			return serverType, nil
		}
	}

	return "", contract.Errorf(contract.ErrInvalidInput, "serverType is invalid")
}

func aifinmarketReadArguments(input map[string]any) (map[string]any, error) {
	value, exists := input["arguments"]
	if value == nil {
		if exists {
			return nil, contract.Errorf(contract.ErrInvalidInput, "arguments must be a JSON object")
		}

		return map[string]any{}, nil
	}
	record, ok := value.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrInvalidInput, "arguments must be a JSON object")
	}

	return record, nil
}

func aifinmarketAssertArgumentBudget(arguments map[string]any) error {
	encoded, err := json.Marshal(arguments)
	if err != nil {
		return contract.Errorf(contract.ErrInvalidInput, "arguments must be JSON serializable")
	}
	if len(encoded) > aifinmarketMaxToolArgumentsBytes {
		return contract.Errorf(contract.ErrInvalidInput, "arguments must not exceed %d JSON bytes", aifinmarketMaxToolArgumentsBytes)
	}

	return nil
}

func aifinmarketNormalizeNamedArguments(actionName string, input map[string]any) (map[string]any, error) {
	if err := aifinmarketValidateNamedInput(actionName, input); err != nil {
		return nil, err
	}
	normalized := make(map[string]any, len(input))
	for key, value := range input {
		normalized[key] = value
	}
	if windcode, ok := normalized["windcode"].(string); ok {
		normalized["windcode"] = aifinmarketNormalizeWindcode(windcode)
	}
	if actionName == aifinmarketEDBAction {
		modes := map[string]string{"仅搜索": "search", "仅提数": "fetch", "搜索并提数": "searchFetch"}
		mode := providers.ProviderStringValue(normalized["executionMode"])
		if mapped, ok := modes[mode]; ok {
			normalized["executionMode"] = mapped
		}
	}
	if strings.HasSuffix(actionName, aifinmarketKlineActionSuffix) {
		period := aifinmarketDefaultKlinePeriod
		if value, ok := normalized["period"]; ok && value != nil {
			period = providers.ProviderStringValue(value)
		}
		if mapped, ok := aifinmarketKlinePeriods[period]; ok {
			normalized["period"] = mapped
		} else {
			delete(normalized, "period")
		}
	}

	return normalized, nil
}

func aifinmarketValidateNamedInput(actionName string, input map[string]any) error {
	if windcode, ok := input["windcode"].(string); ok {
		count := 0
		for _, value := range strings.Split(windcode, ",") {
			if strings.TrimSpace(value) != "" {
				count++
			}
		}
		if count == 0 || count > 50 {
			return contract.Errorf(contract.ErrInvalidInput, "windcode supports at most 50 comma-separated securities")
		}
	}
	if strings.HasSuffix(actionName, aifinmarketKlineActionSuffix) {
		begin, beginOK := input["begin_date"].(string)
		end, endOK := input["end_date"].(string)
		if beginOK && endOK && begin > end {
			return contract.Errorf(contract.ErrInvalidInput, "begin_date must be on or before end_date")
		}
	}
	if actionName == aifinmarketEDBAction {
		_, hasStart := input["beginDate"]
		_, hasEnd := input["endDate"]
		hasRange := hasStart && hasEnd
		if hasStart != hasEnd {
			return contract.Errorf(contract.ErrInvalidInput, "Provide both beginDate and endDate")
		}
		_, hasObservation := input["observation"]
		if hasObservation && (hasStart || hasEnd) {
			return contract.Errorf(contract.ErrInvalidInput, "observation cannot be combined with beginDate or endDate")
		}
		if hasRange {
			begin := providers.ProviderStringValue(input["beginDate"])
			end := providers.ProviderStringValue(input["endDate"])
			if begin > end {
				return contract.Errorf(contract.ErrInvalidInput, "beginDate must be on or before endDate")
			}
		}
		mode := providers.ProviderStringValue(input["executionMode"])
		if mode != "search" && mode != "仅搜索" && !hasObservation && !hasRange {
			return contract.Errorf(contract.ErrInvalidInput, "fetch and searchFetch require observation or a complete date range")
		}
	}

	return nil
}

func aifinmarketNormalizeWindcode(value string) string {
	items := strings.Split(value, ",")
	for index, item := range items {
		raw := strings.TrimSpace(item)
		upper := strings.ToUpper(raw)
		switch {
		case aifinmarketHKCodePattern.MatchString(upper):
			items[index] = upper[1:]
		case aifinmarketShortHKPattern.MatchString(upper),
			aifinmarketMainlandPattern.MatchString(upper),
			aifinmarketForeignCodePattern.MatchString(upper):
			items[index] = upper
		default:
			items[index] = raw
		}
	}

	return strings.Join(items, ",")
}

func aifinmarketRunRequest(apiKey string, run func() (any, error)) (any, error) {
	out, err := run()
	if err == nil {
		return out, nil
	}
	var runtimeError *contract.RuntimeError
	if errors.As(err, &runtimeError) && runtimeError != nil &&
		(runtimeError.Code == contract.ErrInvalidInput.Code || runtimeError.Code == "rate_limited") {
		return nil, err
	}
	message := aifinmarketRedact(err.Error(), apiKey)
	lower := strings.ToLower(message)
	if strings.Contains(lower, "401") || strings.Contains(lower, "unauthorized") {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Wind AIFin Market API Key is invalid or expired")
	}
	if strings.Contains(lower, "403") || strings.Contains(lower, "forbidden") {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Wind AIFin Market denied access to this service or tool")
	}
	safe := providers.TruncateRunes(message, aifinmarketMaxErrorMessageLength)
	if classified := aifinmarketClassifyError(safe); classified != nil {
		return nil, classified
	}
	if strings.Contains(lower, "429") || strings.Contains(lower, "rate limit") || strings.Contains(lower, "too frequent") {
		return nil, &contract.RuntimeError{Code: "rate_limited", Status: http.StatusTooManyRequests, Message: safe}
	}

	return nil, contract.Errorf(contract.ErrProviderRequest, "%s", safe)
}

func aifinmarketClassifyError(message string) error {
	normalized := strings.ToLower(message)
	if aifinmarketIncludesAny(normalized, []string{"密钥无效", "认证失败", "unauthorized", "key invalid", "auth fail"}) {
		return contract.Errorf(contract.ErrProviderRequest, "Wind AIFin Market API Key is invalid or expired")
	}
	if aifinmarketIncludesAny(normalized, []string{
		"单日请求次数超限", "daily limit", "daily quota", "并发请求数量超限", "concurrency",
		"请求过于频繁", "qps", "rate limit", "too frequent",
	}) {
		return &contract.RuntimeError{Code: "rate_limited", Status: http.StatusTooManyRequests, Message: message}
	}
	if aifinmarketIncludesAny(normalized, []string{"余额不足", "请先充值", "insufficient balance"}) {
		return providers.ProviderStatusError(http.StatusPaymentRequired, message)
	}
	if aifinmarketIncludesAny(normalized, []string{
		"未找到匹配的经济指标", "未识别实体", "未识别到有效的金融标的", "no_results", "no results",
		"indicator_not_found", "market_target_not_found",
	}) {
		return contract.Errorf(contract.ErrInvalidInput, "%s", message)
	}
	namesParameter := aifinmarketIncludesAny(normalized, []string{"参数", "字段", "param", "argument", "field"})
	invalid := aifinmarketIncludesAny(normalized, []string{
		"错误", "非法", "无效", "不存在", "不识别", "不支持", "缺少", "invalid", "missing", "required",
	})
	if namesParameter && invalid {
		return contract.Errorf(contract.ErrInvalidInput, "%s", message)
	}
	if aifinmarketIncludesAny(normalized, []string{"route_error", "unknown server_type", "未知 server_type"}) {
		return contract.Errorf(contract.ErrInvalidInput, "%s", message)
	}

	return nil
}

func aifinmarketTransformResult(result *mcp.CallToolResult, apiKey string) (any, error) {
	if message := aifinmarketEmbeddedError(result, apiKey); message != "" {
		return nil, contract.Errorf(contract.ErrProviderRequest, "%s", message)
	}
	if result.StructuredContent != nil {
		return result.StructuredContent, nil
	}

	return result, nil
}

func aifinmarketEmbeddedError(result *mcp.CallToolResult, apiKey string) string {
	embedded := aifinmarketEmbeddedRecord(result)
	if embedded == nil {
		return ""
	}
	if code, ok := embedded["mcp_tool_error_code"].(float64); ok && code != 0 {
		message := aifinmarketMessageString(embedded["mcp_tool_error_msg"])
		if message == "" {
			message = fmt.Sprintf("Wind AIFin Market tool failed with code %s", strconv.FormatFloat(code, 'f', -1, 64))
		}

		return aifinmarketRedact(message, apiKey)
	}
	if nested, ok := embedded["error"].(map[string]any); ok {
		nestedMessage := aifinmarketMessageString(nested["message"])
		codeValue := nested["code"]
		if (nestedMessage != "" || aifinmarketMeaningfulValue(codeValue)) && !aifinmarketExplicitNoData(embedded, nested) {
			code := ""
			if aifinmarketMeaningfulValue(codeValue) {
				code = providers.TruncateRunes(aifinmarketRedact(strings.TrimSpace(providers.ProviderStringValue(codeValue)), apiKey), 100)
			}
			message := aifinmarketRedact(aifinmarketJoinCode(code, nestedMessage, "Wind AIFin Market tool failed"), apiKey)
			message = providers.TruncateRunes(message, aifinmarketMaxErrorMessageLength)
			if aifinmarketHasUsableBusinessData(embedded) && aifinmarketClassifyError(message) == nil {
				aifinmarketAttachWarning(result, "BACKEND_ERROR_WITH_DATA", message)

				return ""
			}

			return message
		}
	}
	if business, ok := embedded["data"].(map[string]any); ok {
		code, ok := aifinmarketNumber(business["code"])
		if ok && code != 0 {
			message := aifinmarketMessageString(business["message"])
			if message == "" {
				message = fmt.Sprintf("Wind AIFin Market request failed with code %s", strconv.FormatFloat(code, 'f', -1, 64))
			}
			message = providers.TruncateRunes(aifinmarketRedact(message, apiKey), aifinmarketMaxErrorMessageLength)
			normalized := strings.ToUpper(strings.TrimSpace(message))
			if code < 200 || code >= 300 || (normalized != "OK" && normalized != "SUCCESS") {
				if aifinmarketHasUsableBusinessData(embedded) && aifinmarketClassifyError(message) == nil {
					aifinmarketAttachWarning(result, "UNKNOWN_BACKEND_STATUS_WITH_DATA", message)

					return ""
				}

				return message
			}
		}
	}

	return ""
}

func aifinmarketEmbeddedRecord(result *mcp.CallToolResult) map[string]any {
	for _, content := range result.Content {
		text, ok := content.(*mcp.TextContent)
		if !ok {
			continue
		}
		var record map[string]any
		if err := json.Unmarshal([]byte(text.Text), &record); err == nil {
			return record
		}
	}

	return nil
}

func aifinmarketJoinCode(code, message, fallback string) string {
	switch {
	case code != "" && message != "":
		return code + ": " + message
	case message != "":
		return message
	case code != "":
		return code
	default:
		return fallback
	}
}

func aifinmarketExplicitNoData(embedded, nested map[string]any) bool {
	data, exists := embedded["data"]

	return exists && data == nil && nested["code"] == "QUERY_FAILED" && nested["message"] == "没找到数据"
}

func aifinmarketHasUsableBusinessData(embedded map[string]any) bool {
	body, _ := embedded["data"].(map[string]any)
	value := embedded["data"]
	if body != nil {
		if inner, ok := body["data"]; ok {
			value = inner
		}
	}

	return aifinmarketHasUsableValue(value)
}

func aifinmarketHasUsableValue(value any) bool {
	switch typed := value.(type) {
	case nil:
		return false
	case string:
		return typed != ""
	case []any:
		return len(typed) > 0
	case map[string]any:
		return len(typed) > 0
	default:
		return true
	}
}

func aifinmarketAttachWarning(result *mcp.CallToolResult, code, message string) {
	target, _ := result.StructuredContent.(map[string]any)
	if target == nil {
		return
	}
	target["__openConnectorWarnings"] = []any{map[string]any{"code": code, "message": message}}
}

func aifinmarketToolErrorMessage(result *mcp.CallToolResult) string {
	for _, content := range result.Content {
		if text, ok := content.(*mcp.TextContent); ok {
			return text.Text
		}
	}

	return ""
}

func aifinmarketMeaningfulValue(value any) bool {
	switch typed := value.(type) {
	case float64:
		return typed != 0
	case string:
		return strings.TrimSpace(typed) != ""
	default:
		return false
	}
}

func aifinmarketNumber(value any) (float64, bool) {
	text := providers.ProviderStringValue(value)
	if text == "" {
		return 0, false
	}
	number, err := strconv.ParseFloat(text, 64)
	if err != nil {
		return 0, false
	}

	return number, true
}

func aifinmarketMessageString(value any) string {
	text, ok := value.(string)
	if !ok {
		return ""
	}

	return strings.TrimSpace(text)
}

func aifinmarketRedact(message, apiKey string) string {
	message = providers.ProviderRedactKey(message, apiKey)
	message = aifinmarketBearerPattern.ReplaceAllString(message, "Bearer [REDACTED]")
	message = aifinmarketWindKeyPattern.ReplaceAllString(message, "WIND_API_KEY=[REDACTED]")

	return message
}

func aifinmarketIncludesAny(value string, fragments []string) bool {
	for _, fragment := range fragments {
		if strings.Contains(value, fragment) {
			return true
		}
	}

	return false
}

type aifinmarketProxy struct {
	forward *providers.HTTPProxyExecutor
}

func NewAifinmarketProxy() *aifinmarketProxy {
	return &aifinmarketProxy{forward: &providers.HTTPProxyExecutor{
		MaxResponseBytes: contract.DefaultProxyMaxResponseBytes,
		Authorize: func(apiKey string) (string, string) {
			return "Authorization", "Bearer " + apiKey
		},
		Headers: func(string) map[string]string {
			return map[string]string{
				"accept":       "application/json, text/event-stream",
				"content-type": "application/json",
			}
		},
	}}
}

// Proxy forwards a caller request to the Wind MCP origin with the api_key
// Connection's credential as a Bearer token.
func (p *aifinmarketProxy) Proxy(ctx context.Context, req contract.ProxyRequest) (*contract.ProxyResponse, error) {
	apiKey, err := providers.ParseAPIKeyCredential(req.Credentials, aifinmarketLabel)
	if err != nil {
		return nil, err
	}
	forwarded, err := json.Marshal(map[string]string{"baseUrl": aifinmarketOrigin, "apiKey": apiKey})
	if err != nil {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The Wind AIFin Market Connection credential is invalid.")
	}
	req.Credentials = string(forwarded)

	return p.forward.Proxy(ctx, req)
}
