package finance

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const alphaVantageBaseURL = "https://www.alphavantage.co"

// alphaVantageExecutor implements the Alpha Vantage /query API. Most actions
// proxy one documented function and wrap its payload in {"data": ...}; the
// symbol search, global quote, time series and market status actions normalize
// their payloads.
type alphaVantageExecutor struct {
	client  *http.Client
	baseURL string
}

func NewAlphaVantageExecutor() *alphaVantageExecutor {
	return &alphaVantageExecutor{client: http.DefaultClient, baseURL: alphaVantageBaseURL}
}

func (e *alphaVantageExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Alpha Vantage", providers.APIKeyQuery("apikey"))
	if err != nil {
		return nil, err
	}

	switch req.ActionID {
	case "alpha_vantage.search_symbols":
		return e.searchSymbols(ctx, req.Input, auth, secret)
	case "alpha_vantage.get_global_quote":
		return e.globalQuote(ctx, req.Input, auth, secret)
	case "alpha_vantage.get_daily_time_series":
		return e.timeSeries(ctx, req.Input, auth, secret, "TIME_SERIES_DAILY", "daily", "Time Series (Daily)")
	case "alpha_vantage.get_weekly_time_series":
		return e.timeSeries(ctx, req.Input, auth, secret, "TIME_SERIES_WEEKLY", "weekly", "Weekly Time Series")
	case "alpha_vantage.get_monthly_time_series":
		return e.timeSeries(ctx, req.Input, auth, secret, "TIME_SERIES_MONTHLY", "monthly", "Monthly Time Series")
	case "alpha_vantage.get_intraday_time_series":
		params := url.Values{}
		if err := alphaVantageRequired(params, "symbol", req.Input, "symbol"); err != nil {
			return nil, err
		}
		if err := alphaVantageRequired(params, "interval", req.Input, "interval"); err != nil {
			return nil, err
		}
		alphaVantageSetBool(params, "adjusted", req.Input, "adjusted")
		alphaVantageSetBool(params, "extended_hours", req.Input, "extendedHours")
		alphaVantageSetString(params, "month", req.Input, "month")
		alphaVantageSetString(params, "outputsize", req.Input, "outputSize")
		alphaVantageSetString(params, "datatype", req.Input, "datatype")
		return e.rawFunction(ctx, "TIME_SERIES_INTRADAY", params, auth, secret, "json")
	case "alpha_vantage.get_daily_adjusted_time_series":
		params := url.Values{}
		if err := alphaVantageRequired(params, "symbol", req.Input, "symbol"); err != nil {
			return nil, err
		}
		alphaVantageSetString(params, "outputsize", req.Input, "outputSize")
		alphaVantageSetString(params, "datatype", req.Input, "datatype")
		return e.rawFunction(ctx, "TIME_SERIES_DAILY_ADJUSTED", params, auth, secret, "json")
	case "alpha_vantage.get_weekly_adjusted_time_series":
		params := url.Values{}
		if err := alphaVantageRequired(params, "symbol", req.Input, "symbol"); err != nil {
			return nil, err
		}
		return e.rawFunction(ctx, "TIME_SERIES_WEEKLY_ADJUSTED", params, auth, secret, "json")
	case "alpha_vantage.get_monthly_adjusted_time_series":
		params := url.Values{}
		if err := alphaVantageRequired(params, "symbol", req.Input, "symbol"); err != nil {
			return nil, err
		}
		return e.rawFunction(ctx, "TIME_SERIES_MONTHLY_ADJUSTED", params, auth, secret, "json")
	case "alpha_vantage.get_realtime_bulk_quotes":
		params := url.Values{}
		if err := alphaVantageRequired(params, "symbol", req.Input, "symbols"); err != nil {
			return nil, err
		}
		return e.rawFunction(ctx, "REALTIME_BULK_QUOTES", params, auth, secret, "json")
	case "alpha_vantage.get_top_gainers_losers":
		return e.rawFunction(ctx, "TOP_GAINERS_LOSERS", url.Values{}, auth, secret, "json")
	case "alpha_vantage.get_market_status":
		return e.marketStatus(ctx, auth, secret)
	case "alpha_vantage.get_currency_exchange_rate":
		params := url.Values{}
		if err := alphaVantageRequired(params, "from_currency", req.Input, "fromSymbol"); err != nil {
			return nil, err
		}
		if err := alphaVantageRequired(params, "to_currency", req.Input, "toSymbol"); err != nil {
			return nil, err
		}
		return e.rawFunction(ctx, "CURRENCY_EXCHANGE_RATE", params, auth, secret, "json")
	case "alpha_vantage.get_fx_intraday":
		params := url.Values{}
		if err := alphaVantageRequired(params, "from_symbol", req.Input, "fromSymbol"); err != nil {
			return nil, err
		}
		if err := alphaVantageRequired(params, "to_symbol", req.Input, "toSymbol"); err != nil {
			return nil, err
		}
		if err := alphaVantageRequired(params, "interval", req.Input, "interval"); err != nil {
			return nil, err
		}
		alphaVantageSetString(params, "outputsize", req.Input, "outputSize")
		alphaVantageSetString(params, "datatype", req.Input, "datatype")
		return e.rawFunction(ctx, "FX_INTRADAY", params, auth, secret, "json")
	case "alpha_vantage.get_fx_daily":
		params := url.Values{}
		if err := alphaVantageRequired(params, "from_symbol", req.Input, "fromSymbol"); err != nil {
			return nil, err
		}
		if err := alphaVantageRequired(params, "to_symbol", req.Input, "toSymbol"); err != nil {
			return nil, err
		}
		alphaVantageSetString(params, "outputsize", req.Input, "outputSize")
		alphaVantageSetString(params, "datatype", req.Input, "datatype")
		return e.rawFunction(ctx, "FX_DAILY", params, auth, secret, "json")
	case "alpha_vantage.get_fx_weekly":
		params := url.Values{}
		if err := alphaVantageRequired(params, "from_symbol", req.Input, "fromSymbol"); err != nil {
			return nil, err
		}
		if err := alphaVantageRequired(params, "to_symbol", req.Input, "toSymbol"); err != nil {
			return nil, err
		}
		return e.rawFunction(ctx, "FX_WEEKLY", params, auth, secret, "json")
	case "alpha_vantage.get_fx_monthly":
		params := url.Values{}
		if err := alphaVantageRequired(params, "from_symbol", req.Input, "fromSymbol"); err != nil {
			return nil, err
		}
		if err := alphaVantageRequired(params, "to_symbol", req.Input, "toSymbol"); err != nil {
			return nil, err
		}
		return e.rawFunction(ctx, "FX_MONTHLY", params, auth, secret, "json")
	case "alpha_vantage.get_crypto_intraday":
		params := url.Values{}
		if err := alphaVantageRequired(params, "symbol", req.Input, "symbol"); err != nil {
			return nil, err
		}
		if err := alphaVantageRequired(params, "market", req.Input, "market"); err != nil {
			return nil, err
		}
		if err := alphaVantageRequired(params, "interval", req.Input, "interval"); err != nil {
			return nil, err
		}
		return e.rawFunction(ctx, "CRYPTO_INTRADAY", params, auth, secret, "json")
	case "alpha_vantage.get_digital_currency_daily":
		return e.digitalCurrency(ctx, "DIGITAL_CURRENCY_DAILY", req.Input, auth, secret)
	case "alpha_vantage.get_digital_currency_weekly":
		return e.digitalCurrency(ctx, "DIGITAL_CURRENCY_WEEKLY", req.Input, auth, secret)
	case "alpha_vantage.get_digital_currency_monthly":
		return e.digitalCurrency(ctx, "DIGITAL_CURRENCY_MONTHLY", req.Input, auth, secret)
	case "alpha_vantage.get_company_overview":
		return e.stockSymbolFunction(ctx, "OVERVIEW", req.Input, auth, secret)
	case "alpha_vantage.get_etf_profile":
		return e.stockSymbolFunction(ctx, "ETF_PROFILE", req.Input, auth, secret)
	case "alpha_vantage.get_income_statement":
		return e.stockSymbolFunction(ctx, "INCOME_STATEMENT", req.Input, auth, secret)
	case "alpha_vantage.get_balance_sheet":
		return e.stockSymbolFunction(ctx, "BALANCE_SHEET", req.Input, auth, secret)
	case "alpha_vantage.get_cash_flow":
		return e.stockSymbolFunction(ctx, "CASH_FLOW", req.Input, auth, secret)
	case "alpha_vantage.get_earnings":
		return e.stockSymbolFunction(ctx, "EARNINGS", req.Input, auth, secret)
	case "alpha_vantage.get_earnings_estimates":
		return e.stockSymbolFunction(ctx, "EARNINGS_ESTIMATES", req.Input, auth, secret)
	case "alpha_vantage.get_listing_status":
		params := url.Values{}
		alphaVantageSetString(params, "date", req.Input, "date")
		alphaVantageSetString(params, "state", req.Input, "state")
		return e.rawFunction(ctx, "LISTING_STATUS", params, auth, secret, "text")
	case "alpha_vantage.get_earnings_calendar":
		params := url.Values{}
		alphaVantageSetString(params, "symbol", req.Input, "symbol")
		alphaVantageSetString(params, "horizon", req.Input, "horizon")
		return e.rawFunction(ctx, "EARNINGS_CALENDAR", params, auth, secret, "text")
	case "alpha_vantage.get_ipo_calendar":
		return e.rawFunction(ctx, "IPO_CALENDAR", url.Values{}, auth, secret, "text")
	case "alpha_vantage.get_dividends":
		return e.stockSymbolFunction(ctx, "DIVIDENDS", req.Input, auth, secret)
	case "alpha_vantage.get_splits":
		return e.stockSymbolFunction(ctx, "SPLITS", req.Input, auth, secret)
	case "alpha_vantage.get_insider_transactions":
		return e.stockSymbolFunction(ctx, "INSIDER_TRANSACTIONS", req.Input, auth, secret)
	case "alpha_vantage.get_institutional_holdings":
		return e.stockSymbolFunction(ctx, "INSTITUTIONAL_HOLDINGS", req.Input, auth, secret)
	case "alpha_vantage.get_earnings_call_transcript":
		params := url.Values{}
		if err := alphaVantageRequired(params, "symbol", req.Input, "symbol"); err != nil {
			return nil, err
		}
		if err := alphaVantageRequired(params, "quarter", req.Input, "quarter"); err != nil {
			return nil, err
		}
		year, ok, err := providers.ProviderOptionalInt(req.Input, "fiscalYear")
		if err != nil {
			return nil, err
		}
		if !ok {
			return nil, contract.Errorf(contract.ErrInvalidInput, "fiscalYear is required.")
		}
		params.Set("year", strconv.Itoa(year))
		return e.rawFunction(ctx, "EARNINGS_CALL_TRANSCRIPT", params, auth, secret, "json")
	case "alpha_vantage.get_historical_options":
		params := url.Values{}
		if err := alphaVantageRequired(params, "symbol", req.Input, "symbol"); err != nil {
			return nil, err
		}
		alphaVantageSetString(params, "date", req.Input, "date")
		return e.rawFunction(ctx, "HISTORICAL_OPTIONS", params, auth, secret, "json")
	case "alpha_vantage.get_realtime_options":
		params := url.Values{}
		if err := alphaVantageRequired(params, "symbol", req.Input, "symbol"); err != nil {
			return nil, err
		}
		alphaVantageSetBool(params, "require_greeks", req.Input, "requireGreeks")
		alphaVantageSetString(params, "contract", req.Input, "contract")
		return e.rawFunction(ctx, "REALTIME_OPTIONS", params, auth, secret, "json")
	case "alpha_vantage.get_news_sentiment":
		params := url.Values{}
		alphaVantageSetString(params, "tickers", req.Input, "tickers")
		alphaVantageSetString(params, "topics", req.Input, "topics")
		alphaVantageSetString(params, "time_from", req.Input, "timeFrom")
		alphaVantageSetString(params, "time_to", req.Input, "timeTo")
		alphaVantageSetString(params, "sort", req.Input, "sort")
		if limit, ok, err := providers.ProviderOptionalInt(req.Input, "limit"); err != nil {
			return nil, err
		} else if ok {
			if limit < 1 || limit > 1000 {
				return nil, contract.Errorf(contract.ErrInvalidInput, "limit must be between 1 and 1000.")
			}
			params.Set("limit", strconv.Itoa(limit))
		}
		return e.rawFunction(ctx, "NEWS_SENTIMENT", params, auth, secret, "json")
	case "alpha_vantage.get_sector_performance":
		return e.rawFunction(ctx, "SECTOR", url.Values{}, auth, secret, "json")
	case "alpha_vantage.get_commodity_data":
		commodity, err := providers.ProviderInputString(req.Input, "commodity")
		if err != nil {
			return nil, err
		}
		params := url.Values{}
		alphaVantageSetString(params, "interval", req.Input, "interval")
		alphaVantageSetString(params, "datatype", req.Input, "datatype")
		return e.rawFunction(ctx, strings.TrimSpace(commodity), params, auth, secret, "json")
	case "alpha_vantage.get_macro_indicator":
		indicator, err := providers.ProviderInputString(req.Input, "indicator")
		if err != nil {
			return nil, err
		}
		params := url.Values{}
		alphaVantageSetString(params, "interval", req.Input, "interval")
		alphaVantageSetString(params, "maturity", req.Input, "maturity")
		alphaVantageSetString(params, "datatype", req.Input, "datatype")
		return e.rawFunction(ctx, strings.TrimSpace(indicator), params, auth, secret, "json")
	case "alpha_vantage.get_technical_indicator":
		params, err := alphaVantageTechnicalIndicator(req.Input)
		if err != nil {
			return nil, err
		}
		indicator, err := providers.ProviderInputString(req.Input, "indicator")
		if err != nil {
			return nil, err
		}
		return e.rawFunction(ctx, strings.TrimSpace(indicator), params, auth, secret, "json")
	case "alpha_vantage.call_official_function":
		function, err := providers.ProviderInputString(req.Input, "functionName")
		if err != nil {
			return nil, err
		}
		params, err := alphaVantageParameters(req.Input)
		if err != nil {
			return nil, err
		}
		format := "json"
		if providers.ProviderOptionalString(req.Input, "responseFormat") == "text" {
			format = "text"
		}
		return e.rawFunction(ctx, strings.TrimSpace(function), params, auth, secret, format)
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
}

func (e *alphaVantageExecutor) searchSymbols(ctx context.Context, input map[string]any, auth providers.APIKeyAuth, secret string) (any, error) {
	params := url.Values{}
	if err := alphaVantageRequired(params, "keywords", input, "keywords"); err != nil {
		return nil, err
	}
	payload, _, err := e.fetch(ctx, "SYMBOL_SEARCH", params, auth, secret, "json")
	if err != nil {
		return nil, err
	}
	record, err := alphaVantageObject(payload, "response")
	if err != nil {
		return nil, err
	}

	matches := make([]any, 0)
	if items, ok := record["bestMatches"].([]any); ok {
		for index, item := range items {
			match, err := alphaVantageObject(item, fmt.Sprintf("bestMatches[%d]", index))
			if err != nil {
				return nil, err
			}
			normalized, err := alphaVantageSymbolMatch(match)
			if err != nil {
				return nil, err
			}
			matches = append(matches, normalized)
		}
	}

	return map[string]any{"matches": matches}, nil
}

func (e *alphaVantageExecutor) globalQuote(ctx context.Context, input map[string]any, auth providers.APIKeyAuth, secret string) (any, error) {
	params := url.Values{}
	if err := alphaVantageRequired(params, "symbol", input, "symbol"); err != nil {
		return nil, err
	}
	payload, _, err := e.fetch(ctx, "GLOBAL_QUOTE", params, auth, secret, "json")
	if err != nil {
		return nil, err
	}
	record, err := alphaVantageObject(payload, "response")
	if err != nil {
		return nil, err
	}
	quote, err := alphaVantageObject(record["Global Quote"], "Global Quote")
	if err != nil {
		return nil, err
	}
	if len(quote) == 0 {
		return nil, contract.Errorf(contract.ErrInvalidInput, "Alpha Vantage returned an empty global quote for the requested symbol")
	}

	return alphaVantageQuote(quote)
}

func (e *alphaVantageExecutor) timeSeries(
	ctx context.Context,
	input map[string]any,
	auth providers.APIKeyAuth,
	secret string,
	function string,
	seriesType string,
	seriesKey string,
) (any, error) {
	params := url.Values{}
	if err := alphaVantageRequired(params, "symbol", input, "symbol"); err != nil {
		return nil, err
	}
	if seriesType == "daily" {
		alphaVantageSetString(params, "outputsize", input, "outputSize")
	}
	payload, raw, err := e.fetch(ctx, function, params, auth, secret, "json")
	if err != nil {
		return nil, err
	}
	record, err := alphaVantageObject(payload, "response")
	if err != nil {
		return nil, err
	}
	meta, err := alphaVantageObject(record["Meta Data"], "Meta Data")
	if err != nil {
		return nil, err
	}
	if _, err := alphaVantageObject(record[seriesKey], seriesKey); err != nil {
		return nil, err
	}
	entries, err := alphaVantageOrderedSeries(raw, seriesKey)
	if err != nil {
		return nil, err
	}

	values := make([]any, 0, len(entries))
	for _, entry := range entries {
		record, err := alphaVantageObject(entry.value, seriesKey+"."+entry.key)
		if err != nil {
			return nil, err
		}
		value, err := alphaVantageTimeSeriesValue(entry.key, record)
		if err != nil {
			return nil, err
		}
		values = append(values, value)
	}

	normalizedMeta, err := alphaVantageTimeSeriesMeta(meta, seriesType)
	if err != nil {
		return nil, err
	}

	return map[string]any{"meta": normalizedMeta, "values": values}, nil
}

func (e *alphaVantageExecutor) marketStatus(ctx context.Context, auth providers.APIKeyAuth, secret string) (any, error) {
	payload, _, err := e.fetch(ctx, "MARKET_STATUS", url.Values{}, auth, secret, "json")
	if err != nil {
		return nil, err
	}
	record, err := alphaVantageObject(payload, "response")
	if err != nil {
		return nil, err
	}
	endpoint, err := alphaVantageRequiredString(record, "endpoint")
	if err != nil {
		return nil, err
	}
	markets, err := alphaVantageRequiredArray(record, "markets")
	if err != nil {
		return nil, err
	}

	normalized := make([]any, 0, len(markets))
	for index, item := range markets {
		market, err := alphaVantageObject(item, fmt.Sprintf("markets[%d]", index))
		if err != nil {
			return nil, err
		}
		row, err := alphaVantageMarketStatus(market)
		if err != nil {
			return nil, err
		}
		normalized = append(normalized, row)
	}

	return map[string]any{"endpoint": endpoint, "markets": normalized}, nil
}

func (e *alphaVantageExecutor) digitalCurrency(ctx context.Context, function string, input map[string]any, auth providers.APIKeyAuth, secret string) (any, error) {
	params := url.Values{}
	if err := alphaVantageRequired(params, "symbol", input, "symbol"); err != nil {
		return nil, err
	}
	if err := alphaVantageRequired(params, "market", input, "market"); err != nil {
		return nil, err
	}

	return e.rawFunction(ctx, function, params, auth, secret, "json")
}

func (e *alphaVantageExecutor) stockSymbolFunction(ctx context.Context, function string, input map[string]any, auth providers.APIKeyAuth, secret string) (any, error) {
	params := url.Values{}
	if err := alphaVantageRequired(params, "symbol", input, "symbol"); err != nil {
		return nil, err
	}

	return e.rawFunction(ctx, function, params, auth, secret, "json")
}

func (e *alphaVantageExecutor) rawFunction(ctx context.Context, function string, params url.Values, auth providers.APIKeyAuth, secret string, format string) (any, error) {
	if format == "json" && params.Get("datatype") == "csv" {
		format = "text"
	}
	payload, _, err := e.fetch(ctx, function, params, auth, secret, format)
	if err != nil {
		return nil, err
	}

	return map[string]any{"data": payload}, nil
}

// fetch performs one /query call and returns the decoded payload (or the raw
// text for text responses) together with the untouched body.
func (e *alphaVantageExecutor) fetch(
	ctx context.Context,
	function string,
	params url.Values,
	auth providers.APIKeyAuth,
	secret string,
	format string,
) (any, []byte, error) {
	query := url.Values{}
	for name, values := range params {
		for _, value := range values {
			query.Add(name, value)
		}
	}
	query.Set("function", function)
	query.Set(auth.QueryName, auth.QueryValue)

	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: http.MethodGet,
		URL:    e.baseURL + "/query?" + query.Encode(),
		Headers: map[string]string{
			"accept": "application/json",
		},
	})
	if err != nil {
		return nil, nil, providers.ProviderRedactError(err, secret)
	}

	text := string(raw)
	var payload any
	if text != "" {
		if format == "text" {
			payload = text
		} else if err := json.Unmarshal(raw, &payload); err != nil {
			payload = text
		}
	}

	if _, hasError := alphaVantageErrorMessage(payload); hasError || status < 200 || status >= 300 {
		return nil, nil, alphaVantageStatusError(status, payload, secret)
	}

	return payload, raw, nil
}

