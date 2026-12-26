package finance

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const polygonIOAPIBaseURL = "https://api.massive.com"

type polygonIOExecutor struct {
	client  *http.Client
	baseURL string
}

func NewPolygonIOExecutor() *polygonIOExecutor {
	return &polygonIOExecutor{client: http.DefaultClient, baseURL: polygonIOAPIBaseURL}
}

type polygonIOMode string

const (
	polygonIOModeList        polygonIOMode = "list"
	polygonIOModeResult      polygonIOMode = "result"
	polygonIOModePagedResult polygonIOMode = "pagedResult"
	polygonIOModeBase        polygonIOMode = "base"
)

func (e *polygonIOExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Polygon.io", providers.APIKeyQuery("apiKey"))
	if err != nil {
		return nil, err
	}
	path, query, mode, err := polygonIORequest(req.ActionID, req.Input)
	if err != nil {
		return nil, err
	}
	query.Set(auth.QueryName, auth.QueryValue)
	target := e.baseURL + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	call := providers.ProviderCall{Method: http.MethodGet, URL: target}
	raw, _, err := providers.ProviderRESTCall(ctx, e.client, call, "Polygon.io", secret, false)
	if err != nil {
		return nil, err
	}
	value, err := providers.ProviderJSONValue(raw)
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	return polygonIONormalize(mode, req.ActionID, value), nil
}

