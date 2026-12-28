package finance

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const zyhubAPIBaseURL = "https://mcp.finance.sina.com.cn"

type ZyhubRoute struct {
	Method        string
	Path          string
	PathKeys      []string
	PathMap       map[string]string
	Query         []string
	QueryMap      map[string]string
	FixedQuery    map[string]string
	Body          []string
	BodyMap       map[string]string
	FixedBody     map[string]any
	BodyObject    string
	ExtraRequired []string
	OutputKey     string
	QueryJSON     []string
	QueryCSV      []string
	BodyCSV       []string
}

var zyhubRequiredFields = map[string][]string{
	"zyhub.get_batch_forex_quotes":           nil,
	"zyhub.get_block_trades":                 []string{"symbol"},
	"zyhub.get_company_profile":              nil,
	"zyhub.get_daily_kline":                  []string{"market", "symbol"},
	"zyhub.get_financial_report":             nil,
	"zyhub.get_forex_quote":                  nil,
	"zyhub.get_fund_asset_allocation":        nil,
	"zyhub.get_fund_industry_allocation":     nil,
	"zyhub.get_fund_manager":                 nil,
	"zyhub.get_fund_metrics":                 nil,
	"zyhub.get_fund_net_values":              nil,
	"zyhub.get_fund_profile":                 nil,
	"zyhub.get_fund_returns":                 nil,
	"zyhub.get_fund_stock_holdings":          []string{"symbol"},
	"zyhub.get_futures_quote":                nil,
	"zyhub.get_intraday_kline":               nil,
	"zyhub.get_major_events":                 nil,
	"zyhub.get_margin_trading":               []string{"symbol"},
	"zyhub.get_news_article":                 nil,
	"zyhub.get_revenue_composition":          []string{"symbol"},
	"zyhub.get_sector_constituents":          []string{"sectorSymbol"},
	"zyhub.get_stock_industry":               nil,
	"zyhub.get_stock_quote":                  nil,
	"zyhub.get_valuation_history":            nil,
	"zyhub.list_consecutive_limit_up_stocks": nil,
	"zyhub.list_financial_report_dates":      nil,
	"zyhub.list_flash_news":                  nil,
	"zyhub.list_hot_stocks":                  []string{"period"},
	"zyhub.list_limit_up_stocks":             nil,
	"zyhub.list_sector_rankings":             nil,
	"zyhub.list_stock_connect_holdings":      []string{"channel", "sortBy", "sortDirection"},
	"zyhub.list_strong_sectors":              nil,
	"zyhub.search_flash_news":                []string{"keywords"},
	"zyhub.search_news":                      []string{"keywords"},
	"zyhub.search_stock_news":                []string{"market", "symbol"},
	"zyhub.search_symbols":                   nil,
}