// alphaVantageErrorMessage extracts the message of a payload Alpha Vantage
// reports as an error, including plain-text CSV errors.
func alphaVantageErrorMessage(payload any) (string, bool) {
	if text, ok := payload.(string); ok {
		trimmed := strings.TrimSpace(text)
		if trimmed == "" || !alphaVantageTextError(trimmed) {
			return "", false
		}

		return trimmed, true
	}
	record, ok := payload.(map[string]any)
	if !ok {
		return "", false
	}
	for _, field := range []string{"Error Message", "Information", "Note"} {
		if text, ok := record[field].(string); ok && strings.TrimSpace(text) != "" {
			return text, true
		}
	}

	return "", false
}

func alphaVantageTextError(text string) bool {
	lowered := strings.ToLower(text)
	for _, fragment := range []string{
		"thank you for using alpha vantage",
		"api call frequency",
		"rate limit",
		"invalid api call",
		"apikey is invalid or missing",
	} {
		if strings.Contains(lowered, fragment) {
			return true
		}
	}

	return false
}

func alphaVantageStatusError(status int, payload any, secret string) error {
	message, _ := alphaVantageErrorMessage(payload)
	if message == "" {
		message = http.StatusText(status)
	}
	if message == "" {
		message = "Alpha Vantage request failed"
	}
	lowered := strings.ToLower(message)

	rateLimited := status == http.StatusTooManyRequests
	for _, fragment := range []string{
		"higher api call frequency",
		"api call frequency",
		"free api requests",
		"request per second",
		"rate limit",
		"please query the demo urls at no more than 2 requests per second",
	} {
		if strings.Contains(lowered, fragment) {
			rateLimited = true
		}
	}
	if rateLimited {
		return providers.ProviderRedactError(providers.ProviderStatusError(http.StatusTooManyRequests, message), secret)
	}
	if strings.Contains(lowered, "apikey is invalid or missing") {
		return providers.ProviderRedactError(providers.ProviderStatusError(http.StatusUnauthorized, message), secret)
	}
	if strings.Contains(lowered, "invalid api call") {
		return contract.Errorf(contract.ErrInvalidInput, "%s", providers.ProviderRedactKey(message, secret))
	}
	if status >= 200 && status < 300 {
		status = http.StatusBadGateway
	}

	return providers.ProviderRedactError(providers.ProviderStatusError(status, message), secret)
}