func polygonIORequest(action string, input map[string]any) (string, url.Values, polygonIOMode, error) {
	query := url.Values{}
	name := strings.TrimPrefix(action, "polygon_io.")
	switch name {
	case "list_tickers":
		polygonIOQueryStrings(query, input, map[string]string{
			"ticker": "ticker", "type": "type", "market": "market", "exchange": "exchange",
			"cusip": "cusip", "cik": "cik", "date": "date", "search": "search",
			"tickerGte": "ticker.gte", "tickerGt": "ticker.gt",
			"tickerLte": "ticker.lte", "tickerLt": "ticker.lt",
			"order": "order", "sort": "sort", "cursor": "cursor",
		})
		if err := polygonIOQueryBool(query, input, "active", "active"); err != nil {
			return "", nil, "", err
		}
		if err := polygonIOQueryInt(query, input, "limit", "limit", 1); err != nil {
			return "", nil, "", err
		}
		if err := polygonIOEnum(input, "order", "asc", "desc"); err != nil {
			return "", nil, "", err
		}
		return "/v3/reference/tickers", query, polygonIOModeBase, nil
	case "get_ticker_details":
		ticker, err := providers.ProviderInputString(input, "ticker")
		if err != nil {
			return "", nil, "", err
		}
		polygonIOQueryStrings(query, input, map[string]string{"date": "date"})
		return "/v3/reference/tickers/" + providers.JSEncode(ticker), query, polygonIOModeBase, nil
	case "get_previous_day_bar":
		ticker, err := providers.ProviderInputString(input, "ticker")
		if err != nil {
			return "", nil, "", err
		}
		if err := polygonIOQueryBool(query, input, "adjusted", "adjusted"); err != nil {
			return "", nil, "", err
		}
		return "/v2/aggs/ticker/" + providers.JSEncode(ticker) + "/prev", query, polygonIOModeBase, nil
	case "get_aggregate_bars":
		ticker, err := providers.ProviderInputString(input, "ticker")
		if err != nil {
			return "", nil, "", err
		}
		multiplier, err := providers.ProviderPositiveInt(input, "multiplier")
		if err != nil {
			return "", nil, "", err
		}
		timespan, err := providers.ProviderInputString(input, "timespan")
		if err != nil {
			return "", nil, "", err
		}
		if err := polygonIOEnum(input, "timespan", "second", "minute", "hour", "day", "week", "month", "quarter", "year"); err != nil {
			return "", nil, "", err
		}
		from, err := providers.ProviderInputString(input, "from")
		if err != nil {
			return "", nil, "", err
		}
		to, err := providers.ProviderInputString(input, "to")
		if err != nil {
			return "", nil, "", err
		}
		if err := polygonIOQueryBool(query, input, "adjusted", "adjusted"); err != nil {
			return "", nil, "", err
		}
		polygonIOQueryStrings(query, input, map[string]string{"sort": "sort"})
		if err := polygonIOEnum(input, "sort", "asc", "desc"); err != nil {
			return "", nil, "", err
		}
		if err := polygonIOQueryInt(query, input, "limit", "limit", 1); err != nil {
			return "", nil, "", err
		}
		path := "/v2/aggs/ticker/" + providers.JSEncode(ticker) + "/range/" + strconv.Itoa(multiplier) + "/" +
			providers.JSEncode(timespan) + "/" + providers.JSEncode(from) + "/" + providers.JSEncode(to)
		return path, query, polygonIOModeBase, nil
	case "list_exchanges":
		polygonIOQueryStrings(query, input, map[string]string{"assetClass": "asset_class", "locale": "locale"})
		return "/v3/reference/exchanges", query, polygonIOModeBase, nil
	case "list_ticker_types":
		polygonIOQueryStrings(query, input, map[string]string{"assetClass": "asset_class", "locale": "locale"})
		return "/v3/reference/tickers/types", query, polygonIOModeBase, nil
	case "get_market_status":
		return "/v1/marketstatus/now", query, polygonIOModeBase, nil
	case "list_related_tickers":
		ticker, err := providers.ProviderInputString(input, "ticker")
		if err != nil {
			return "", nil, "", err
		}
		return "/v1/related-companies/" + providers.JSEncode(ticker), query, polygonIOModeList, nil
	case "get_daily_open_close":
		ticker, err := providers.ProviderInputString(input, "ticker")
		if err != nil {
			return "", nil, "", err
		}
		date, err := providers.ProviderInputString(input, "date")
		if err != nil {
			return "", nil, "", err
		}
		if err := polygonIOQueryBool(query, input, "adjusted", "adjusted"); err != nil {
			return "", nil, "", err
		}
		return "/v1/open-close/" + providers.JSEncode(ticker) + "/" + providers.JSEncode(date), query, polygonIOModeResult, nil
	case "get_stock_snapshot":
		ticker, err := providers.ProviderInputString(input, "ticker")
		if err != nil {
			return "", nil, "", err
		}
		return "/v2/snapshot/locale/us/markets/stocks/tickers/" + providers.JSEncode(ticker), query, polygonIOModeResult, nil
	case "get_unified_snapshot":
		tickers, err := polygonIORequiredCSV(input, "tickers")
		if err != nil {
			return "", nil, "", err
		}
		query.Set("ticker.any_of", tickers)
		polygonIOQueryStrings(query, input, map[string]string{"assetType": "type"})
		if err := polygonIOEnum(input, "assetType", "stocks", "options", "fx", "crypto", "indices"); err != nil {
			return "", nil, "", err
		}
		if err := polygonIOPagingQuery(query, input); err != nil {
			return "", nil, "", err
		}
		return "/v3/snapshot", query, polygonIOModeList, nil
	case "get_stock_movers":
		direction, err := providers.ProviderInputString(input, "direction")
		if err != nil {
			return "", nil, "", err
		}
		if err := polygonIOEnum(input, "direction", "gainers", "losers"); err != nil {
			return "", nil, "", err
		}
		return "/v2/snapshot/locale/us/markets/stocks/" + providers.JSEncode(direction), query, polygonIOModeList, nil
	case "list_trades":
		ticker, err := providers.ProviderInputString(input, "ticker")
		if err != nil {
			return "", nil, "", err
		}
		if err := polygonIOTimestampQuery(query, input); err != nil {
			return "", nil, "", err
		}
		return "/v3/trades/" + providers.JSEncode(ticker), query, polygonIOModeList, nil
	case "get_last_stock_trade":
		ticker, err := providers.ProviderInputString(input, "ticker")
		if err != nil {
			return "", nil, "", err
		}
		return "/v2/last/trade/" + providers.JSEncode(ticker), query, polygonIOModeResult, nil
	case "list_quotes":
		ticker, err := providers.ProviderInputString(input, "ticker")
		if err != nil {
			return "", nil, "", err
		}
		if err := polygonIOTimestampQuery(query, input); err != nil {
			return "", nil, "", err
		}
		return "/v3/quotes/" + providers.JSEncode(ticker), query, polygonIOModeList, nil
	case "get_last_stock_quote":
		ticker, err := providers.ProviderInputString(input, "ticker")
		if err != nil {
			return "", nil, "", err
		}
		return "/v2/last/nbbo/" + providers.JSEncode(ticker), query, polygonIOModeResult, nil
	case "list_market_holidays":
		return "/v1/marketstatus/upcoming", query, polygonIOModeList, nil
	case "list_condition_codes":
		polygonIOQueryStrings(query, input, map[string]string{
			"assetClass": "asset_class", "dataType": "data_type", "sipMapping": "sip_mapping",
		})
		if err := polygonIOEnum(input, "dataType", "trade", "quote"); err != nil {
			return "", nil, "", err
		}
		if err := polygonIOQueryInt(query, input, "id", "id", 0); err != nil {
			return "", nil, "", err
		}
		return "/v3/reference/conditions", query, polygonIOModeList, nil
	case "list_ticker_news":
		polygonIOQueryStrings(query, input, map[string]string{
			"ticker": "ticker", "publishedUtcGte": "published_utc.gte", "publishedUtcLte": "published_utc.lte",
		})
		if err := polygonIOPagingQuery(query, input); err != nil {
			return "", nil, "", err
		}
		return "/v2/reference/news", query, polygonIOModeList, nil
	case "list_dividends":
		polygonIOQueryStrings(query, input, map[string]string{
			"ticker": "ticker", "exDividendDate": "ex_dividend_date",
			"exDividendDateGte": "ex_dividend_date.gte", "exDividendDateLte": "ex_dividend_date.lte",
		})
		if err := polygonIOPagingQuery(query, input); err != nil {
			return "", nil, "", err
		}
		return "/stocks/v1/dividends", query, polygonIOModeList, nil
	case "list_splits":
		polygonIOQueryStrings(query, input, map[string]string{
			"ticker": "ticker", "executionDate": "execution_date",
			"executionDateGte": "execution_date.gte", "executionDateLte": "execution_date.lte",
		})
		if err := polygonIOPagingQuery(query, input); err != nil {
			return "", nil, "", err
		}
		return "/stocks/v1/splits", query, polygonIOModeList, nil
	case "list_balance_sheets", "list_income_statements", "list_cash_flow_statements", "list_financial_ratios":
		if err := polygonIOFinancialsQuery(query, input); err != nil {
			return "", nil, "", err
		}
		paths := map[string]string{
			"list_balance_sheets":       "/stocks/financials/v1/balance-sheets",
			"list_income_statements":    "/stocks/financials/v1/income-statements",
			"list_cash_flow_statements": "/stocks/financials/v1/cash-flow-statements",
			"list_financial_ratios":     "/stocks/financials/v1/ratios",
		}
		return paths[name], query, polygonIOModeList, nil
	case "list_short_interest":
		polygonIOQueryStrings(query, input, map[string]string{
			"ticker": "ticker", "settlementDate": "settlement_date",
			"settlementDateGte": "settlement_date.gte", "settlementDateLte": "settlement_date.lte",
		})
		if err := polygonIOPagingQuery(query, input); err != nil {
			return "", nil, "", err
		}
		return "/stocks/v1/short-interest", query, polygonIOModeList, nil
	case "list_short_volume":
		if err := polygonIODatedListQuery(query, input); err != nil {
			return "", nil, "", err
		}
		return "/stocks/v1/short-volume", query, polygonIOModeList, nil
	case "list_option_contracts":
		if err := polygonIOOptionFilters(query, input); err != nil {
			return "", nil, "", err
		}
		return "/v3/reference/options/contracts", query, polygonIOModeList, nil
	case "get_option_contract":
		optionsTicker, err := providers.ProviderInputString(input, "optionsTicker")
		if err != nil {
			return "", nil, "", err
		}
		polygonIOQueryStrings(query, input, map[string]string{"asOf": "as_of"})
		return "/v3/reference/options/contracts/" + providers.JSEncode(optionsTicker), query, polygonIOModeResult, nil
	case "get_option_chain_snapshot":
		underlyingTicker, err := providers.ProviderInputString(input, "underlyingTicker")
		if err != nil {
			return "", nil, "", err
		}
		if err := polygonIOOptionFilters(query, input); err != nil {
			return "", nil, "", err
		}
		return "/v3/snapshot/options/" + providers.JSEncode(underlyingTicker), query, polygonIOModeList, nil
	case "get_option_contract_snapshot":
		underlyingTicker, err := providers.ProviderInputString(input, "underlyingTicker")
		if err != nil {
			return "", nil, "", err
		}
		optionsTicker, err := providers.ProviderInputString(input, "optionsTicker")
		if err != nil {
			return "", nil, "", err
		}
		return "/v3/snapshot/options/" + providers.JSEncode(underlyingTicker) + "/" + providers.JSEncode(optionsTicker), query, polygonIOModeResult, nil
	case "list_treasury_yields", "list_inflation", "list_inflation_expectations", "list_labor_market", "list_funding_conditions":
		if err := polygonIODatedListQuery(query, input); err != nil {
			return "", nil, "", err
		}
		paths := map[string]string{
			"list_treasury_yields":        "/fed/v1/treasury-yields",
			"list_inflation":              "/fed/v1/inflation",
			"list_inflation_expectations": "/fed/v1/inflation-expectations",
			"list_labor_market":           "/fed/v1/labor-market",
			"list_funding_conditions":     "/fed/v1/funding-conditions",
		}
		return paths[name], query, polygonIOModeList, nil
	case "get_sma", "get_ema", "get_rsi", "get_macd":
		ticker, err := providers.ProviderInputString(input, "ticker")
		if err != nil {
			return "", nil, "", err
		}
		if err := polygonIOIndicatorQuery(query, input); err != nil {
			return "", nil, "", err
		}
		if name == "get_macd" {
			if err := polygonIOQueryInt(query, input, "shortWindow", "short_window", 1); err != nil {
				return "", nil, "", err
			}
			if err := polygonIOQueryInt(query, input, "longWindow", "long_window", 1); err != nil {
				return "", nil, "", err
			}
			if err := polygonIOQueryInt(query, input, "signalWindow", "signal_window", 1); err != nil {
				return "", nil, "", err
			}
		}
		return "/v1/indicators/" + name[4:] + "/" + providers.JSEncode(ticker), query, polygonIOModePagedResult, nil
	default:
		return "", nil, "", contract.Errorf(contract.ErrInvalidInput, "Unknown polygon_io action: %s", action)
	}
}