var zyhubRoutes = map[string]ZyhubRoute{
	"zyhub.get_batch_forex_quotes": {
		Method: "GET",
		Path:   "/api-call/forexQuotesBatch",
	},
	"zyhub.get_block_trades": {
		Method: "GET",
		Path:   "/api-call/cnTradingBlockList",
	},
	"zyhub.get_company_profile": {
		Method: "GET",
		Path:   "/api-call/cnCompanyBasicInfo",
	},
	"zyhub.get_daily_kline": {
		Method: "GET",
		Path:   "/api-call/globalStockKlineDaily",
	},
	"zyhub.get_financial_report": {
		Method: "GET",
		Path:   "/api-call/cnFinanceReportsFull",
	},
	"zyhub.get_forex_quote": {
		Method: "GET",
		Path:   "/api-call/forexQuoteLatest",
	},
	"zyhub.get_fund_asset_allocation": {
		Method: "GET",
		Path:   "/api-call/fund_asset_alloc",
	},
	"zyhub.get_fund_industry_allocation": {
		Method: "GET",
		Path:   "/api-call/fund_industry_alloc",
	},
	"zyhub.get_fund_manager": {
		Method: "GET",
		Path:   "/api-call/fund_manager_detail",
	},
	"zyhub.get_fund_metrics": {
		Method: "GET",
		Path:   "/api-call/fund_core_metrics",
	},
	"zyhub.get_fund_net_values": {
		Method: "GET",
		Path:   "/api-call/fund_networth",
	},
	"zyhub.get_fund_profile": {
		Method: "GET",
		Path:   "/api-call/fund_info",
	},
	"zyhub.get_fund_returns": {
		Method: "GET",
		Path:   "/api-call/fund_cum_return",
	},
	"zyhub.get_fund_stock_holdings": {
		Method: "GET",
		Path:   "/api-call/fund_heavy_stock",
	},
	"zyhub.get_futures_quote": {
		Method: "GET",
		Path:   "/api-call/future_quotes",
	},
	"zyhub.get_intraday_kline": {
		Method: "GET",
		Path:   "/api-call/cnStockKLine",
	},
	"zyhub.get_major_events": {
		Method: "GET",
		Path:   "/api-call/globalStockMajorEvents",
	},
	"zyhub.get_margin_trading": {
		Method: "GET",
		Path:   "/api-call/cnStockTradingMarginList",
	},
	"zyhub.get_news_article": {
		Method: "GET",
		Path:   "/api-call/newsArticleDetail",
	},
	"zyhub.get_revenue_composition": {
		Method: "GET",
		Path:   "/api-call/cnFinanceRevenueComposition",
	},
	"zyhub.get_sector_constituents": {
		Method: "GET",
		Path:   "/api-call/cnSectorComponentsRanking",
	},
	"zyhub.get_stock_industry": {
		Method: "GET",
		Path:   "/api-call/swSymbolList",
	},
	"zyhub.get_stock_quote": {
		Method: "GET",
		Path:   "/api-call/globalStockQuoteRealtime",
	},
	"zyhub.get_valuation_history": {
		Method: "GET",
		Path:   "/api-call/cnStockValuationDetail",
	},
	"zyhub.list_consecutive_limit_up_stocks": {
		Method: "GET",
		Path:   "/api-call/cnStockLianBC",
	},
	"zyhub.list_financial_report_dates": {
		Method: "GET",
		Path:   "/api-call/cnFinanceReportDateList",
	},
	"zyhub.list_flash_news": {
		Method: "GET",
		Path:   "/api-call/newsFlashList",
	},
	"zyhub.list_hot_stocks": {
		Method: "GET",
		Path:   "/api-call/globalStockHotBoard",
	},
	"zyhub.list_limit_up_stocks": {
		Method: "GET",
		Path:   "/api-call/cnMarketLimitUpPool",
	},
	"zyhub.list_sector_rankings": {
		Method: "GET",
		Path:   "/api-call/cnVirtualSectorRanking",
	},
	"zyhub.list_stock_connect_holdings": {
		Method: "GET",
		Path:   "/api-call/cnStockConnectHoldings",
	},
	"zyhub.list_strong_sectors": {
		Method: "GET",
		Path:   "/api-call/cnMarketStrongSectors",
	},
	"zyhub.search_flash_news": {
		Method: "GET",
		Path:   "/api-call/qNewsSearch",
	},
	"zyhub.search_news": {
		Method: "GET",
		Path:   "/api-call/newsSearch",
	},
	"zyhub.search_stock_news": {
		Method: "GET",
		Path:   "/api-call/stockNewsSearch",
	},
	"zyhub.search_symbols": {
		Method: "GET",
		Path:   "/api-call/globalStockSearchSymbols",
	},
}

type ZyhubExecutor struct {
	client  *http.Client
	baseURL string
}

func NewZyhubExecutor() *ZyhubExecutor {
	return &ZyhubExecutor{client: http.DefaultClient, baseURL: zyhubAPIBaseURL}
}