func alphaVantageSymbolMatch(record map[string]any) (map[string]any, error) {
	fields := []struct{ key, field string }{
		{"symbol", "1. symbol"},
		{"name", "2. name"},
		{"type", "3. type"},
		{"region", "4. region"},
		{"marketOpen", "5. marketOpen"},
		{"marketClose", "6. marketClose"},
		{"timezone", "7. timezone"},
		{"currency", "8. currency"},
		{"matchScore", "9. matchScore"},
	}
	out := make(map[string]any, len(fields))
	for _, item := range fields {
		value, err := alphaVantageRequiredString(record, item.field)
		if err != nil {
			return nil, err
		}
		out[item.key] = value
	}

	return out, nil
}

func alphaVantageQuote(record map[string]any) (map[string]any, error) {
	fields := []struct{ key, field string }{
		{"symbol", "01. symbol"},
		{"open", "02. open"},
		{"high", "03. high"},
		{"low", "04. low"},
		{"price", "05. price"},
		{"volume", "06. volume"},
		{"latestTradingDay", "07. latest trading day"},
		{"previousClose", "08. previous close"},
		{"change", "09. change"},
		{"changePercent", "10. change percent"},
	}
	out := make(map[string]any, len(fields))
	for _, item := range fields {
		value, err := alphaVantageRequiredString(record, item.field)
		if err != nil {
			return nil, err
		}
		out[item.key] = value
	}

	return out, nil
}