func polygonIOQueryStrings(query url.Values, input map[string]any, fields map[string]string) {
	for inputKey, queryKey := range fields {
		if value := providers.ProviderOptionalString(input, inputKey); value != "" {
			query.Set(queryKey, value)
		}
	}
}

func polygonIOQueryBool(query url.Values, input map[string]any, inputKey, queryKey string) error {
	value, ok := input[inputKey]
	if !ok || value == nil {
		return nil
	}
	flag, ok := value.(bool)
	if !ok {
		return contract.Errorf(contract.ErrInvalidInput, "%s must be a boolean.", inputKey)
	}
	query.Set(queryKey, strconv.FormatBool(flag))
	return nil
}

func polygonIOQueryInt(query url.Values, input map[string]any, inputKey, queryKey string, min int) error {
	value, ok, err := providers.ProviderOptionalInt(input, inputKey)
	if err != nil {
		return err
	}
	if !ok {
		return nil
	}
	if value < min {
		return contract.Errorf(contract.ErrInvalidInput, "%s must be at least %d.", inputKey, min)
	}
	query.Set(queryKey, strconv.Itoa(value))
	return nil
}

func polygonIOQueryNumber(query url.Values, input map[string]any, inputKey, queryKey string) error {
	value, ok, err := providers.ProviderOptionalNumber(input, inputKey)
	if err != nil {
		return err
	}
	if ok {
		query.Set(queryKey, strconv.FormatFloat(value, 'f', -1, 64))
	}
	return nil
}