func (e *ZyhubExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	route, ok := zyhubRoutes[req.ActionID]
	if !ok {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	secret, err := providers.ProviderAPIKey(req.Credentials, "Sina Finance ZYHub", true)
	if err != nil {
		return nil, err
	}

	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	for _, field := range zyhubRequiredFields[req.ActionID] {
		if err := zyhubRequireField(input, field); err != nil {
			return nil, err
		}
	}
	for _, field := range route.ExtraRequired {
		if err := zyhubRequireField(input, field); err != nil {
			return nil, err
		}
	}

	path := route.Path

	for _, key := range route.PathKeys {
		value, err := zyhubPathValue(input, key)
		if err != nil {
			return nil, err
		}
		path = strings.ReplaceAll(path, "{"+key+"}", value)
	}
	for segment, key := range route.PathMap {
		value, err := zyhubPathValue(input, key)
		if err != nil {
			return nil, err
		}
		path = strings.ReplaceAll(path, "{"+segment+"}", value)
	}
	query := url.Values{}
	for key, value := range route.FixedQuery {
		query.Set(key, value)
	}
	for _, key := range route.Query {
		if value, ok := input[key]; ok && value != nil {
			query.Set(key, providers.ProviderStringValue(value))
		}
	}
	for key, field := range route.QueryMap {
		if value, ok := input[field]; ok && value != nil {
			query.Set(key, providers.ProviderStringValue(value))
		}
	}
	for _, key := range route.QueryJSON {
		if value, ok := input[key]; ok && value != nil {
			encoded, err := json.Marshal(value)
			if err != nil {
				return nil, contract.Errorf(contract.ErrInvalidInput, "%s must be JSON-serializable.", key)
			}
			query.Set(key, string(encoded))
		}
	}
	for key, value := range zyhubBuildQuery(req.ActionID, input) {
		query.Set(key, value)
	}

	for _, key := range route.QueryCSV {
		if value, ok := input[key]; ok && value != nil {
			if items, ok := value.([]any); ok {
				parts := make([]string, 0, len(items))
				for _, item := range items {
					parts = append(parts, providers.ProviderStringValue(item))
				}
				query.Set(key, strings.Join(parts, ","))
			} else {
				query.Set(key, providers.ProviderStringValue(value))
			}
		}
	}

	target := strings.TrimRight(e.baseURL, "/") + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	method := route.Method
	if method == "" {
		method = http.MethodGet
	}
	headers := map[string]string{"accept": "application/json", "X-Auth-Token": "" + secret}

	body, err := zyhubBuildBody(input, route, secret)
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}

	if body != nil {
		headers["content-type"] = "application/json"
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: method, URL: target, Headers: headers, Body: body,
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	payload, parseErr := providers.ProviderJSONValue(raw)
	if status < 200 || status >= 300 {
		return nil, providers.ProviderRedactError(zyhubStatusError(status, providers.ProviderJSONErrorMessage(raw, "message", "error", "detail", "error_description", "title")), secret)
	}
	if parseErr != nil {
		if len(strings.TrimSpace(string(raw))) == 0 {
			return map[string]any{}, nil
		}
		return nil, providers.ProviderRedactError(contract.Errorf(contract.ErrProviderRequest, "Sina Finance ZYHub"+" returned invalid JSON."), secret)
	}
	if route.OutputKey != "" {
		record, ok := payload.(map[string]any)
		if !ok {
			return nil, providers.ProviderRedactError(providers.ProviderStatusError(http.StatusBadGateway, "Sina Finance ZYHub"+" returned invalid JSON."), secret)
		}
		payload = record[route.OutputKey]
	}
	payload = map[string]any{"response": payload}

	return payload, nil
}

func zyhubBuildBody(input map[string]any, route ZyhubRoute, secret string) (any, error) {
	var payload map[string]any
	if route.BodyObject != "" {
		value, ok := input[route.BodyObject].(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrInvalidInput, "%s must be an object.", route.BodyObject)
		}
		payload = map[string]any{}
		for k, v := range value {
			payload[k] = v
		}
	} else {
		payload = map[string]any{}
	}
	for key, value := range route.FixedBody {
		payload[key] = value
	}
	for _, key := range route.Body {
		if value, ok := input[key]; ok && value != nil {
			payload[key] = value
		}
	}
	for key, field := range route.BodyMap {
		if value, ok := input[field]; ok && value != nil {
			payload[key] = value
		}
	}
	for _, key := range route.BodyCSV {
		if value, ok := payload[key].([]any); ok {
			parts := make([]string, 0, len(value))
			for _, item := range value {
				parts = append(parts, providers.ProviderStringValue(item))
			}
			payload[key] = strings.Join(parts, ",")
		}
	}

	if len(payload) == 0 {
		return nil, nil
	}
	return payload, nil
}

func zyhubRequireField(input map[string]any, name string) error {
	value, ok := input[name]
	if !ok || value == nil {
		return contract.Errorf(contract.ErrInvalidInput, "%s is required.", name)
	}
	switch typed := value.(type) {
	case string:
		if strings.TrimSpace(typed) == "" {
			return contract.Errorf(contract.ErrInvalidInput, "%s is required.", name)
		}
	case []any:
		if len(typed) == 0 {
			return contract.Errorf(contract.ErrInvalidInput, "%s must not be empty.", name)
		}
	case map[string]any:
		if len(typed) == 0 {
			return contract.Errorf(contract.ErrInvalidInput, "%s must not be empty.", name)
		}
	}
	return nil
}

func zyhubPathValue(input map[string]any, name string) (string, error) {
	if err := zyhubRequireField(input, name); err != nil {
		return "", err
	}
	return strings.ReplaceAll(url.QueryEscape(providers.ProviderStringValue(input[name])), "+", "%20"), nil
}