func alphaVantageTimeSeriesMeta(record map[string]any, seriesType string) (map[string]any, error) {
	out := map[string]any{"seriesType": seriesType}
	fields := []struct{ key, field string }{
		{"information", "1. Information"},
		{"symbol", "2. Symbol"},
		{"lastRefreshed", "3. Last Refreshed"},
	}
	if seriesType == "daily" {
		fields = append(fields, struct{ key, field string }{"outputSize", "4. Output Size"}, struct{ key, field string }{"timeZone", "5. Time Zone"})
	} else {
		fields = append(fields, struct{ key, field string }{"timeZone", "4. Time Zone"})
	}
	for _, item := range fields {
		value, err := alphaVantageRequiredString(record, item.field)
		if err != nil {
			return nil, err
		}
		out[item.key] = value
	}

	return out, nil
}

func alphaVantageTimeSeriesValue(timestamp string, record map[string]any) (map[string]any, error) {
	out := map[string]any{"timestamp": timestamp}
	for field, name := range map[string]string{"open": "1. open", "high": "2. high", "low": "3. low", "close": "4. close", "volume": "5. volume"} {
		value, err := alphaVantageRequiredString(record, name)
		if err != nil {
			return nil, err
		}
		out[field] = value
	}

	return out, nil
}

func alphaVantageMarketStatus(record map[string]any) (map[string]any, error) {
	out := map[string]any{}
	for field, name := range map[string]string{
		"marketType":       "market_type",
		"region":           "region",
		"primaryExchanges": "primary_exchanges",
		"localOpen":        "local_open",
		"localClose":       "local_close",
		"currentStatus":    "current_status",
	} {
		value, err := alphaVantageRequiredString(record, name)
		if err != nil {
			return nil, err
		}
		out[field] = value
	}
	notes, ok := record["notes"].(string)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "notes must be a string.")
	}
	out["notes"] = notes

	return out, nil
}