func polygonIORequiredCSV(input map[string]any, name string) (string, error) {
	items, err := providers.ProviderStringSlice(input[name], name)
	if err != nil {
		return "", err
	}
	parts := make([]string, 0, len(items))
	for _, item := range items {
		if trimmed := strings.TrimSpace(item); trimmed != "" {
			parts = append(parts, trimmed)
		}
	}
	if len(parts) == 0 {
		return "", contract.Errorf(contract.ErrInvalidInput, "%s must contain at least one value.", name)
	}
	return strings.Join(parts, ","), nil
}

func polygonIOOptionalCSV(query url.Values, input map[string]any, inputKey, queryKey string) error {
	value := input[inputKey]
	if value == nil {
		return nil
	}
	items, err := providers.ProviderStringSlice(value, inputKey)
	if err != nil {
		return err
	}
	parts := make([]string, 0, len(items))
	for _, item := range items {
		if trimmed := strings.TrimSpace(item); trimmed != "" {
			parts = append(parts, trimmed)
		}
	}
	if len(parts) > 0 {
		query.Set(queryKey, strings.Join(parts, ","))
	}
	return nil
}

func polygonIOEnum(input map[string]any, name string, allowed ...string) error {
	value := providers.ProviderOptionalString(input, name)
	if value == "" {
		return nil
	}
	for _, candidate := range allowed {
		if value == candidate {
			return nil
		}
	}
	return contract.Errorf(contract.ErrInvalidInput, "%s must be one of %s.", name, strings.Join(allowed, ", "))
}