func zyhubStatusError(status int, message string) error {
	if status == http.StatusTooManyRequests {
		return &contract.RuntimeError{Code: "rate_limited", Status: status, Message: message}
	}
	if status == http.StatusBadRequest || status == http.StatusNotFound || status == http.StatusConflict || status == http.StatusUnprocessableEntity {
		return contract.Errorf(contract.ErrInvalidInput, "%s", message)
	}
	return providers.ProviderStatusError(status, message)
}

type zyhubEnumMapping struct {
	Field  string
	Values map[string]string
}

type zyhubQueryMapping struct {
	Direct map[string]string
	Enum   map[string]zyhubEnumMapping
	CSV    map[string]string
	Flag   map[string]string
	Fixed  map[string]string
}

var zyhubQueryMappings = map[string]zyhubQueryMapping{
	"zyhub.get_batch_forex_quotes": {
		Direct: map[string]string{"from": "baseCurrency"},
		CSV:    map[string]string{"to": "targetCurrencies"},
	},
	"zyhub.get_block_trades": {
		Direct: map[string]string{"num": "pageSize", "page": "page", "symbol": "symbol"},
	},
	"zyhub.get_company_profile": {
		Direct: map[string]string{"symbol": "symbol"},
	},
	"zyhub.get_daily_kline": {
		Direct: map[string]string{"compare": "comparison", "fq_type": "adjustment", "in_date": "date", "market": "market", "num": "limit", "symbol": "symbol"},
	},
	"zyhub.get_financial_report": {
		Direct: map[string]string{"paperCode": "symbol", "rDate": "reportDate"},
		Enum:   map[string]zyhubEnumMapping{"source": {Field: "reportType", Values: map[string]string{"balance_sheet": "fzb", "cash_flow": "llb", "income_statement": "lrb", "key_indicators": "gjzb", "special_indicators": "zxzb"}}},
	},
	"zyhub.get_forex_quote": {
		Direct: map[string]string{"symbol": "symbol"},
	},
	"zyhub.get_fund_asset_allocation": {
		Direct: map[string]string{"symbol": "symbol"},
	},
	"zyhub.get_fund_industry_allocation": {
		Direct: map[string]string{"symbol": "symbol"},
	},
	"zyhub.get_fund_manager": {
		Direct: map[string]string{"pscode": "managerCode"},
	},
	"zyhub.get_fund_metrics": {
		Direct: map[string]string{"symbol": "symbol"},
	},
	"zyhub.get_fund_net_values": {
		Direct: map[string]string{"symbol": "symbol"},
	},
	"zyhub.get_fund_profile": {
		Direct: map[string]string{"symbol": "symbol"},
	},
	"zyhub.get_fund_returns": {
		Direct: map[string]string{"symbol": "symbol"},
	},
	"zyhub.get_fund_stock_holdings": {
		Direct: map[string]string{"num": "pageSize", "page": "page", "symbol": "symbol"},
	},
	"zyhub.get_futures_quote": {
		Direct: map[string]string{"symbol": "symbol"},
		Enum:   map[string]zyhubEnumMapping{"market": {Field: "market", Values: map[string]string{"domestic": "gn", "financial": "cff", "global": "global"}}},
	},
	"zyhub.get_intraday_kline": {
		Direct: map[string]string{"datalen": "limit", "scale": "intervalMinutes", "symbol": "symbol"},
	},
	"zyhub.get_major_events": {
		Direct: map[string]string{"pageSize": "limit", "symbols": "symbol"},
		Enum:   map[string]zyhubEnumMapping{"market": {Field: "market", Values: map[string]string{"cn": "0", "hk": "1", "us": "2"}}},
	},
	"zyhub.get_margin_trading": {
		Direct: map[string]string{"num": "pageSize", "page": "page", "symbol": "symbol"},
	},
	"zyhub.get_news_article": {
		Direct: map[string]string{"docid": "documentId"},
	},
	"zyhub.get_revenue_composition": {
		Direct: map[string]string{"frDate": "reportDate", "paperCode": "symbol"},
	},
	"zyhub.get_sector_constituents": {
		Direct: map[string]string{"node": "sectorSymbol", "num": "pageSize", "page": "page", "sort": "sortBy"},
		Enum:   map[string]zyhubEnumMapping{"asc": {Field: "sortDirection", Values: map[string]string{"asc": "1", "desc": "0"}}},
		CSV:    map[string]string{"ret": "fields"},
		Flag:   map[string]string{"hcnew": "includeRecentStocks", "hnew": "includeNewStocks"},
	},
	"zyhub.get_stock_industry": {
		Direct: map[string]string{"symbol": "symbol"},
	},
	"zyhub.get_stock_quote": {
		Direct: map[string]string{"market": "market", "symbol": "symbol"},
	},
	"zyhub.get_valuation_history": {
		Direct: map[string]string{"symbol": "symbol"},
		Enum:   map[string]zyhubEnumMapping{"rank": {Field: "period", Values: map[string]string{"10y": "y10", "1y": "y1", "3y": "y3", "5y": "y5", "all": "all"}}, "type": {Field: "metric", Values: map[string]string{"dividend_yield": "gxl", "market_cap": "zsz", "pb": "sjl", "pcf": "sxl", "pe_ttm": "syl"}}},
	},
	"zyhub.list_consecutive_limit_up_stocks": {
		Direct: map[string]string{},
	},
	"zyhub.list_financial_report_dates": {
		Direct: map[string]string{"paperCode": "symbol"},
	},
	"zyhub.list_flash_news": {
		Direct: map[string]string{"id": "documentId", "num": "pageSize", "page": "page"},
		Enum:   map[string]zyhubEnumMapping{"type": {Field: "direction", Values: map[string]string{"after": "0", "before": "1"}}},
	},
	"zyhub.list_hot_stocks": {
		Direct: map[string]string{"market": "market", "num": "pageSize", "page": "page"},
		Enum:   map[string]zyhubEnumMapping{"type": {Field: "period", Values: map[string]string{"day": "d", "hour": "h"}}},
	},
	"zyhub.list_limit_up_stocks": {
		Direct: map[string]string{},
	},
	"zyhub.list_sector_rankings": {
		Direct: map[string]string{"num": "pageSize", "page": "page", "sort": "sortBy"},
		Enum:   map[string]zyhubEnumMapping{"asc": {Field: "sortDirection", Values: map[string]string{"asc": "1", "desc": "0"}}, "index_type": {Field: "sectorType", Values: map[string]string{"all": "", "concept": "gn", "region": "dy", "shenwan_level_1": "hy1", "shenwan_level_2": "hy", "shenwan_level_3": "hy3"}}},
	},
	"zyhub.list_stock_connect_holdings": {
		Direct: map[string]string{"num": "pageSize", "page": "page", "sort": "sortBy", "type": "channel"},
		Enum:   map[string]zyhubEnumMapping{"asc": {Field: "sortDirection", Values: map[string]string{"asc": "1", "desc": "0"}}},
	},
	"zyhub.list_strong_sectors": {
		Direct: map[string]string{},
		Enum:   map[string]zyhubEnumMapping{"bk": {Field: "sectorType", Values: map[string]string{"concept": "gn", "industry": "hy", "region": "dy"}}, "type": {Field: "boardGroup", Values: map[string]string{"all": "all", "growth": "ck", "other": "other"}}},
		Flag:   map[string]string{"isNotSt": "excludeSt"},
	},
	"zyhub.search_flash_news": {
		Direct: map[string]string{"num": "pageSize", "page": "page"},
		CSV:    map[string]string{"keyword": "keywords"},
	},
	"zyhub.search_news": {
		Direct: map[string]string{"num": "pageSize", "page": "page"},
		CSV:    map[string]string{"keyword": "keywords"},
	},
	"zyhub.search_stock_news": {
		Direct: map[string]string{"market": "market", "num": "pageSize", "page": "page", "symbol": "symbol"},
	},
	"zyhub.search_symbols": {
		Direct: map[string]string{"key": "query", "type": "marketTypes"},
		Fixed:  map[string]string{"format": "text", "num": "4"},
	},
}

func zyhubBuildQuery(action string, input map[string]any) map[string]string {
	mapping := zyhubQueryMappings[action]
	out := map[string]string{}
	for key, value := range mapping.Fixed {
		out[key] = value
	}
	for key, field := range mapping.Direct {
		if value, ok := input[field]; ok && value != nil {
			out[key] = providers.ProviderStringValue(value)
		}
	}
	for key, item := range mapping.Enum {
		if value, ok := input[item.Field]; ok && value != nil {
			if mapped, found := item.Values[providers.ProviderStringValue(value)]; found {
				out[key] = mapped
			}
		}
	}
	for key, field := range mapping.CSV {
		if value, ok := input[field]; ok && value != nil {
			if items, ok := value.([]any); ok {
				parts := make([]string, 0, len(items))
				for _, item := range items {
					parts = append(parts, providers.ProviderStringValue(item))
				}
				out[key] = strings.Join(parts, ",")
			} else {
				out[key] = providers.ProviderStringValue(value)
			}
		}
	}
	for key, field := range mapping.Flag {
		if value, ok := input[field].(bool); ok {
			if value {
				out[key] = "1"
			} else {
				out[key] = "0"
			}
		}
	}
	return out
}