// alphaVantageEntry is one member of a JSON object in document order.
type alphaVantageEntry struct {
	key   string
	value any
}

// alphaVantageOrderedSeries decodes the named top-level object preserving its
// member order, which Go maps would lose for the date-keyed series.
func alphaVantageOrderedSeries(raw []byte, key string) ([]alphaVantageEntry, error) {
	var top map[string]json.RawMessage
	if err := json.Unmarshal(raw, &top); err != nil {
		return nil, contract.Errorf(contract.ErrProviderRequest, "%s must be an object.", key)
	}
	series, ok := top[key]
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "%s must be an object.", key)
	}
	decoder := json.NewDecoder(bytes.NewReader(series))
	token, err := decoder.Token()
	if err != nil {
		return nil, contract.Errorf(contract.ErrProviderRequest, "%s must be an object.", key)
	}
	if delimiter, ok := token.(json.Delim); !ok || delimiter != '{' {
		return nil, contract.Errorf(contract.ErrProviderRequest, "%s must be an object.", key)
	}
	entries := make([]alphaVantageEntry, 0)
	for decoder.More() {
		nameToken, err := decoder.Token()
		if err != nil {
			return nil, contract.Errorf(contract.ErrProviderRequest, "%s must be an object.", key)
		}
		name, _ := nameToken.(string)
		var value any
		if err := decoder.Decode(&value); err != nil {
			return nil, contract.Errorf(contract.ErrProviderRequest, "%s must be an object.", key)
		}
		entries = append(entries, alphaVantageEntry{key: name, value: value})
	}

	return entries, nil
}