func polygonIOPagingQuery(query url.Values, input map[string]any) error {
	polygonIOQueryStrings(query, input, map[string]string{
		"order": "order", "sort": "sort", "cursor": "cursor",
	})
	if err := polygonIOEnum(input, "order", "asc", "desc"); err != nil {
		return err
	}
	return polygonIOQueryInt(query, input, "limit", "limit", 1)
}

func polygonIOTimestampQuery(query url.Values, input map[string]any) error {
	polygonIOQueryStrings(query, input, map[string]string{
		"timestamp": "timestamp", "timestampGte": "timestamp.gte", "timestampLte": "timestamp.lte",
	})
	return polygonIOPagingQuery(query, input)
}

func polygonIODatedListQuery(query url.Values, input map[string]any) error {
	polygonIOQueryStrings(query, input, map[string]string{
		"ticker": "ticker", "date": "date", "dateGte": "date.gte", "dateLte": "date.lte",
	})
	return polygonIOPagingQuery(query, input)
}

func polygonIOFinancialsQuery(query url.Values, input map[string]any) error {
	if err := polygonIOOptionalCSV(query, input, "tickers", "tickers"); err != nil {
		return err
	}
	polygonIOQueryStrings(query, input, map[string]string{
		"cik": "cik", "timeframe": "timeframe", "periodEnd": "period_end",
		"periodEndGte": "period_end.gte", "periodEndLte": "period_end.lte",
		"filingDateGte": "filing_date.gte", "filingDateLte": "filing_date.lte",
	})
	if err := polygonIOEnum(input, "timeframe", "quarterly", "annual", "trailing_twelve_months"); err != nil {
		return err
	}
	if err := polygonIOQueryInt(query, input, "fiscalYear", "fiscal_year", 0); err != nil {
		return err
	}
	if err := polygonIOQueryInt(query, input, "fiscalQuarter", "fiscal_quarter", 1); err != nil {
		return err
	}
	return polygonIOPagingQuery(query, input)
}

func polygonIOOptionFilters(query url.Values, input map[string]any) error {
	polygonIOQueryStrings(query, input, map[string]string{
		"underlyingTicker": "underlying_ticker", "contractType": "contract_type",
		"expirationDate": "expiration_date", "expirationDateGte": "expiration_date.gte",
		"expirationDateLte": "expiration_date.lte", "asOf": "as_of",
	})
	if err := polygonIOEnum(input, "contractType", "call", "put"); err != nil {
		return err
	}
	for _, pair := range [][2]string{
		{"strikePrice", "strike_price"}, {"strikePriceGte", "strike_price.gte"}, {"strikePriceLte", "strike_price.lte"},
	} {
		if err := polygonIOQueryNumber(query, input, pair[0], pair[1]); err != nil {
			return err
		}
	}
	if err := polygonIOQueryBool(query, input, "expired", "expired"); err != nil {
		return err
	}
	return polygonIOPagingQuery(query, input)
}

