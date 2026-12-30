package finance

import (
	"context"
	"encoding/binary"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"app/services/contract"
	"app/services/providers"
)

const (
	hithinkFinanceDefaultBaseURL = "https://fuyao.aicubes.cn"
	hithinkFinanceParquetMime    = "application/vnd.apache.parquet"
	hithinkFinanceMaxBytes       = 16 << 20
)

type hithinkFinanceField struct {
	input    string
	query    string
	kind     string // "string", "number", "list", "navTypes"
	required bool
}

type hithinkFinanceSpec struct {
	path      string
	fields    []hithinkFinanceField
	constants map[string]string
}

type hithinkFinanceExecutor struct {
	client  *http.Client
	baseURL string
	upload  providers.TransitUploader
}

func NewHithinkFinanceExecutor(upload providers.TransitUploader) *hithinkFinanceExecutor {
	return &hithinkFinanceExecutor{client: http.DefaultClient, baseURL: hithinkFinanceDefaultBaseURL, upload: upload}
}

func (e *hithinkFinanceExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Tonghuashun Financial Data", providers.APIKeyHeader("x-api-key", ""))
	if err != nil {
		return nil, err
	}
	action := strings.TrimPrefix(req.ActionID, "hithink_finance.")

	if dump, ok := hithinkFinanceDumpActions[action]; ok {
		return e.exportDump(ctx, req, dump, auth, secret)
	}
	spec, ok := hithinkFinanceActionSpecs[action]
	if !ok {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	query := url.Values{}
	for key, value := range spec.constants {
		query.Set(key, value)
	}
	for _, field := range spec.fields {
		value, err := hithinkFinanceQueryValue(req.Input, field)
		if err != nil {
			return nil, err
		}
		if value != "" {
			query.Set(field.query, value)
		}
	}

	target := strings.TrimRight(e.baseURL, "/") + spec.path
	if encoded := query.Encode(); encoded != "" {
		target += "?" + encoded
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:           http.MethodGet,
		URL:              target,
		Headers:          map[string]string{auth.HeaderName: auth.HeaderValue},
		MaxResponseBytes: hithinkFinanceMaxBytes,
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	data, err := hithinkFinanceDecode(raw, status, secret)
	if err != nil {
		return nil, err
	}

	return data, nil
}

func hithinkFinanceQueryValue(input map[string]any, field hithinkFinanceField) (string, error) {
	value, exists := input[field.input]
	if !exists || value == nil {
		if field.required {
			return "", contract.Errorf(contract.ErrInvalidInput, "%s is required.", field.input)
		}
		return "", nil
	}
	text := ""
	switch field.kind {
	case "number":
		switch typed := value.(type) {
		case int:
			text = strconv.Itoa(typed)
		case float64:
			text = providers.ProviderStringValue(typed)
		default:
			return "", contract.Errorf(contract.ErrInvalidInput, "%s must be a number.", field.input)
		}
	case "list":
		items, ok, err := providers.OptionalStringSlice(input, field.input)
		if err != nil {
			return "", err
		}
		if ok {
			text = strings.Join(items, ",")
		}
	case "navTypes":
		items, ok, err := providers.OptionalStringSlice(input, field.input)
		if err != nil {
			return "", err
		}
		if ok {
			unit, adj := false, false
			for _, item := range items {
				if item == "unit" {
					unit = true
				}
				if item == "adj" {
					adj = true
				}
			}
			switch {
			case unit && adj:
				text = "unit,adj"
			case unit:
				text = "unit"
			case adj:
				text = "adj"
			}
		}
	default:
		typed, ok := value.(string)
		if !ok || strings.TrimSpace(typed) == "" {
			return "", contract.Errorf(contract.ErrInvalidInput, "%s must be a non-empty string.", field.input)
		}
		text = typed
	}
	if field.required && text == "" {
		if field.kind == "list" {
			return "", contract.Errorf(contract.ErrInvalidInput, "%s must be a non-empty array.", field.input)
		}
		return "", contract.Errorf(contract.ErrInvalidInput, "%s must be a non-empty string.", field.input)
	}

	return text, nil
}

// hithinkFinanceDecode enforces the official envelope: HTTP 2xx, JSON object,
// code == 0, and a non-null data field. Upstream error codes map onto the
// runtime contract as in the original TypeScript executor.
func hithinkFinanceDecode(raw []byte, status int, secret string) (any, error) {
	if status >= 300 && status < 400 {
		return nil, providers.ProviderRedactError(
			&contract.RuntimeError{Code: "provider_error", Status: http.StatusBadGateway, Message: "Tonghuashun Financial Data API redirects are not allowed."}, secret)
	}
	payload, err := providers.ProviderJSONObject(raw, "Tonghuashun Financial Data")
	if err != nil {
		if status < 200 || status >= 300 {
			return nil, providers.ProviderRedactError(hithinkFinanceStatusError(status, 0, "", ""), secret)
		}
		return nil, providers.ProviderRedactError(err, secret)
	}
	code, _ := providers.ProviderInteger(payload["code"])
	if (status < 200 || status >= 300) || code != 0 {
		message, _ := payload["message"].(string)
		requestID, _ := payload["request_id"].(string)
		return nil, providers.ProviderRedactError(hithinkFinanceStatusError(status, code, message, requestID), secret)
	}
	data, exists := payload["data"]
	if !exists || data == nil {
		return nil, providers.ProviderRedactError(
			&contract.RuntimeError{Code: "provider_error", Status: http.StatusBadGateway, Message: "Tonghuashun Financial Data returned an invalid success response."}, secret)
	}

	return data, nil
}

func hithinkFinanceStatusError(status, code int, message, requestID string) error {
	message = strings.TrimSpace(message)
	detail := message
	if detail == "" {
		if code != 0 {
			detail = fmt.Sprintf("Tonghuashun Financial Data request failed (%d)", code)
		} else {
			detail = "Tonghuashun Financial Data request failed"
		}
	}
	if id := strings.TrimSpace(requestID); id != "" {
		detail += " (request_id: " + id + ")"
	}
	runtimeError := &contract.RuntimeError{Code: "provider_error", Status: http.StatusBadGateway, Message: detail}
	switch {
	case code == 2001 || code == 2002 || code == 2004 || status == 401:
		runtimeError.Code, runtimeError.Status = "credential_expired", http.StatusUnauthorized
	case code == 2003 || status == 403:
		runtimeError.Code, runtimeError.Status = "scope_missing", http.StatusForbidden
	case code == 4001 || status == 429:
		runtimeError.Code, runtimeError.Status = "rate_limited", http.StatusTooManyRequests
		if strings.HasPrefix(message, "Global request rate limit exceeded") {
			runtimeError.Message += ". This upstream limit is shared across the account. Wait before retrying; reconnecting or sending concurrent retries will not reset it"
		} else {
			runtimeError.Message += ". Reduce request frequency and concurrency, then retry with exponential backoff (up to 3 attempts)"
		}
	case code == 4040:
		runtimeError.Code, runtimeError.Status = "provider_error", http.StatusServiceUnavailable
		runtimeError.Message = "Tonghuashun market dump data is not ready"
		if id := strings.TrimSpace(requestID); id != "" {
			runtimeError.Message += " (request_id: " + id + ")"
		}
	case code == 1001 || code == 1002 || code == 1003 || code == 1004 || code == 3001 || code == 3004 || status == 400 || status == 404:
		runtimeError.Code, runtimeError.Status = "invalid_input", http.StatusUnprocessableEntity
	case code == 5001 || code == 5002 || code == 5003:
		runtimeError.Code, runtimeError.Status = "provider_error", http.StatusBadGateway
	}

	return runtimeError
}

var (
	hithinkFundFields = []hithinkFinanceField{
		{input: "fundType", query: "fund_type", kind: "string", required: true},
		{input: "thscode", query: "thscode", kind: "string", required: true},
	}
	hithinkManagerFields = []hithinkFinanceField{
		{input: "managerId", query: "manager_id", kind: "string", required: true},
	}
	hithinkPoolFields = []hithinkFinanceField{
		{input: "dateMs", query: "date_ms", kind: "number"},
		{input: "page", query: "page", kind: "number"},
		{input: "size", query: "size", kind: "number"},
		{input: "sortField", query: "sort_field", kind: "string"},
		{input: "sortDirection", query: "sort_dir", kind: "string"},
	}
	hithinkStatementFields = []hithinkFinanceField{
		{input: "thscode", query: "thscode", kind: "string", required: true},
		{input: "period", query: "period", kind: "string"},
		{input: "limit", query: "limit", kind: "number"},
		{input: "startTimeMs", query: "start", kind: "number"},
		{input: "endTimeMs", query: "end", kind: "number"},
	}
)

func hithinkWithFund(extra ...hithinkFinanceField) []hithinkFinanceField {
	return append(append([]hithinkFinanceField{}, hithinkFundFields...), extra...)
}

var hithinkFinanceActionSpecs = map[string]hithinkFinanceSpec{
	"search_tickers": {
		path: "/api/meta/tickers/search",
		fields: []hithinkFinanceField{
			{input: "query", query: "q", kind: "string", required: true},
			{input: "exchange", query: "exchange", kind: "string"},
			{input: "assetTypes", query: "asset_type", kind: "list"},
			{input: "limit", query: "limit", kind: "number"},
		},
	},
	"list_tickers": {
		path: "/api/meta/tickers/list",
		fields: []hithinkFinanceField{
			{input: "exchanges", query: "exchange", kind: "list"},
			{input: "assetTypes", query: "asset_type", kind: "list"},
			{input: "limit", query: "limit", kind: "number"},
			{input: "offset", query: "offset", kind: "number"},
		},
	},
	"get_stock_snapshot": {
		path: "/api/a-share/prices/snapshot",
		fields: []hithinkFinanceField{
			{input: "thscodes", query: "thscodes", kind: "list"},
			{input: "limit", query: "limit", kind: "number"},
			{input: "offset", query: "offset", kind: "number"},
		},
	},
	"get_stock_history": {
		path:      "/api/a-share/prices/historical",
		constants: map[string]string{"interval": "1d"},
		fields: []hithinkFinanceField{
			{input: "thscode", query: "thscode", kind: "string", required: true},
			{input: "startTimeMs", query: "start", kind: "number", required: true},
			{input: "endTimeMs", query: "end", kind: "number", required: true},
			{input: "adjust", query: "adjust", kind: "string"},
			{input: "offset", query: "offset", kind: "number"},
		},
	},
	"get_adjustment_factors": {
		path: "/api/a-share/corporate-actions/adjustment-factors",
		fields: []hithinkFinanceField{
			{input: "thscode", query: "thscode", kind: "string", required: true},
			{input: "from", query: "from", kind: "string"},
			{input: "to", query: "to", kind: "string"},
		},
	},
	"get_income_statements":    {path: "/api/a-share/financials/income-statements", fields: hithinkStatementFields, constants: map[string]string{"period": "annual"}},
	"get_balance_sheets":       {path: "/api/a-share/financials/balance-sheets", fields: hithinkStatementFields, constants: map[string]string{"period": "annual"}},
	"get_cash_flow_statements": {path: "/api/a-share/financials/cash-flow-statements", fields: hithinkStatementFields, constants: map[string]string{"period": "annual"}},
	"get_financial_indicators": {
		path: "/api/a-share/financials/indicators",
		fields: []hithinkFinanceField{
			{input: "thscode", query: "thscode", kind: "string", required: true},
			{input: "report", query: "report", kind: "string", required: true},
		},
	},
	"get_valuation_snapshot": {
		path: "/api/a-share/valuations/snapshot",
		fields: []hithinkFinanceField{
			{input: "thscodes", query: "thscodes", kind: "list", required: true},
		},
	},
	"list_trading_days": {path: "/api/a-share/calendar/trading-days"},
	"list_ths_indexes": {
		path:   "/api/a-share-index/catalog/ths-index-list",
		fields: []hithinkFinanceField{{input: "tag", query: "tag", kind: "string"}},
	},
	"get_index_constituents": {
		path:   "/api/a-share-index/constituents/ths-stock-list",
		fields: []hithinkFinanceField{{input: "thscode", query: "thscode", kind: "string", required: true}},
	},
	"get_index_snapshot": {
		path:   "/api/a-share-index/prices/snapshot",
		fields: []hithinkFinanceField{{input: "thscodes", query: "thscodes", kind: "list", required: true}},
	},
	"get_index_history": {
		path:      "/api/a-share-index/prices/historical",
		constants: map[string]string{"interval": "1d"},
		fields: []hithinkFinanceField{
			{input: "thscode", query: "thscode", kind: "string", required: true},
			{input: "startTimeMs", query: "start", kind: "number", required: true},
			{input: "endTimeMs", query: "end", kind: "number", required: true},
		},
	},
	"get_auction_snapshot": {
		path: "/api/a-share/auction/snapshot",
		fields: []hithinkFinanceField{
			{input: "thscodes", query: "thscodes", kind: "list", required: true},
			{input: "stage", query: "stage", kind: "string"},
		},
	},
	"get_auction_short_term_benchmark": {
		path:   "/api/a-share/auction/short-term-benchmark",
		fields: []hithinkFinanceField{{input: "date", query: "date", kind: "string"}},
	},
	"list_limit_up_stocks":     {path: "/api/a-share/special-data/limit-up-pool", fields: hithinkPoolFields},
	"get_limit_up_ladder":      {path: "/api/a-share/special-data/limit-up-ladder"},
	"list_stock_anomalies":     {path: "/api/a-share/special-data/anomaly-analysis-list", fields: []hithinkFinanceField{{input: "tagCodes", query: "tag_codes", kind: "list"}}},
	"get_stock_anomalies":      {path: "/api/a-share/special-data/anomaly-analysis-stock", fields: []hithinkFinanceField{{input: "thscodes", query: "thscodes", kind: "list", required: true}}},
	"list_skyrocketing_stocks": {path: "/api/a-share/special-data/skyrocket-list", fields: []hithinkFinanceField{{input: "period", query: "period", kind: "string"}}},
	"list_hot_stocks":          {path: "/api/a-share/special-data/hot-stock-list", fields: []hithinkFinanceField{{input: "period", query: "period", kind: "string"}}},
	"get_hot_stock_history":    {path: "/api/a-share/special-data/hot-stock-list-history", fields: []hithinkFinanceField{{input: "date", query: "date", kind: "string", required: true}}},
	"get_hot_stock_rank_trend": {
		path: "/api/a-share/special-data/hot-stock-rank-trend",
		fields: []hithinkFinanceField{
			{input: "thscode", query: "thscode", kind: "string", required: true},
			{input: "startDate", query: "start_date", kind: "string", required: true},
			{input: "endDate", query: "end_date", kind: "string", required: true},
		},
	},
	"get_dragon_tiger_list": {
		path: "/api/a-share/special-data/dragon-tiger-list",
		fields: []hithinkFinanceField{
			{input: "boardType", query: "board_type", kind: "string"},
			{input: "date", query: "date", kind: "string"},
		},
	},
	"list_limit_down_stocks":  {path: "/api/a-share/special-data/limit-down-pool", fields: hithinkPoolFields},
	"list_limit_break_stocks": {path: "/api/a-share/special-data/limit-break-pool", fields: hithinkPoolFields},
	"get_fund_profile":        {path: "/api/fund/profile/detail", fields: hithinkFundFields},
	"get_fund_holdings":       {path: "/api/fund/portfolio/holdings", fields: hithinkFundFields},
	"get_fund_nav": {
		path: "/api/fund/performance/nav",
		fields: hithinkWithFund(
			hithinkFinanceField{input: "range", query: "range", kind: "string"},
			hithinkFinanceField{input: "navTypes", query: "nav_type", kind: "navTypes"},
		),
	},
	"get_fund_returns":             {path: "/api/fund/performance/returns", fields: hithinkFundFields},
	"get_fund_holder_structure":    {path: "/api/fund/holders/detail", fields: hithinkWithFund(hithinkFinanceField{input: "mergeScope", query: "merge_scope", kind: "string"})},
	"get_fund_market_snapshot":     {path: "/api/fund/market/snapshot", fields: []hithinkFinanceField{{input: "thscode", query: "thscode", kind: "string", required: true}}},
	"get_fund_market_history":      {path: "/api/fund/market/historical", constants: map[string]string{"interval": "1d"}, fields: []hithinkFinanceField{{input: "thscode", query: "thscode", kind: "string", required: true}, {input: "startTimeMs", query: "start", kind: "number", required: true}, {input: "endTimeMs", query: "end", kind: "number", required: true}}},
	"get_fund_company":             {path: "/api/fund/companies/detail", fields: []hithinkFinanceField{{input: "companyId", query: "company_id", kind: "string", required: true}}},
	"get_fund_industry_allocation": {path: "/api/fund/portfolio/industry-allocation", fields: hithinkFundFields},
	"get_fund_performance_indicators": {path: "/api/fund/performance/indicators-historical", fields: hithinkWithFund(
		hithinkFinanceField{input: "startTimeMs", query: "start", kind: "number", required: true},
		hithinkFinanceField{input: "endTimeMs", query: "end", kind: "number", required: true},
	)},
	"get_fund_drawdowns":                {path: "/api/fund/performance/drawdowns", fields: hithinkFundFields},
	"get_fund_top_holders":              {path: "/api/fund/holders/top", fields: hithinkWithFund(hithinkFinanceField{input: "limit", query: "limit", kind: "number"})},
	"get_fund_dividends":                {path: "/api/fund/corporate-actions/dividends", fields: hithinkFundFields},
	"get_fund_diagnostics":              {path: "/api/fund/diagnostics/detail", fields: hithinkFundFields},
	"get_fund_financial_indicators":     {path: "/api/fund/financials/indicators", fields: hithinkFundFields},
	"get_fund_income_statements":        {path: "/api/fund/financials/income-statements", fields: hithinkFundFields},
	"get_fund_balance_sheets":           {path: "/api/fund/financials/balance-sheets", fields: hithinkFundFields},
	"get_fund_manager_investment_style": {path: "/api/fund/managers/investment-style", fields: hithinkManagerFields},
	"get_fund_manager_performance": {
		path: "/api/fund/managers/performance",
		fields: append(append([]hithinkFinanceField{}, hithinkManagerFields...),
			hithinkFinanceField{input: "range", query: "range", kind: "string", required: true}),
	},
	"get_fund_manager_experience": {path: "/api/fund/managers/experience", fields: hithinkManagerFields},
	"get_fund_manager":            {path: "/api/fund/managers/detail", fields: hithinkManagerFields},
	"list_fund_news": {
		path: "/api/fund/news/article-list",
		fields: hithinkWithFund(
			hithinkFinanceField{input: "limit", query: "limit", kind: "number"},
			hithinkFinanceField{input: "offset", query: "offset", kind: "string"},
		),
	},
	"list_fund_offerings": {
		path:   "/api/fund/offerings/list",
		fields: []hithinkFinanceField{{input: "subscriptionStatus", query: "subscribe", kind: "string", required: true}},
	},
	"get_fund_stock_holdings_history": {path: "/api/fund/portfolio/stock-history", fields: hithinkWithFund(
		hithinkFinanceField{input: "reportType", query: "report_type", kind: "string", required: true},
		hithinkFinanceField{input: "endDate", query: "end_date", kind: "string", required: true},
	)},
	"list_fund_stock_report_dates": {path: "/api/fund/portfolio/stock-report-dates", fields: hithinkWithFund(
		hithinkFinanceField{input: "reportType", query: "report_type", kind: "string"},
	)},
	"get_fund_bond_holdings_history": {path: "/api/fund/portfolio/bond-history", fields: hithinkWithFund(
		hithinkFinanceField{input: "reportType", query: "report_type", kind: "string", required: true},
		hithinkFinanceField{input: "endDate", query: "end_date", kind: "string", required: true},
	)},
	"list_fund_bond_report_dates": {path: "/api/fund/portfolio/bond-report-dates", fields: hithinkWithFund(
		hithinkFinanceField{input: "reportType", query: "report_type", kind: "string"},
	)},
	"get_fund_asset_allocation": {path: "/api/fund/portfolio/asset-allocation", fields: hithinkFundFields},
}

var hithinkFinanceDumpActions = map[string]struct{ path, name string }{
	"export_full_market_daily_history":   {"/api/dump/market-dumps/daily-k/download-url", "tonghuashun-a-share-daily-k-10y.parquet"},
	"export_recent_market_daily_history": {"/api/dump/market-dumps/daily-k-10d/download-url", "tonghuashun-a-share-daily-k-10d.parquet"},
	"export_market_adjustment_factors":   {"/api/dump/market-dumps/adjustment-factors/download-url", "tonghuashun-a-share-adjustment-factors.parquet"},
}

func (e *hithinkFinanceExecutor) exportDump(ctx context.Context, req contract.ExecuteRequest, dump struct{ path, name string }, auth providers.APIKeyAuth, secret string) (any, error) {
	if e.upload == nil {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Tonghuashun market dump export requires local transit storage.")
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  http.MethodGet,
		URL:     strings.TrimRight(e.baseURL, "/") + dump.path,
		Headers: map[string]string{auth.HeaderName: auth.HeaderValue},
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	data, err := hithinkFinanceDecode(raw, status, secret)
	if err != nil {
		return nil, err
	}
	signed, ok := data.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Tonghuashun market dump signing response must be an object.")
	}
	presigned, _ := signed["presigned_url"].(string)
	expiresAt, _ := signed["presigned_url_expires_at"].(string)
	if _, err := time.Parse(time.RFC3339, expiresAt); err != nil {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Tonghuashun presigned_url_expires_at must be an ISO 8601 date-time.")
	}
	parsed, err := url.Parse(presigned)
	if err != nil || parsed.Scheme != "https" || parsed.Host == "" {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Tonghuashun presigned_url must be a valid HTTPS URL.")
	}
	if !providers.AllowPrivateNetworkForContext(ctx) {
		if err := providers.CheckPublicProviderTarget(parsed.Hostname()); err != nil {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Tonghuashun presigned_url host is not allowed.")
		}
	}
	parquet, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:           http.MethodGet,
		URL:              parsed.String(),
		Headers:          map[string]string{"accept": hithinkFinanceParquetMime},
		MaxResponseBytes: hithinkFinanceMaxBytes,
	})
	if err != nil {
		return nil, err
	}
	if status < 200 || status >= 300 {
		return nil, providers.ProviderStatusError(status, fmt.Sprintf("market dump download failed with HTTP %d", status))
	}
	if err := hithinkFinanceCheckParquet(parquet); err != nil {
		return nil, err
	}
	record, err := e.upload(ctx, req.Token, dump.name, parquet, hithinkFinanceParquetMime)
	if err != nil {
		return nil, err
	}
	return map[string]any{
		"file": map[string]any{
			"fileId": record.ID, "downloadUrl": "/v1/files/" + strconv.FormatInt(record.ID, 10),
			"sizeBytes": len(parquet), "name": dump.name, "mimeType": hithinkFinanceParquetMime,
		},
		"sourceExpiresAt": expiresAt,
	}, nil
}

func hithinkFinanceCheckParquet(raw []byte) error {
	if len(raw) < 13 || string(raw[:4]) != "PAR1" || string(raw[len(raw)-4:]) != "PAR1" {
		return contract.Errorf(contract.ErrProviderRequest, "Tonghuashun market dump does not have a valid Parquet envelope.")
	}
	metaLength := binary.LittleEndian.Uint32(raw[len(raw)-8 : len(raw)-4])
	if metaLength == 0 || uint64(metaLength) > uint64(len(raw)-12) {
		return contract.Errorf(contract.ErrProviderRequest, "Tonghuashun market dump does not have valid Parquet metadata bounds.")
	}

	return nil
}