func alphaVantageObject(value any, field string) (map[string]any, error) {
	record, ok := value.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "%s must be an object.", field)
	}

	return record, nil
}

func alphaVantageRequiredArray(record map[string]any, field string) ([]any, error) {
	items, ok := record[field].([]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "%s must be an array.", field)
	}

	return items, nil
}

func alphaVantageRequiredString(record map[string]any, field string) (string, error) {
	text, ok := record[field].(string)
	if !ok || strings.TrimSpace(text) == "" {
		return "", contract.Errorf(contract.ErrProviderRequest, "%s must be a non-empty string.", field)
	}

	return text, nil
}

func alphaVantageRequired(params url.Values, name string, input map[string]any, key string) error {
	value, err := providers.ProviderInputString(input, key)
	if err != nil {
		return err
	}
	params.Set(name, strings.TrimSpace(value))

	return nil
}

func alphaVantageSetString(params url.Values, name string, input map[string]any, key string) {
	if value := strings.TrimSpace(providers.ProviderOptionalString(input, key)); value != "" {
		params.Set(name, value)
	}
}

func alphaVantageSetBool(params url.Values, name string, input map[string]any, key string) {
	if value, ok := input[key].(bool); ok {
		params.Set(name, strconv.FormatBool(value))
	}
}

func alphaVantageSetNumber(params url.Values, name string, input map[string]any, key string, minimum int) error {
	value, ok, err := providers.ProviderOptionalInt(input, key)
	if err != nil {
		return err
	}
	if !ok {
		return nil
	}
	if value < minimum {
		return contract.Errorf(contract.ErrInvalidInput, "%s must be at least %d.", key, minimum)
	}
	params.Set(name, strconv.Itoa(value))

	return nil
}