func polygonIOIndicatorQuery(query url.Values, input map[string]any) error {
	polygonIOQueryStrings(query, input, map[string]string{
		"timespan": "timespan", "seriesType": "series_type",
		"timestamp": "timestamp", "timestampGte": "timestamp.gte", "timestampLte": "timestamp.lte",
	})
	if err := polygonIOEnum(input, "seriesType", "open", "high", "low", "close"); err != nil {
		return err
	}
	if err := polygonIOQueryInt(query, input, "window", "window", 1); err != nil {
		return err
	}
	if err := polygonIOQueryBool(query, input, "adjusted", "adjusted"); err != nil {
		return err
	}
	if err := polygonIOQueryBool(query, input, "expandUnderlying", "expand_underlying"); err != nil {
		return err
	}
	return polygonIOPagingQuery(query, input)
}

func polygonIOObject(value any) map[string]any {
	object, _ := value.(map[string]any)
	return object
}

func polygonIOObjectItems(value any) []map[string]any {
	items, _ := value.([]any)
	result := make([]map[string]any, 0, len(items))
	for _, item := range items {
		if object := polygonIOObject(item); object != nil {
			result = append(result, object)
		}
	}
	return result
}

func polygonIOField(object map[string]any, key string) any {
	if object == nil {
		return nil
	}
	return object[key]
}

func polygonIOStringField(object map[string]any, key string) any {
	if value, ok := polygonIOField(object, key).(string); ok {
		return value
	}
	return nil
}

func polygonIOBoolField(object map[string]any, key string) any {
	if value, ok := polygonIOField(object, key).(bool); ok {
		return value
	}
	return nil
}

func polygonIONumberField(object map[string]any, key string) any {
	if value, ok := polygonIOField(object, key).(float64); ok {
		return value
	}
	return nil
}

func polygonIOIntField(object map[string]any, key string) any {
	if value, ok := polygonIOField(object, key).(float64); ok && value == float64(int64(value)) {
		return int64(value)
	}
	return nil
}

func polygonIOMeta(object map[string]any) map[string]any {
	return map[string]any{
		"status":    polygonIOStringField(object, "status"),
		"requestId": polygonIOStringField(object, "request_id"),
		"count":     polygonIOIntField(object, "count"),
	}
}

func polygonIOCursor(nextURL string) any {
	parsed, err := url.Parse(nextURL)
	if err != nil {
		return nil
	}
	return parsed.Query().Get("cursor")
}

func polygonIOPage(object map[string]any) map[string]any {
	nextURL, _ := polygonIOStringField(object, "next_url").(string)
	var cursor any
	if nextURL != "" {
		cursor = polygonIOCursor(nextURL)
	}
	return map[string]any{"nextUrl": nextURL, "nextCursor": cursor}
}

func polygonIONormalize(mode polygonIOMode, action string, payload any) any {
	object := polygonIOObject(payload)
	switch mode {
	case polygonIOModeBase:
		return polygonIONormalizeBase(action, object, payload)
	case polygonIOModeList:
		results := make([]any, 0)
		switch {
		case payload == nil:
		case object != nil:
			if items, ok := object["results"].([]any); ok {
				results = items
			} else if items, ok := object["tickers"].([]any); ok {
				results = items
			}
		default:
			if items, ok := payload.([]any); ok {
				results = items
			}
		}
		normalized := make([]map[string]any, 0, len(results))
		for _, item := range polygonIOObjectItems(results) {
			normalized = append(normalized, providers.ProviderCompactMap(item))
		}
		return map[string]any{"meta": polygonIOMeta(object), "results": normalized, "page": polygonIOPage(object)}
	case polygonIOModeResult, polygonIOModePagedResult:
		result := payload
		if object != nil {
			if value, ok := object["results"]; ok {
				result = value
			}
		}
		out := map[string]any{"meta": polygonIOMeta(object), "result": result}
		if mode == polygonIOModePagedResult {
			out["page"] = polygonIOPage(object)
		}
		return out
	default:
		return payload
	}
}

