package finance

import (
	"context"
	"net/http"
	"net/url"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const surfAPIBaseURL = "https://api.asksurf.ai"

type surfParam struct {
	name  string
	in    string
	field string
}

type surfRoute struct {
	method string
	path   string
	body   bool
	params []surfParam
}

type surfExecutor struct {
	client  *http.Client
	baseURL string
}

func NewSurfExecutor() *surfExecutor {
	return &surfExecutor{client: http.DefaultClient, baseURL: surfAPIBaseURL}
}

func (e *surfExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Surf", providers.APIKeyHeader("Authorization", "Bearer "))
	if err != nil {
		return nil, err
	}
	action := strings.TrimPrefix(req.ActionID, "surf.")
	route, ok := surfRoutes[action]
	if !ok {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	pathname := route.path
	query := url.Values{}
	headers := map[string]string{auth.HeaderName: auth.HeaderValue, "accept": "application/json"}
	body := make(map[string]any, len(input))
	for key, value := range input {
		body[key] = value
	}
	for _, param := range route.params {
		value, present := input[param.field]
		delete(body, param.field)
		if !present || value == nil {
			continue
		}
		switch param.in {
		case "path":
			segment := providers.ProviderQueryString(value)
			if segment == "." || segment == ".." {
				return nil, contract.Errorf(contract.ErrInvalidInput, "%s must not be a dot path segment", param.field)
			}
			pathname = strings.Replace(pathname, "{"+param.name+"}", providers.JSEncode(segment), 1)
		case "header":
			headers[param.name] = providers.ProviderQueryString(value)
		default:
			if items, ok := value.([]any); ok {
				parts := make([]string, 0, len(items))
				for _, item := range items {
					parts = append(parts, providers.ProviderQueryString(item))
				}
				query.Set(param.name, strings.Join(parts, ","))
			} else {
				query.Set(param.name, providers.ProviderQueryString(value))
			}
		}
	}
	if action == "research" {
		body["stream"] = false
	}
	if route.body {
		headers["content-type"] = "application/json"
	}
	csv := action == "onchain_sql_job_results" && input["format"] == "csv"
	if csv {
		headers["accept"] = "text/csv"
	}
	callURL := e.baseURL + pathname
	if len(query) > 0 {
		callURL += "?" + query.Encode()
	}
	call := providers.ProviderCall{Method: strings.ToUpper(route.method), URL: callURL, Headers: headers}
	if route.body {
		call.Body = body
	}
	if csv {
		raw, status, err := providers.DoProviderCall(ctx, e.client, call)
		if err != nil {
			return nil, providers.ProviderRedactError(err, secret)
		}
		if status < 200 || status >= 300 {
			return nil, providers.ProviderRedactError(providers.ProviderUpstreamError(raw, status, secret, "Surf"), secret)
		}
		return map[string]any{"csv": string(raw)}, nil
	}
	raw, _, err := providers.ProviderRESTCall(ctx, e.client, call, "Surf", secret, true)
	if err != nil {
		return nil, err
	}
	payload, err := providers.ProviderJSONObjectExact(raw, "Surf response")
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	switch action {
	case "onchain_sql", "onchain_sql_job_create", "onchain_sql_job_get", "onchain_sql_job_cancel":
		data, _ := payload["data"].(map[string]any)
		jobID, _ := data["job_id"].(string)
		status, _ := data["status"].(string)
		if jobID != "" && status != "" {
			payload["job_id"] = jobID
			payload["status"] = status
		} else if action != "onchain_sql" {
			return nil, providers.ProviderRedactError(contract.Errorf(contract.ErrProviderRequest, "Surf SQL job response is missing job_id or status."), secret)
		}
	}
	return payload, nil
}

var surfRoutes = map[string]surfRoute{
	"credit_balance":                   {method: "GET", path: "/gateway/v1/me/credit-balance", body: false, params: []surfParam{}},
	"dex_token_price":                  {method: "GET", path: "/gateway/v1/dex/token/price", body: false, params: []surfParam{{"chain", "query", "chain"}, {"address", "query", "address"}, {"interval", "query", "interval"}, {"time_range", "query", "time_range"}, {"from", "query", "from"}, {"to", "query", "to"}}},
	"equity_balance_sheet":             {method: "GET", path: "/gateway/v1/equity/balance-sheet", body: false, params: []surfParam{{"symbol", "query", "symbol"}, {"period", "query", "period"}, {"end_date", "query", "end_date"}, {"limit", "query", "limit"}}},
	"equity_candles":                   {method: "GET", path: "/gateway/v1/equity/candles", body: false, params: []surfParam{{"symbol", "query", "symbol"}, {"interval", "query", "interval"}, {"interval_multiplier", "query", "interval_multiplier"}, {"start_date", "query", "start_date"}, {"end_date", "query", "end_date"}}},
	"equity_cash_flow":                 {method: "GET", path: "/gateway/v1/equity/cash-flow", body: false, params: []surfParam{{"symbol", "query", "symbol"}, {"period", "query", "period"}, {"end_date", "query", "end_date"}, {"limit", "query", "limit"}}},
	"equity_company_profile":           {method: "GET", path: "/gateway/v1/equity/profile", body: false, params: []surfParam{{"symbol", "query", "symbol"}}},
	"equity_etf_holdings":              {method: "GET", path: "/gateway/v1/equity/etf/holdings", body: false, params: []surfParam{{"symbol", "query", "symbol"}, {"as_of", "query", "as_of"}, {"asset_class", "query", "asset_class"}, {"limit", "query", "limit"}, {"offset", "query", "offset"}}},
	"equity_filings":                   {method: "GET", path: "/gateway/v1/equity/filings", body: false, params: []surfParam{{"symbol", "query", "symbol"}, {"limit", "query", "limit"}, {"offset", "query", "offset"}}},
	"equity_financial_metrics":         {method: "GET", path: "/gateway/v1/equity/metrics", body: false, params: []surfParam{{"symbol", "query", "symbol"}, {"period", "query", "period"}, {"end_date", "query", "end_date"}, {"limit", "query", "limit"}}},
	"equity_income_statement":          {method: "GET", path: "/gateway/v1/equity/income-statement", body: false, params: []surfParam{{"symbol", "query", "symbol"}, {"period", "query", "period"}, {"end_date", "query", "end_date"}, {"limit", "query", "limit"}}},
	"equity_latest_filings":            {method: "GET", path: "/gateway/v1/equity/latest-filings", body: false, params: []surfParam{{"limit", "query", "limit"}}},
	"equity_latest_financials":         {method: "GET", path: "/gateway/v1/equity/latest-financials", body: false, params: []surfParam{{"limit", "query", "limit"}, {"market_cap_min", "query", "market_cap_min"}}},
	"equity_listings":                  {method: "GET", path: "/gateway/v1/equity/listings", body: false, params: []surfParam{{"symbol", "query", "symbol"}, {"limit", "query", "limit"}, {"offset", "query", "offset"}}},
	"equity_meta":                      {method: "GET", path: "/gateway/v1/equity/meta", body: false, params: []surfParam{{"symbol", "query", "symbol"}, {"include_tokenized", "query", "include_tokenized"}}},
	"equity_overview":                  {method: "GET", path: "/gateway/v1/equity/overview", body: false, params: []surfParam{{"symbol", "query", "symbol"}, {"period", "query", "period"}, {"end_date", "query", "end_date"}, {"limit", "query", "limit"}}},
	"equity_segments":                  {method: "GET", path: "/gateway/v1/equity/segments", body: false, params: []surfParam{{"symbol", "query", "symbol"}, {"period", "query", "period"}, {"statement_type", "query", "statement_type"}, {"metric_code", "query", "metric_code"}, {"dimension_type", "query", "dimension_type"}, {"label", "query", "label"}, {"start_date", "query", "start_date"}, {"end_date", "query", "end_date"}, {"limit", "query", "limit"}, {"offset", "query", "offset"}}},
	"exchange_candles":                 {method: "GET", path: "/gateway/v1/exchange/candles", body: false, params: []surfParam{{"exchange", "query", "exchange"}, {"pair", "query", "pair"}, {"interval", "query", "interval"}, {"from", "query", "from"}, {"to", "query", "to"}, {"include_synthetic", "query", "include_synthetic"}, {"limit", "query", "limit"}, {"offset", "query", "offset"}}},
	"exchange_coverage":                {method: "GET", path: "/gateway/v1/exchange/coverage", body: false, params: []surfParam{{"exchange", "query", "exchange"}, {"q", "query", "q"}, {"quote", "query", "quote"}, {"type", "query", "type"}, {"status", "query", "status"}, {"data_status", "query", "data_status"}, {"sort_by", "query", "sort_by"}, {"order", "query", "order"}, {"limit", "query", "limit"}, {"offset", "query", "offset"}}},
	"exchange_depth":                   {method: "GET", path: "/gateway/v1/exchange/depth", body: false, params: []surfParam{{"pair", "query", "pair"}, {"type", "query", "type"}, {"limit", "query", "limit"}, {"exchange", "query", "exchange"}}},
	"exchange_funding_history":         {method: "GET", path: "/gateway/v1/exchange/funding-history", body: false, params: []surfParam{{"pair", "query", "pair"}, {"from", "query", "from"}, {"limit", "query", "limit"}, {"exchange", "query", "exchange"}}},
	"exchange_klines":                  {method: "GET", path: "/gateway/v1/exchange/klines", body: false, params: []surfParam{{"pair", "query", "pair"}, {"type", "query", "type"}, {"interval", "query", "interval"}, {"from", "query", "from"}, {"limit", "query", "limit"}, {"exchange", "query", "exchange"}}},
	"exchange_long_short_ratio":        {method: "GET", path: "/gateway/v1/exchange/long-short-ratio", body: false, params: []surfParam{{"pair", "query", "pair"}, {"interval", "query", "interval"}, {"from", "query", "from"}, {"limit", "query", "limit"}, {"exchange", "query", "exchange"}}},
	"exchange_markets":                 {method: "GET", path: "/gateway/v1/exchange/markets", body: false, params: []surfParam{{"exchange", "query", "exchange"}, {"type", "query", "type"}, {"base", "query", "base"}, {"quote", "query", "quote"}, {"search", "query", "search"}, {"limit", "query", "limit"}}},
	"exchange_perp":                    {method: "GET", path: "/gateway/v1/exchange/perp", body: false, params: []surfParam{{"pair", "query", "pair"}, {"fields", "query", "fields"}, {"exchange", "query", "exchange"}}},
	"exchange_price":                   {method: "GET", path: "/gateway/v1/exchange/price", body: false, params: []surfParam{{"pair", "query", "pair"}, {"type", "query", "type"}, {"exchange", "query", "exchange"}}},
	"fund_detail":                      {method: "GET", path: "/gateway/v1/fund/detail", body: false, params: []surfParam{{"id", "query", "id"}, {"q", "query", "q"}}},
	"fund_portfolio":                   {method: "GET", path: "/gateway/v1/fund/portfolio", body: false, params: []surfParam{{"id", "query", "id"}, {"q", "query", "q"}, {"limit", "query", "limit"}, {"offset", "query", "offset"}, {"is_lead", "query", "is_lead"}, {"invested_after", "query", "invested_after"}, {"invested_before", "query", "invested_before"}, {"sort_by", "query", "sort_by"}, {"order", "query", "order"}}},
	"fund_ranking":                     {method: "GET", path: "/gateway/v1/fund/ranking", body: false, params: []surfParam{{"metric", "query", "metric"}, {"limit", "query", "limit"}, {"offset", "query", "offset"}}},
	"hyperliquid_account":              {method: "GET", path: "/gateway/v1/hyperliquid/account", body: false, params: []surfParam{{"address", "query", "address"}}},
	"hyperliquid_candles":              {method: "GET", path: "/gateway/v1/hyperliquid/candles", body: false, params: []surfParam{{"symbol", "query", "symbol"}, {"interval", "query", "interval"}, {"from", "query", "from"}, {"to", "query", "to"}}},
	"hyperliquid_fills":                {method: "GET", path: "/gateway/v1/hyperliquid/fills", body: false, params: []surfParam{{"address", "query", "address"}, {"from", "query", "from"}, {"to", "query", "to"}, {"to_ms", "query", "to_ms"}, {"to_fill_id", "query", "to_fill_id"}, {"order", "query", "order"}, {"cursor", "query", "cursor"}, {"symbol", "query", "symbol"}, {"limit", "query", "limit"}}},
	"hyperliquid_leaderboard":          {method: "GET", path: "/gateway/v1/hyperliquid/leaderboard", body: false, params: []surfParam{{"time_range", "query", "time_range"}, {"sort_by", "query", "sort_by"}, {"min_trades", "query", "min_trades"}, {"min_days_active", "query", "min_days_active"}, {"min_account_age_days", "query", "min_account_age_days"}, {"min_human_score", "query", "min_human_score"}, {"dex", "query", "dex"}, {"limit", "query", "limit"}, {"offset", "query", "offset"}}},
	"hyperliquid_orders":               {method: "GET", path: "/gateway/v1/hyperliquid/orders", body: false, params: []surfParam{{"address", "query", "address"}, {"open_limit", "query", "open_limit"}, {"historical_limit", "query", "historical_limit"}}},
	"hyperliquid_performance":          {method: "GET", path: "/gateway/v1/hyperliquid/performance", body: false, params: []surfParam{{"address", "query", "address"}, {"dex", "query", "dex"}}},
	"hyperliquid_positions":            {method: "GET", path: "/gateway/v1/hyperliquid/positions", body: false, params: []surfParam{{"address", "query", "address"}, {"dex", "query", "dex"}}},
	"hyperliquid_trade_context":        {method: "GET", path: "/gateway/v1/hyperliquid/trades/context", body: false, params: []surfParam{{"address", "query", "address"}, {"symbol", "query", "symbol"}, {"direction", "query", "direction"}, {"open_time", "query", "open_time"}, {"close_time", "query", "close_time"}}},
	"hyperliquid_trades":               {method: "GET", path: "/gateway/v1/hyperliquid/trades", body: false, params: []surfParam{{"address", "query", "address"}, {"symbol", "query", "symbol"}, {"direction", "query", "direction"}, {"dex", "query", "dex"}, {"from", "query", "from"}, {"to", "query", "to"}, {"cursor", "query", "cursor"}, {"limit", "query", "limit"}}},
	"hyperliquid_trades_aggregate":     {method: "GET", path: "/gateway/v1/hyperliquid/trades/aggregate", body: false, params: []surfParam{{"address", "query", "address"}, {"group_by", "query", "group_by"}, {"from", "query", "from"}, {"to", "query", "to"}, {"dex", "query", "dex"}, {"fill_gaps", "query", "fill_gaps"}}},
	"kalshi_events":                    {method: "GET", path: "/gateway/v1/prediction-market/kalshi/events", body: false, params: []surfParam{{"event_ticker", "query", "event_ticker"}, {"limit", "query", "limit"}, {"offset", "query", "offset"}}},
	"kalshi_markets":                   {method: "GET", path: "/gateway/v1/prediction-market/kalshi/markets", body: false, params: []surfParam{{"market_ticker", "query", "market_ticker"}, {"limit", "query", "limit"}, {"offset", "query", "offset"}}},
	"kalshi_open_interest":             {method: "GET", path: "/gateway/v1/prediction-market/kalshi/open-interest", body: false, params: []surfParam{{"ticker", "query", "ticker"}, {"time_range", "query", "time_range"}}},
	"kalshi_orderbooks":                {method: "GET", path: "/gateway/v1/prediction-market/kalshi/orderbooks", body: false, params: []surfParam{{"ticker", "query", "ticker"}, {"start_time", "query", "start_time"}, {"end_time", "query", "end_time"}, {"limit", "query", "limit"}, {"pagination_key", "query", "pagination_key"}}},
	"kalshi_prices":                    {method: "GET", path: "/gateway/v1/prediction-market/kalshi/prices", body: false, params: []surfParam{{"ticker", "query", "ticker"}, {"time_range", "query", "time_range"}, {"interval", "query", "interval"}}},
	"kalshi_trades":                    {method: "GET", path: "/gateway/v1/prediction-market/kalshi/trades", body: false, params: []surfParam{{"ticker", "query", "ticker"}, {"taker_side", "query", "taker_side"}, {"min_amount", "query", "min_amount"}, {"from", "query", "from"}, {"to", "query", "to"}, {"sort_by", "query", "sort_by"}, {"order", "query", "order"}, {"limit", "query", "limit"}, {"offset", "query", "offset"}}},
	"kalshi_volumes":                   {method: "GET", path: "/gateway/v1/prediction-market/kalshi/volumes", body: false, params: []surfParam{{"ticker", "query", "ticker"}, {"time_range", "query", "time_range"}}},
	"listing":                          {method: "GET", path: "/gateway/v1/market/listing", body: false, params: []surfParam{{"from", "query", "from"}, {"to", "query", "to"}, {"symbol", "query", "symbol"}, {"exchange", "query", "exchange"}, {"product", "query", "product"}, {"type", "query", "type"}, {"limit", "query", "limit"}, {"offset", "query", "offset"}}},
	"market_etf":                       {method: "GET", path: "/gateway/v1/market/etf", body: false, params: []surfParam{{"symbol", "query", "symbol"}, {"sort_by", "query", "sort_by"}, {"order", "query", "order"}, {"from", "query", "from"}, {"to", "query", "to"}}},
	"market_exchange_flow_exchanges":   {method: "GET", path: "/gateway/v1/market/exchange-flow/exchanges", body: false, params: []surfParam{{"symbol", "query", "symbol"}, {"limit", "query", "limit"}, {"offset", "query", "offset"}}},
	"market_fear_greed":                {method: "GET", path: "/gateway/v1/market/fear-greed", body: false, params: []surfParam{{"from", "query", "from"}, {"to", "query", "to"}}},
	"market_futures":                   {method: "GET", path: "/gateway/v1/market/futures", body: false, params: []surfParam{{"sort_by", "query", "sort_by"}, {"order", "query", "order"}}},
	"market_liquidation_chart":         {method: "GET", path: "/gateway/v1/market/liquidation/chart", body: false, params: []surfParam{{"symbol", "query", "symbol"}, {"interval", "query", "interval"}, {"exchange", "query", "exchange"}, {"limit", "query", "limit"}, {"from", "query", "from"}, {"to", "query", "to"}}},
	"market_liquidation_exchange_list": {method: "GET", path: "/gateway/v1/market/liquidation/exchange-list", body: false, params: []surfParam{{"symbol", "query", "symbol"}, {"time_range", "query", "time_range"}, {"sort_by", "query", "sort_by"}, {"order", "query", "order"}}},
	"market_liquidation_order":         {method: "GET", path: "/gateway/v1/market/liquidation/order", body: false, params: []surfParam{{"exchange", "query", "exchange"}, {"symbol", "query", "symbol"}, {"min_amount", "query", "min_amount"}, {"side", "query", "side"}, {"sort_by", "query", "sort_by"}, {"order", "query", "order"}, {"limit", "query", "limit"}, {"offset", "query", "offset"}, {"from", "query", "from"}, {"to", "query", "to"}}},
	"market_onchain_indicator":         {method: "GET", path: "/gateway/v1/market/onchain-indicator", body: false, params: []surfParam{{"symbol", "query", "symbol"}, {"metric", "query", "metric"}, {"granularity", "query", "granularity"}, {"from", "query", "from"}, {"to", "query", "to"}, {"exchange", "query", "exchange"}}},
	"market_options":                   {method: "GET", path: "/gateway/v1/market/options", body: false, params: []surfParam{{"symbol", "query", "symbol"}, {"sort_by", "query", "sort_by"}, {"order", "query", "order"}}},
	"market_price":                     {method: "GET", path: "/gateway/v1/market/price", body: false, params: []surfParam{{"symbol", "query", "symbol"}, {"time_range", "query", "time_range"}, {"from", "query", "from"}, {"to", "query", "to"}, {"currency", "query", "currency"}}},
	"market_price_indicator":           {method: "GET", path: "/gateway/v1/market/price-indicator", body: false, params: []surfParam{{"indicator", "query", "indicator"}, {"symbol", "query", "symbol"}, {"interval", "query", "interval"}, {"exchange", "query", "exchange"}, {"from", "query", "from"}, {"to", "query", "to"}, {"options", "query", "options"}}},
	"market_public_sale":               {method: "GET", path: "/gateway/v1/market/public-sale", body: false, params: []surfParam{{"id", "query", "id"}, {"q", "query", "q"}}},
	"market_ranking":                   {method: "GET", path: "/gateway/v1/market/ranking", body: false, params: []surfParam{{"sort_by", "query", "sort_by"}, {"order", "query", "order"}, {"category", "query", "category"}, {"limit", "query", "limit"}, {"offset", "query", "offset"}}},
	"market_tge":                       {method: "GET", path: "/gateway/v1/market/tge", body: false, params: []surfParam{{"id", "query", "id"}, {"q", "query", "q"}}},
	"matching_market_daily":            {method: "GET", path: "/gateway/v1/prediction-market/matching/daily", body: false, params: []surfParam{{"polymarket_condition_id", "query", "polymarket_condition_id"}, {"kalshi_market_ticker", "query", "kalshi_market_ticker"}, {"time_range", "query", "time_range"}, {"limit", "query", "limit"}, {"offset", "query", "offset"}}},
	"matching_market_pairs":            {method: "GET", path: "/gateway/v1/prediction-market/matching/pairs", body: false, params: []surfParam{{"category", "query", "category"}, {"match_type", "query", "match_type"}, {"active_only", "query", "active_only"}, {"min_confidence", "query", "min_confidence"}, {"polymarket_condition_id", "query", "polymarket_condition_id"}, {"kalshi_market_ticker", "query", "kalshi_market_ticker"}, {"sort_by", "query", "sort_by"}, {"order", "query", "order"}, {"limit", "query", "limit"}, {"offset", "query", "offset"}}},
	"news_detail":                      {method: "GET", path: "/gateway/v1/news/detail", body: false, params: []surfParam{{"id", "query", "id"}}},
	"news_feed":                        {method: "GET", path: "/gateway/v1/news/feed", body: false, params: []surfParam{{"source", "query", "source"}, {"project", "query", "project"}, {"from", "query", "from"}, {"to", "query", "to"}, {"sort_by", "query", "sort_by"}, {"limit", "query", "limit"}, {"offset", "query", "offset"}}},
	"onchain_bridge_ranking":           {method: "GET", path: "/gateway/v1/onchain/bridge/ranking", body: false, params: []surfParam{{"time_range", "query", "time_range"}, {"limit", "query", "limit"}, {"offset", "query", "offset"}}},
	"onchain_dex_activity":             {method: "GET", path: "/gateway/v1/onchain/dex/activity", body: false, params: []surfParam{{"chain", "query", "chain"}, {"project", "query", "project"}, {"address", "query", "address"}, {"time_range", "query", "time_range"}, {"from", "query", "from"}, {"to", "query", "to"}, {"group_by", "query", "group_by"}}},
	"onchain_gas_price":                {method: "GET", path: "/gateway/v1/onchain/gas-price", body: false, params: []surfParam{{"chain", "query", "chain"}}},
	"onchain_schema":                   {method: "GET", path: "/gateway/v1/onchain/schema", body: false, params: []surfParam{{"table", "query", "table"}}},
	"onchain_sql":                      {method: "POST", path: "/gateway/v1/onchain/sql", body: true, params: []surfParam{{"Prefer", "header", "prefer"}, {"Idempotency-Key", "header", "idempotency_key"}}},
	"onchain_sql_job_cancel":           {method: "DELETE", path: "/gateway/v1/onchain/sql/jobs/{job_id}", body: false, params: []surfParam{{"job_id", "path", "job_id"}}},
	"onchain_sql_job_create":           {method: "POST", path: "/gateway/v1/onchain/sql/jobs", body: true, params: []surfParam{{"Idempotency-Key", "header", "idempotency_key"}}},
	"onchain_sql_job_get":              {method: "GET", path: "/gateway/v1/onchain/sql/jobs/{job_id}", body: false, params: []surfParam{{"job_id", "path", "job_id"}}},
	"onchain_sql_job_results":          {method: "GET", path: "/gateway/v1/onchain/sql/jobs/{job_id}/results", body: false, params: []surfParam{{"job_id", "path", "job_id"}, {"format", "query", "format"}}},
	"onchain_sql_preflight":            {method: "POST", path: "/gateway/v1/onchain/sql/preflight", body: true, params: []surfParam{}},
	"onchain_structured_query":         {method: "POST", path: "/gateway/v1/onchain/query", body: true, params: []surfParam{}},
	"onchain_tx":                       {method: "GET", path: "/gateway/v1/onchain/tx", body: false, params: []surfParam{{"hash", "query", "hash"}, {"chain", "query", "chain"}, {"include", "query", "include"}}},
	"onchain_yield_ranking":            {method: "GET", path: "/gateway/v1/onchain/yield/ranking", body: false, params: []surfParam{{"project", "query", "project"}, {"sort_by", "query", "sort_by"}, {"order", "query", "order"}, {"limit", "query", "limit"}, {"offset", "query", "offset"}}},
	"polymarket_events":                {method: "GET", path: "/gateway/v1/prediction-market/polymarket/events", body: false, params: []surfParam{{"event_slug", "query", "event_slug"}, {"limit", "query", "limit"}, {"offset", "query", "offset"}}},
	"polymarket_leaderboard":           {method: "GET", path: "/gateway/v1/prediction-market/polymarket/leaderboard", body: false, params: []surfParam{{"sort_by", "query", "sort_by"}, {"order", "query", "order"}, {"limit", "query", "limit"}, {"offset", "query", "offset"}}},
	"polymarket_markets":               {method: "GET", path: "/gateway/v1/prediction-market/polymarket/markets", body: false, params: []surfParam{{"market_slug", "query", "market_slug"}, {"limit", "query", "limit"}, {"offset", "query", "offset"}}},
	"polymarket_open_interest":         {method: "GET", path: "/gateway/v1/prediction-market/polymarket/open-interest", body: false, params: []surfParam{{"condition_id", "query", "condition_id"}, {"time_range", "query", "time_range"}}},
	"polymarket_orderbooks":            {method: "GET", path: "/gateway/v1/prediction-market/polymarket/orderbooks", body: false, params: []surfParam{{"token_id", "query", "token_id"}, {"start_time", "query", "start_time"}, {"end_time", "query", "end_time"}, {"limit", "query", "limit"}, {"pagination_key", "query", "pagination_key"}}},
	"polymarket_positions":             {method: "GET", path: "/gateway/v1/prediction-market/polymarket/positions", body: false, params: []surfParam{{"address", "query", "address"}, {"limit", "query", "limit"}, {"offset", "query", "offset"}}},
	"polymarket_price_ohlcv":           {method: "GET", path: "/gateway/v1/prediction-market/polymarket/price-ohlcv/{condition_id}", body: false, params: []surfParam{{"condition_id", "path", "condition_id"}, {"start_time", "query", "start_time"}, {"end_time", "query", "end_time"}, {"interval", "query", "interval"}}},
	"polymarket_prices":                {method: "GET", path: "/gateway/v1/prediction-market/polymarket/prices", body: false, params: []surfParam{{"condition_id", "query", "condition_id"}, {"time_range", "query", "time_range"}, {"interval", "query", "interval"}}},
	"polymarket_smart_money":           {method: "GET", path: "/gateway/v1/prediction-market/polymarket/smart-money", body: false, params: []surfParam{{"view", "query", "view"}, {"condition_id", "query", "condition_id"}, {"category", "query", "category"}, {"direction", "query", "direction"}, {"whale_tier", "query", "whale_tier"}, {"from", "query", "from"}, {"to", "query", "to"}, {"sort_by", "query", "sort_by"}, {"order", "query", "order"}, {"limit", "query", "limit"}, {"offset", "query", "offset"}}},
	"polymarket_trades":                {method: "GET", path: "/gateway/v1/prediction-market/polymarket/trades", body: false, params: []surfParam{{"condition_id", "query", "condition_id"}, {"address", "query", "address"}, {"type", "query", "type"}, {"outcome_label", "query", "outcome_label"}, {"min_amount", "query", "min_amount"}, {"from", "query", "from"}, {"to", "query", "to"}, {"sort_by", "query", "sort_by"}, {"limit", "query", "limit"}, {"offset", "query", "offset"}}},
	"polymarket_volume_split":          {method: "GET", path: "/gateway/v1/prediction-market/polymarket/volume-split/{condition_id}", body: false, params: []surfParam{{"condition_id", "path", "condition_id"}, {"granularity", "query", "granularity"}, {"start_time", "query", "start_time"}, {"end_time", "query", "end_time"}}},
	"polymarket_volumes":               {method: "GET", path: "/gateway/v1/prediction-market/polymarket/volumes", body: false, params: []surfParam{{"condition_id", "query", "condition_id"}, {"token_id", "query", "token_id"}, {"time_range", "query", "time_range"}, {"interval", "query", "interval"}, {"granularity", "query", "granularity"}, {"start_time", "query", "start_time"}, {"end_time", "query", "end_time"}}},
	"portfolio_wallets":                {method: "GET", path: "/gateway/v1/portfolio/wallets", body: false, params: []surfParam{}},
	"prediction_market_analytics":      {method: "GET", path: "/gateway/v1/prediction-market/analytics", body: false, params: []surfParam{{"category", "query", "category"}, {"platform", "query", "platform"}, {"time_range", "query", "time_range"}, {"top_n", "query", "top_n"}, {"sort_by", "query", "sort_by"}, {"order", "query", "order"}, {"limit", "query", "limit"}, {"offset", "query", "offset"}}},
	"prediction_market_correlations":   {method: "GET", path: "/gateway/v1/prediction-market/correlations", body: false, params: []surfParam{{"category", "query", "category"}, {"condition_id", "query", "condition_id"}, {"min_correlation", "query", "min_correlation"}, {"limit", "query", "limit"}, {"offset", "query", "offset"}}},
	"project_ai_news":                  {method: "GET", path: "/gateway/v1/project/ai-news", body: false, params: []surfParam{{"id", "query", "id"}, {"q", "query", "q"}, {"limit", "query", "limit"}, {"offset", "query", "offset"}, {"lang", "query", "lang"}}},
	"project_defi_metrics":             {method: "GET", path: "/gateway/v1/project/defi/metrics", body: false, params: []surfParam{{"id", "query", "id"}, {"q", "query", "q"}, {"metric", "query", "metric"}, {"from", "query", "from"}, {"to", "query", "to"}, {"chain", "query", "chain"}, {"limit", "query", "limit"}, {"offset", "query", "offset"}}},
	"project_defi_ranking":             {method: "GET", path: "/gateway/v1/project/defi/ranking", body: false, params: []surfParam{{"metric", "query", "metric"}, {"limit", "query", "limit"}, {"offset", "query", "offset"}}},
	"project_detail":                   {method: "GET", path: "/gateway/v1/project/detail", body: false, params: []surfParam{{"id", "query", "id"}, {"x_id", "query", "x_id"}, {"handle", "query", "handle"}, {"q", "query", "q"}, {"fields", "query", "fields"}}},
	"project_pulse":                    {method: "GET", path: "/gateway/v1/project/pulse", body: false, params: []surfParam{{"id", "query", "id"}, {"q", "query", "q"}, {"limit", "query", "limit"}, {"offset", "query", "offset"}, {"lang", "query", "lang"}}},
	"research":                         {method: "POST", path: "/gateway/v1/responses", body: true, params: []surfParam{}},
	"search_airdrop":                   {method: "GET", path: "/gateway/v1/search/airdrop", body: false, params: []surfParam{{"q", "query", "q"}, {"phase", "query", "phase"}, {"reward_type", "query", "reward_type"}, {"task_type", "query", "task_type"}, {"has_open", "query", "has_open"}, {"sort_by", "query", "sort_by"}, {"order", "query", "order"}, {"limit", "query", "limit"}, {"offset", "query", "offset"}, {"include_tasks", "query", "include_tasks"}}},
	"search_airdrop_activities":        {method: "GET", path: "/gateway/v1/search/airdrop/activities", body: false, params: []surfParam{{"limit", "query", "limit"}, {"offset", "query", "offset"}}},
	"search_events":                    {method: "GET", path: "/gateway/v1/search/events", body: false, params: []surfParam{{"id", "query", "id"}, {"q", "query", "q"}, {"type", "query", "type"}, {"limit", "query", "limit"}, {"offset", "query", "offset"}}},
	"search_fund":                      {method: "GET", path: "/gateway/v1/search/fund", body: false, params: []surfParam{{"q", "query", "q"}, {"limit", "query", "limit"}, {"offset", "query", "offset"}}},
	"search_fundraising":               {method: "GET", path: "/gateway/v1/search/fundraising", body: false, params: []surfParam{{"q", "query", "q"}, {"from", "query", "from"}, {"to", "query", "to"}, {"source", "query", "source"}, {"lang", "query", "lang"}, {"min_importance", "query", "min_importance"}, {"sort_by", "query", "sort_by"}, {"order", "query", "order"}, {"limit", "query", "limit"}, {"offset", "query", "offset"}}},
	"search_news":                      {method: "GET", path: "/gateway/v1/search/news", body: false, params: []surfParam{{"q", "query", "q"}, {"limit", "query", "limit"}, {"offset", "query", "offset"}}},
	"search_prediction_market":         {method: "GET", path: "/gateway/v1/search/prediction-market", body: false, params: []surfParam{{"condition_id", "query", "condition_id"}, {"market_ticker", "query", "market_ticker"}, {"platform", "query", "platform"}, {"category", "query", "category"}, {"status", "query", "status"}, {"sort_by", "query", "sort_by"}, {"order", "query", "order"}, {"smart_money", "query", "smart_money"}, {"q", "query", "q"}, {"limit", "query", "limit"}, {"offset", "query", "offset"}}},
	"search_project":                   {method: "GET", path: "/gateway/v1/search/project", body: false, params: []surfParam{{"q", "query", "q"}, {"limit", "query", "limit"}, {"offset", "query", "offset"}}},
	"search_token":                     {method: "GET", path: "/gateway/v1/search/token", body: false, params: []surfParam{{"q", "query", "q"}, {"chain", "query", "chain"}, {"limit", "query", "limit"}, {"offset", "query", "offset"}}},
	"search_wallet":                    {method: "GET", path: "/gateway/v1/search/wallet", body: false, params: []surfParam{{"q", "query", "q"}, {"limit", "query", "limit"}, {"offset", "query", "offset"}}},
	"search_web":                       {method: "GET", path: "/gateway/v1/search/web", body: false, params: []surfParam{{"q", "query", "q"}, {"limit", "query", "limit"}, {"offset", "query", "offset"}, {"site", "query", "site"}, {"include_content", "query", "include_content"}}},
	"signal_detail":                    {method: "GET", path: "/gateway/v1/heatscore/detail", body: false, params: []surfParam{{"id", "query", "id"}, {"project_slug", "query", "project_slug"}, {"time_range", "query", "time_range"}}},
	"signal_projects":                  {method: "GET", path: "/gateway/v1/heatscore/projects", body: false, params: []surfParam{{"time_range", "query", "time_range"}, {"limit", "query", "limit"}, {"offset", "query", "offset"}}},
	"signal_token_of_the_day":          {method: "GET", path: "/gateway/v1/heatscore/token-of-the-day", body: false, params: []surfParam{{"limit", "query", "limit"}, {"offset", "query", "offset"}}},
	"signal_token_of_week":             {method: "GET", path: "/gateway/v1/heatscore/token-of-week", body: false, params: []surfParam{{"limit", "query", "limit"}, {"offset", "query", "offset"}}},
	"social_mindshare":                 {method: "GET", path: "/gateway/v1/social/mindshare", body: false, params: []surfParam{{"id", "query", "id"}, {"q", "query", "q"}, {"interval", "query", "interval"}, {"from", "query", "from"}, {"to", "query", "to"}, {"include_tag_percents", "query", "include_tag_percents"}, {"source", "query", "source"}}},
	"token_dex_trades":                 {method: "GET", path: "/gateway/v1/token/dex-trades", body: false, params: []surfParam{{"address", "query", "address"}, {"chain", "query", "chain"}, {"limit", "query", "limit"}, {"offset", "query", "offset"}, {"include", "query", "include"}}},
	"token_holders":                    {method: "GET", path: "/gateway/v1/token/holders", body: false, params: []surfParam{{"address", "query", "address"}, {"chain", "query", "chain"}, {"limit", "query", "limit"}, {"offset", "query", "offset"}, {"include", "query", "include"}}},
	"token_tokenomics":                 {method: "GET", path: "/gateway/v1/token/tokenomics", body: false, params: []surfParam{{"id", "query", "id"}, {"symbol", "query", "symbol"}, {"from", "query", "from"}, {"to", "query", "to"}}},
	"token_transfer_counterparties":    {method: "GET", path: "/gateway/v1/token/transfer-counterparties", body: false, params: []surfParam{{"address", "query", "address"}, {"chain", "query", "chain"}, {"direction", "query", "direction"}, {"metric", "query", "metric"}, {"time_range", "query", "time_range"}, {"limit", "query", "limit"}, {"offset", "query", "offset"}, {"include", "query", "include"}, {"exclude_labels", "query", "exclude_labels"}}},
	"token_transfer_stats":             {method: "GET", path: "/gateway/v1/token/transfer-stats", body: false, params: []surfParam{{"address", "query", "address"}, {"chain", "query", "chain"}, {"time_range", "query", "time_range"}, {"include", "query", "include"}}},
	"token_transfers":                  {method: "GET", path: "/gateway/v1/token/transfers", body: false, params: []surfParam{{"address", "query", "address"}, {"chain", "query", "chain"}, {"from", "query", "from"}, {"to", "query", "to"}, {"limit", "query", "limit"}, {"offset", "query", "offset"}, {"include", "query", "include"}}},
	"wallet_detail":                    {method: "GET", path: "/gateway/v1/wallet/detail", body: false, params: []surfParam{{"address", "query", "address"}, {"chain", "query", "chain"}, {"fields", "query", "fields"}}},
	"wallet_history":                   {method: "GET", path: "/gateway/v1/wallet/history", body: false, params: []surfParam{{"address", "query", "address"}, {"chain", "query", "chain"}, {"limit", "query", "limit"}, {"offset", "query", "offset"}, {"before", "query", "before"}, {"sort_by", "query", "sort_by"}, {"order", "query", "order"}, {"include", "query", "include"}}},
	"wallet_labels_batch":              {method: "GET", path: "/gateway/v1/wallet/labels/batch", body: false, params: []surfParam{{"addresses", "query", "addresses"}}},
	"wallet_net_worth":                 {method: "GET", path: "/gateway/v1/wallet/net-worth", body: false, params: []surfParam{{"address", "query", "address"}}},
	"wallet_protocols":                 {method: "GET", path: "/gateway/v1/wallet/protocols", body: false, params: []surfParam{{"address", "query", "address"}, {"limit", "query", "limit"}, {"offset", "query", "offset"}}},
	"wallet_transfers":                 {method: "GET", path: "/gateway/v1/wallet/transfers", body: false, params: []surfParam{{"address", "query", "address"}, {"chain", "query", "chain"}, {"flow", "query", "flow"}, {"token", "query", "token"}, {"limit", "query", "limit"}, {"offset", "query", "offset"}, {"include", "query", "include"}}},
	"web_fetch":                        {method: "GET", path: "/gateway/v1/web/fetch", body: false, params: []surfParam{{"url", "query", "url"}, {"target_selector", "query", "target_selector"}, {"remove_selector", "query", "remove_selector"}, {"wait_for_selector", "query", "wait_for_selector"}, {"timeout", "query", "timeout"}}},
	"x_tweets":                         {method: "GET", path: "/gateway/v1/x/tweets", body: false, params: []surfParam{{"ids", "query", "ids"}}},
}