func alphaVantageSetFloat(params url.Values, name string, input map[string]any, key string) error {
	value, ok, err := providers.ProviderOptionalNumber(input, key)
	if err != nil {
		return err
	}
	if ok {
		params.Set(name, strconv.FormatFloat(value, 'f', -1, 64))
	}

	return nil
}

func alphaVantageTechnicalIndicator(input map[string]any) (url.Values, error) {
	params := url.Values{}
	if err := alphaVantageRequired(params, "symbol", input, "symbol"); err != nil {
		return nil, err
	}
	if err := alphaVantageRequired(params, "interval", input, "interval"); err != nil {
		return nil, err
	}
	for _, item := range []struct {
		param, key string
		minimum    int
	}{
		{"time_period", "timePeriod", 1},
		{"fastperiod", "fastPeriod", 1},
		{"slowperiod", "slowPeriod", 1},
		{"signalperiod", "signalPeriod", 1},
		{"fastkperiod", "fastKPeriod", 1},
		{"slowkperiod", "slowKPeriod", 1},
		{"slowdperiod", "slowDPeriod", 1},
		{"slowkmatype", "slowKMatype", 0},
		{"slowdmatype", "slowDMatype", 0},
		{"fastdperiod", "fastDPeriod", 1},
		{"fastdmatype", "fastDMatype", 0},
		{"fastmatype", "fastMatype", 0},
		{"slowmatype", "slowMatype", 0},
		{"signalmatype", "signalMatype", 0},
		{"matype", "matype", 0},
		{"nbdevup", "nbdevup", 1},
		{"nbdevdn", "nbdevdn", 1},
	} {
		if err := alphaVantageSetNumber(params, item.param, input, item.key, item.minimum); err != nil {
			return nil, err
		}
	}
	for _, item := range []struct{ param, key string }{
		{"series_type", "seriesType"},
		{"month", "month"},
		{"datatype", "datatype"},
	} {
		alphaVantageSetString(params, item.param, input, item.key)
	}
	for _, item := range []struct{ param, key string }{
		{"acceleration", "acceleration"},
		{"maximum", "maximum"},
	} {
		if err := alphaVantageSetFloat(params, item.param, input, item.key); err != nil {
			return nil, err
		}
	}

	return params, nil
}