func polygonIONormalizeBase(action string, object map[string]any, payload any) any {
	switch action {
	case "polygon_io.list_tickers":
		tickers := make([]map[string]any, 0)
		for _, item := range polygonIOObjectItems(polygonIOField(object, "results")) {
			tickers = append(tickers, map[string]any{
				"ticker":             polygonIOStringField(item, "ticker"),
				"name":               polygonIOStringField(item, "name"),
				"market":             polygonIOStringField(item, "market"),
				"locale":             polygonIOStringField(item, "locale"),
				"active":             polygonIOBoolField(item, "active"),
				"type":               polygonIOStringField(item, "type"),
				"currencyName":       polygonIOStringField(item, "currency_name"),
				"currencySymbol":     polygonIOStringField(item, "currency_symbol"),
				"baseCurrencyName":   polygonIOStringField(item, "base_currency_name"),
				"baseCurrencySymbol": polygonIOStringField(item, "base_currency_symbol"),
				"cik":                polygonIOStringField(item, "cik"),
				"compositeFigi":      polygonIOStringField(item, "composite_figi"),
				"shareClassFigi":     polygonIOStringField(item, "share_class_figi"),
				"primaryExchange":    polygonIOStringField(item, "primary_exchange"),
				"lastUpdatedUtc":     polygonIOStringField(item, "last_updated_utc"),
				"delistedUtc":        polygonIOStringField(item, "delisted_utc"),
				"raw":                item,
			})
		}
		return map[string]any{"meta": polygonIOMeta(object), "tickers": tickers, "page": polygonIOPage(object)}
	case "polygon_io.get_ticker_details":
		input := polygonIOObject(polygonIOField(object, "results"))
		var address, branding any
		if rawAddress := polygonIOObject(polygonIOField(input, "address")); rawAddress != nil {
			address = map[string]any{
				"address1":   polygonIOStringField(rawAddress, "address1"),
				"city":       polygonIOStringField(rawAddress, "city"),
				"state":      polygonIOStringField(rawAddress, "state"),
				"postalCode": polygonIOStringField(rawAddress, "postal_code"),
			}
		}
		if rawBranding := polygonIOObject(polygonIOField(input, "branding")); rawBranding != nil {
			branding = map[string]any{
				"iconUrl": polygonIOStringField(rawBranding, "icon_url"),
				"logoUrl": polygonIOStringField(rawBranding, "logo_url"),
			}
		}
		empty := map[string]any{}
		if input == nil {
			input = empty
		}
		return map[string]any{
			"meta": polygonIOMeta(object),
			"ticker": map[string]any{
				"ticker":                      polygonIOStringField(input, "ticker"),
				"name":                        polygonIOStringField(input, "name"),
				"market":                      polygonIOStringField(input, "market"),
				"locale":                      polygonIOStringField(input, "locale"),
				"active":                      polygonIOBoolField(input, "active"),
				"type":                        polygonIOStringField(input, "type"),
				"currencyName":                polygonIOStringField(input, "currency_name"),
				"cik":                         polygonIOStringField(input, "cik"),
				"compositeFigi":               polygonIOStringField(input, "composite_figi"),
				"shareClassFigi":              polygonIOStringField(input, "share_class_figi"),
				"primaryExchange":             polygonIOStringField(input, "primary_exchange"),
				"description":                 polygonIOStringField(input, "description"),
				"homepageUrl":                 polygonIOStringField(input, "homepage_url"),
				"listDate":                    polygonIOStringField(input, "list_date"),
				"marketCap":                   polygonIONumberField(input, "market_cap"),
				"phoneNumber":                 polygonIOStringField(input, "phone_number"),
				"roundLot":                    polygonIONumberField(input, "round_lot"),
				"shareClassSharesOutstanding": polygonIONumberField(input, "share_class_shares_outstanding"),
				"sicCode":                     polygonIOStringField(input, "sic_code"),
				"sicDescription":              polygonIOStringField(input, "sic_description"),
				"tickerRoot":                  polygonIOStringField(input, "ticker_root"),
				"tickerSuffix":                polygonIOStringField(input, "ticker_suffix"),
				"totalEmployees":              polygonIONumberField(input, "total_employees"),
				"weightedSharesOutstanding":   polygonIONumberField(input, "weighted_shares_outstanding"),
				"address":                     address,
				"branding":                    branding,
				"raw":                         input,
			},
		}
	case "polygon_io.get_previous_day_bar", "polygon_io.get_aggregate_bars":
		bars := make([]map[string]any, 0)
		for _, item := range polygonIOObjectItems(polygonIOField(object, "results")) {
			bars = append(bars, map[string]any{
				"ticker":       polygonIOStringField(item, "T"),
				"open":         polygonIONumberField(item, "o"),
				"high":         polygonIONumberField(item, "h"),
				"low":          polygonIONumberField(item, "l"),
				"close":        polygonIONumberField(item, "c"),
				"volume":       polygonIONumberField(item, "v"),
				"vwap":         polygonIONumberField(item, "vw"),
				"timestamp":    polygonIOIntField(item, "t"),
				"transactions": polygonIOIntField(item, "n"),
				"otc":          polygonIOBoolField(item, "otc"),
				"raw":          item,
			})
		}
		return map[string]any{
			"meta":         polygonIOMeta(object),
			"ticker":       polygonIOStringField(object, "ticker"),
			"adjusted":     polygonIOBoolField(object, "adjusted"),
			"queryCount":   polygonIOIntField(object, "queryCount"),
			"resultsCount": polygonIOIntField(object, "resultsCount"),
			"bars":         bars,
			"page":         polygonIOPage(object),
		}
	case "polygon_io.list_exchanges":
		exchanges := make([]map[string]any, 0)
		for _, item := range polygonIOObjectItems(polygonIOField(object, "results")) {
			exchanges = append(exchanges, map[string]any{
				"id":            polygonIOIntField(item, "id"),
				"type":          polygonIOStringField(item, "type"),
				"assetClass":    polygonIOStringField(item, "asset_class"),
				"locale":        polygonIOStringField(item, "locale"),
				"name":          polygonIOStringField(item, "name"),
				"acronym":       polygonIOStringField(item, "acronym"),
				"mic":           polygonIOStringField(item, "mic"),
				"operatingMic":  polygonIOStringField(item, "operating_mic"),
				"participantId": polygonIOStringField(item, "participant_id"),
				"url":           polygonIOStringField(item, "url"),
				"raw":           item,
			})
		}
		return map[string]any{"meta": polygonIOMeta(object), "exchanges": exchanges}
	case "polygon_io.list_ticker_types":
		types := make([]map[string]any, 0)
		for _, item := range polygonIOObjectItems(polygonIOField(object, "results")) {
			types = append(types, map[string]any{
				"code":        polygonIOStringField(item, "code"),
				"description": polygonIOStringField(item, "description"),
				"assetClass":  polygonIOStringField(item, "asset_class"),
				"locale":      polygonIOStringField(item, "locale"),
				"raw":         item,
			})
		}
		return map[string]any{"meta": polygonIOMeta(object), "tickerTypes": types}
	case "polygon_io.get_market_status":
		statusRecord := func(key string) map[string]any {
			out := map[string]any{}
			for name, value := range polygonIOObject(polygonIOField(object, key)) {
				if text, ok := value.(string); ok {
					out[name] = text
				}
			}
			return out
		}
		raw := object
		if raw == nil {
			raw = map[string]any{}
		}
		return map[string]any{
			"meta":          polygonIOMeta(object),
			"market":        polygonIOStringField(object, "market"),
			"serverTime":    polygonIOStringField(object, "serverTime"),
			"afterHours":    polygonIOBoolField(object, "afterHours"),
			"earlyHours":    polygonIOBoolField(object, "earlyHours"),
			"exchanges":     statusRecord("exchanges"),
			"currencies":    statusRecord("currencies"),
			"indicesGroups": statusRecord("indicesGroups"),
			"raw":           raw,
		}
	default:
		return payload
	}
}