// alphaVantageParameters reads the free-form parameters object of
// call_official_function, dropping function and apikey (which the executor
// sets itself) and null values.
func alphaVantageParameters(input map[string]any) (url.Values, error) {
	params := url.Values{}
	raw, exists := input["parameters"]
	if !exists || raw == nil {
		return params, nil
	}
	parameters, ok := raw.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrInvalidInput, "parameters must be an object.")
	}
	for key, value := range parameters {
		if key == "function" || key == "apikey" || value == nil {
			continue
		}
		switch typed := value.(type) {
		case string:
			params.Set(key, typed)
		case bool:
			params.Set(key, strconv.FormatBool(typed))
		case float64:
			params.Set(key, strconv.FormatFloat(typed, 'f', -1, 64))
		case int:
			params.Set(key, strconv.Itoa(typed))
		case int64:
			params.Set(key, strconv.FormatInt(typed, 10))
		default:
			return nil, contract.Errorf(contract.ErrInvalidInput, "parameters.%s must be a string, number, boolean, or null.", key)
		}
	}

	return params, nil
}

// alphaVantageProxy forwards caller requests to Alpha Vantage with the
// Connection's key as the apikey query parameter.
type alphaVantageProxy struct {
	forward *providers.HTTPProxyExecutor
	baseURL string
}

func NewAlphaVantageProxy() *alphaVantageProxy {
	return &alphaVantageProxy{
		baseURL: alphaVantageBaseURL,
		forward: &providers.HTTPProxyExecutor{
			MaxResponseBytes: contract.DefaultProxyMaxResponseBytes,
			Headers: func(string) map[string]string {
				return map[string]string{"accept": "application/json"}
			},
		},
	}
}

func (p *alphaVantageProxy) Proxy(ctx context.Context, req contract.ProxyRequest) (*contract.ProxyResponse, error) {
	apiKey, err := providers.ParseAPIKeyCredential(req.Credentials, "Alpha Vantage")
	if err != nil {
		return nil, err
	}
	query := url.Values{}
	for name, values := range req.Query {
		for _, value := range values {
			query.Add(name, value)
		}
	}
	query.Set("apikey", apiKey)
	req.Query = query
	forwarded, err := json.Marshal(map[string]string{"baseUrl": p.baseURL})
	if err != nil {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The Alpha Vantage Connection credential is invalid.")
	}
	req.Credentials = string(forwarded)

	response, err := p.forward.Proxy(ctx, req)
	if err != nil {
		return nil, providers.ProviderRedactError(err, apiKey)
	}

	return response, nil
}
