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

const fmpDefaultBaseURL = "https://financialmodelingprep.com/stable"

type fmpExecutor struct {
	client  *http.Client
	baseURL string
}

func NewFinancialModelingPrepExecutor() *fmpExecutor {
	return &fmpExecutor{client: http.DefaultClient, baseURL: fmpDefaultBaseURL}
}

type fmpSpec struct {
	path       string
	outputKey  string
	queryKeys  []string
	required   []string
	enumFields map[string][]string
}

var fmpStatementQuery = []string{"symbol", "period", "limit"}
var fmpPageQuery = []string{"page", "limit"}
var fmpDateQuery = []string{"from", "to"}

var fmpPeriodEnum = map[string][]string{"period": {"annual", "quarter"}}
var fmpScreenerEnum = map[string][]string{"exchange": {"AMEX", "ASX", "EURONEXT", "NASDAQ", "NYSE", "TSX"}}

var fmpSpecs = map[string]fmpSpec{
	"search_symbols": {
		path: "/search-symbol", outputKey: "results",
		queryKeys: []string{"query", "limit", "exchange"}, required: []string{"query"}, enumFields: fmpScreenerEnum,
	},
	"search_names": {
		path: "/search-name", outputKey: "results",
		queryKeys: []string{"query", "limit", "exchange"}, required: []string{"query"}, enumFields: fmpScreenerEnum,
	},
	"search_company_screener": {
		path: "/company-screener", outputKey: "companies",
		queryKeys: []string{
			"marketCapMoreThan", "marketCapLowerThan", "priceMoreThan", "priceLowerThan",
			"betaMoreThan", "betaLowerThan", "volumeMoreThan", "volumeLowerThan",
			"dividendMoreThan", "dividendLowerThan", "isEtf", "isFund",
			"sector", "industry", "country", "exchange", "limit",
		},
		enumFields: fmpScreenerEnum,
	},
	"get_quote_short": {
		path: "/quote-short", outputKey: "quote", queryKeys: []string{"symbol"}, required: []string{"symbol"},
	},
	"get_historical_prices": {
		path: "/historical-price-eod/full", outputKey: "historical",
		queryKeys: append([]string{"symbol"}, fmpDateQuery...), required: []string{"symbol"},
	},
	"get_company_profile": {
		path: "/profile", outputKey: "profile", queryKeys: []string{"symbol"}, required: []string{"symbol"},
	},
	"get_company_profile_by_cik": {
		path: "/profile-cik", outputKey: "profiles", queryKeys: []string{"cik"}, required: []string{"cik"},
	},
	"get_company_peers": {
		path: "/stock-peers", outputKey: "peers", queryKeys: []string{"symbol"}, required: []string{"symbol"},
	},
	"get_company_executives": {
		path: "/key-executives", outputKey: "executives", queryKeys: []string{"symbol"}, required: []string{"symbol"},
	},
	"get_company_notes": {
		path: "/company-notes", outputKey: "notes", queryKeys: []string{"symbol"}, required: []string{"symbol"},
	},
	"get_market_cap": {
		path: "/market-capitalization", outputKey: "rows", queryKeys: []string{"symbol"}, required: []string{"symbol"},
	},
	"get_shares_float": {
		path: "/shares-float", outputKey: "rows", queryKeys: []string{"symbol"}, required: []string{"symbol"},
	},
	"get_income_statement": {
		path: "/income-statement", outputKey: "statements",
		queryKeys: fmpStatementQuery, required: []string{"symbol"}, enumFields: fmpPeriodEnum,
	},
	"get_balance_sheet_statement": {
		path: "/balance-sheet-statement", outputKey: "statements",
		queryKeys: fmpStatementQuery, required: []string{"symbol"}, enumFields: fmpPeriodEnum,
	},
	"get_cash_flow_statement": {
		path: "/cash-flow-statement", outputKey: "statements",
		queryKeys: fmpStatementQuery, required: []string{"symbol"}, enumFields: fmpPeriodEnum,
	},
	"get_financial_ratios": {
		path: "/ratios", outputKey: "ratios",
		queryKeys: fmpStatementQuery, required: []string{"symbol"}, enumFields: fmpPeriodEnum,
	},
	"get_key_metrics": {
		path: "/key-metrics", outputKey: "metrics",
		queryKeys: fmpStatementQuery, required: []string{"symbol"}, enumFields: fmpPeriodEnum,
	},
	"get_financial_scores": {
		path: "/financial-scores", outputKey: "scores", queryKeys: []string{"symbol"}, required: []string{"symbol"},
	},
	"get_enterprise_values": {
		path: "/enterprise-values", outputKey: "values",
		queryKeys: fmpStatementQuery, required: []string{"symbol"}, enumFields: fmpPeriodEnum,
	},
	"get_dcf": {
		path: "/discounted-cash-flow", outputKey: "valuations",
		queryKeys: []string{"symbol"}, required: []string{"symbol"},
	},
	"get_economic_indicators": {
		path: "/economic-indicators", outputKey: "indicators",
		queryKeys: append([]string{"name"}, fmpDateQuery...), required: []string{"name"},
	},
	"get_analyst_estimates": {
		path: "/analyst-estimates", outputKey: "estimates",
		queryKeys: append([]string{"symbol", "period"}, fmpPageQuery...),
		required:  []string{"symbol"}, enumFields: fmpPeriodEnum,
	},
	"get_etf_holdings": {
		path: "/etf/holdings", outputKey: "holdings", queryKeys: []string{"symbol"}, required: []string{"symbol"},
	},
}

var fmpDirectoryPaths = map[string]string{
	"stocks": "/stock-list", "financial_symbols": "/financial-symbols-list",
	"financial_statement_symbols": "/financial-statement-symbol-list", "cik": "/cik-list",
	"symbol_changes": "/symbol-changes-list", "etfs": "/etf-list",
	"actively_trading": "/actively-trading-list", "exchanges": "/available-exchanges",
	"sectors": "/available-sectors", "industries": "/available-industries", "countries": "/available-countries",
}

var fmpAssetQuotePaths = map[string]string{
	"commodity": "/batch-commodity-quotes", "crypto": "/batch-crypto-quotes",
	"forex": "/batch-forex-quotes", "index": "/batch-index-quotes",
}

var fmpIntradayPaths = map[string]string{
	"1min": "/historical-chart/1min", "5min": "/historical-chart/5min",
	"15min": "/historical-chart/15min", "30min": "/historical-chart/30min",
	"1hour": "/historical-chart/1hour", "4hour": "/historical-chart/4hour",
}

var fmpGrowthPaths = map[string]string{
	"income": "/income-statement-growth", "balance_sheet": "/balance-sheet-statement-growth",
	"cash_flow": "/cash-flow-statement-growth", "financial": "/financial-statement-growth",
}

var fmpMoverPaths = map[string]string{"gainers": "/biggest-gainers", "losers": "/biggest-losers", "actives": "/most-actives"}

var fmpPerformancePaths = map[string]string{
	"sector_performance": "/sector-performance-snapshot", "industry_performance": "/industry-performance-snapshot",
	"sector_pe": "/sector-pe-snapshot", "industry_pe": "/industry-pe-snapshot",
}

var fmpNewsLatestPaths = map[string]string{
	"general": "/news/general-latest", "press_releases": "/news/press-releases-latest",
	"stock": "/news/stock-latest", "crypto": "/news/crypto-latest", "forex": "/news/forex-latest",
}

var fmpNewsSearchPaths = map[string]string{
	"general": "/news/general-latest", "press_releases": "/news/press-releases",
	"stock": "/news/stock", "crypto": "/news/crypto", "forex": "/news/forex",
}

var fmpCalendarPaths = map[string]string{
	"earnings": "/earnings-calendar", "dividends": "/dividends-calendar",
	"splits": "/splits-calendar", "ipos": "/ipos-calendar", "economic": "/economic-calendar",
}

var fmpRatingPaths = map[string]string{
	"ratings_snapshot": "/ratings-snapshot", "ratings_historical": "/ratings-historical",
	"grades": "/grades", "grades_historical": "/grades-historical",
	"grades_summary": "/grades-summary", "grades_consensus": "/grades-consensus",
}

func (e *fmpExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	action := strings.TrimPrefix(req.ActionID, "financial_modeling_prep.")
	path, queryKeys, outputKey, required, enums, err := fmpResolveAction(action, req.Input)
	if err != nil {
		return nil, err
	}
	for _, field := range required {
		if _, err := providers.ProviderInputString(req.Input, field); err != nil {
			return nil, err
		}
	}
	for field, allowed := range enums {
		if value, present := req.Input[field]; present && value != nil {
			text, ok := value.(string)
			if !ok || !fmpContains(allowed, text) {
				return nil, contract.Errorf(contract.ErrInvalidInput, "%s is not supported.", field)
			}
		}
	}

	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Financial Modeling Prep", providers.APIKeyQuery("apikey"))
	if err != nil {
		return nil, err
	}
	query := url.Values{"apikey": {auth.QueryValue}}
	for _, key := range queryKeys {
		if value, present := req.Input[key]; present && value != nil {
			query.Set(key, fmpScalar(value))
		}
	}

	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: http.MethodGet,
		URL:    strings.TrimRight(e.baseURL, "/") + path + "?" + query.Encode(),
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	value, err := providers.ProviderJSONValue(raw)
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	if record, isRecord := value.(map[string]any); isRecord && fmpErrorPayload(record) {
		return nil, providers.ProviderRedactError(fmpStatusError(status, fmpErrorMessage(record, status)), secret)
	}
	if status < 200 || status >= 300 {
		return nil, providers.ProviderRedactError(fmpStatusError(status, fmpErrorMessage(value, status)), secret)
	}
	rows, ok := value.([]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Financial Modeling Prep payload must be an array.")
	}
	if outputKey == "" {
		return rows, nil
	}

	return fmpOutput(action, outputKey, rows, req.Input), nil
}

func fmpResolveAction(action string, input map[string]any) (string, []string, string, []string, map[string][]string, error) {
	if spec, ok := fmpSpecs[action]; ok {
		return spec.path, spec.queryKeys, spec.outputKey, spec.required, spec.enumFields, nil
	}

	switch action {
	case "get_quote":
		return "/quote", []string{"symbol"}, "quote", []string{"symbol"}, nil, nil
	case "get_asset_quote":
		assetType := providers.ProviderOptionalString(input, "assetType")
		path, ok := fmpAssetQuotePaths[assetType]
		if !ok {
			return "", nil, "", nil, nil, contract.Errorf(contract.ErrInvalidInput, "assetType is not supported.")
		}
		return path, nil, "quote", []string{"symbol", "assetType"}, nil, nil
	case "get_intraday_prices":
		interval := providers.ProviderOptionalString(input, "interval")
		path, ok := fmpIntradayPaths[interval]
		if !ok {
			return "", nil, "", nil, nil, contract.Errorf(contract.ErrInvalidInput, "interval is not supported.")
		}
		return path, []string{"symbol", "from", "to"}, "prices", []string{"symbol", "interval"}, nil, nil
	case "list_directory":
		typeValue := providers.ProviderOptionalString(input, "type")
		path, ok := fmpDirectoryPaths[typeValue]
		if !ok {
			return "", nil, "", nil, nil, contract.Errorf(contract.ErrInvalidInput, "type is not supported.")
		}
		return path, nil, "items", []string{"type"}, nil, nil
	case "get_financial_statement_growth":
		statementType := providers.ProviderOptionalString(input, "statementType")
		path, ok := fmpGrowthPaths[statementType]
		if !ok {
			return "", nil, "", nil, nil, contract.Errorf(contract.ErrInvalidInput, "statementType is not supported.")
		}
		return path, fmpStatementQuery, "rows", []string{"symbol", "statementType"}, fmpPeriodEnum, nil
	case "get_market_movers":
		typeValue := providers.ProviderOptionalString(input, "type")
		path, ok := fmpMoverPaths[typeValue]
		if !ok {
			return "", nil, "", nil, nil, contract.Errorf(contract.ErrInvalidInput, "type must be gainers, losers, or actives.")
		}
		return path, nil, "movers", []string{"type"}, nil, nil
	case "get_market_performance":
		typeValue := providers.ProviderOptionalString(input, "type")
		path, ok := fmpPerformancePaths[typeValue]
		if !ok {
			return "", nil, "", nil, nil, contract.Errorf(contract.ErrInvalidInput, "type is not supported.")
		}
		return path, nil, "rows", []string{"type"}, nil, nil
	case "get_news":
		typeValue := providers.ProviderOptionalString(input, "type")
		paths := fmpNewsLatestPaths
		if providers.ProviderOptionalString(input, "symbols") != "" {
			paths = fmpNewsSearchPaths
		}
		path, ok := paths[typeValue]
		if !ok {
			return "", nil, "", nil, nil, contract.Errorf(contract.ErrInvalidInput, "type is not supported.")
		}
		return path, append([]string{"symbols"}, fmpPageQuery...), "news", []string{"type"}, nil, nil
	case "get_calendar":
		typeValue := providers.ProviderOptionalString(input, "type")
		path, ok := fmpCalendarPaths[typeValue]
		if !ok {
			return "", nil, "", nil, nil, contract.Errorf(contract.ErrInvalidInput, "type is not supported.")
		}
		return path, fmpDateQuery, "events", []string{"type"}, nil, nil
	case "get_ratings":
		typeValue := providers.ProviderOptionalString(input, "type")
		path, ok := fmpRatingPaths[typeValue]
		if !ok {
			return "", nil, "", nil, nil, contract.Errorf(contract.ErrInvalidInput, "type is not supported.")
		}
		return path, []string{"symbol", "limit"}, "ratings", []string{"type", "symbol"}, nil, nil
	case "get_insider_trades":
		keys := []string{"symbol", "reportingCik", "transactionType", "page", "limit"}
		if providers.ProviderOptionalString(input, "symbol") == "" &&
			providers.ProviderOptionalString(input, "reportingCik") == "" &&
			providers.ProviderOptionalString(input, "transactionType") == "" {
			return "/insider-trading/latest", []string{"page", "limit"}, "trades", nil, nil, nil
		}
		return "/insider-trading/search", keys, "trades", nil, nil, nil
	case "get_congressional_trades":
		chamber := providers.ProviderOptionalString(input, "chamber")
		if chamber != "senate" && chamber != "house" {
			return "", nil, "", nil, nil, contract.Errorf(contract.ErrInvalidInput, "chamber must be senate or house.")
		}
		symbol, name := providers.ProviderOptionalString(input, "symbol"), providers.ProviderOptionalString(input, "name")
		path := "/" + chamber + "-latest"
		if symbol != "" || name != "" {
			path = "/" + chamber + "-trades"
			if name != "" {
				path += "-by-name"
			}
		}
		return path, append([]string{"symbol", "name"}, fmpPageQuery...), "trades", []string{"chamber"}, nil, nil
	case "get_sec_filings":
		query := append(fmpDateQuery, fmpPageQuery...)
		switch {
		case providers.ProviderOptionalString(input, "symbol") != "":
			return "/sec-filings-search/symbol", append(query, "symbol"), "filings", nil, nil, nil
		case providers.ProviderOptionalString(input, "cik") != "":
			return "/sec-filings-search/cik", append(query, "cik"), "filings", nil, nil, nil
		case providers.ProviderOptionalString(input, "formType") != "":
			return "/sec-filings-search/form-type", append(query, "formType"), "filings", nil, nil, nil
		default:
			return "/latest-filings", query, "filings", nil, nil, nil
		}
	case "get_technical_indicator":
		return "/technical-indicators/" + providers.JSEncode(providers.ProviderOptionalString(input, "indicator")),
			[]string{"symbol", "periodLength", "timeframe", "from", "to"}, "values",
			[]string{"symbol", "indicator"},
			map[string][]string{
				"indicator": {"sma", "ema", "wma", "dema", "tema", "rsi", "standarddeviation", "williams", "adx"},
				"timeframe": {"1min", "5min", "15min", "30min", "1hour", "4hour", "1day"},
			}, nil
	default:
		return "", nil, "", nil, nil, contract.Errorf(contract.ErrActionNotFound, "Action financial_modeling_prep.%s is not supported.", action)
	}
}

func fmpOutput(action, outputKey string, rows []any, input map[string]any) map[string]any {
	switch action {
	case "get_company_profile", "get_quote_short":
		return map[string]any{outputKey: firstRow(rows)}
	case "get_asset_quote":
		symbol := providers.ProviderOptionalString(input, "symbol")
		for _, row := range rows {
			if record, ok := row.(map[string]any); ok && record["symbol"] == symbol {
				return map[string]any{"quote": record}
			}
		}
		return map[string]any{"quote": firstRow(rows)}
	case "get_quote":
		record, ok := firstRow(rows).(map[string]any)
		if !ok {
			return map[string]any{"quote": map[string]any{}}
		}
		return map[string]any{"quote": fmpNormalizeQuote(record)}
	case "get_market_movers":
		out := make([]any, 0, len(rows))
		for _, row := range rows {
			if record, ok := row.(map[string]any); ok {
				out = append(out, fmpNormalizeQuote(record))
			}
		}
		return map[string]any{"movers": out}
	case "search_symbols":
		out := make([]any, 0, len(rows))
		for _, row := range rows {
			if record, ok := row.(map[string]any); ok {
				out = append(out, map[string]any{
					"symbol": record["symbol"], "name": record["name"], "currency": record["currency"],
					"stockExchange": record["stockExchange"], "exchangeShortName": record["exchangeShortName"],
				})
			}
		}
		return map[string]any{"results": out}
	case "get_historical_prices":
		out := make([]any, 0, len(rows))
		for _, row := range rows {
			if record, ok := row.(map[string]any); ok {
				out = append(out, map[string]any{
					"date": record["date"], "open": record["open"], "high": record["high"],
					"low": record["low"], "close": record["close"], "adjClose": record["adjClose"],
					"volume": record["volume"],
				})
			}
		}
		return map[string]any{"symbol": providers.ProviderOptionalString(input, "symbol"), "historical": out}
	default:
		return map[string]any{outputKey: rows}
	}
}

func firstRow(rows []any) any {
	if len(rows) > 0 {
		return rows[0]
	}

	return map[string]any{}
}

func fmpNormalizeQuote(record map[string]any) map[string]any {
	out := map[string]any{"symbol": record["symbol"]}
	for _, key := range []string{"name", "exchange"} {
		if value, ok := record[key].(string); ok {
			out[key] = value
		}
	}
	for _, key := range []string{
		"price", "change", "changesPercentage", "dayLow", "dayHigh", "yearHigh",
		"yearLow", "marketCap", "volume", "avgVolume", "open", "previousClose",
	} {
		if value, ok, err := providers.ProviderOptionalNumber(record, key); err == nil && ok {
			out[key] = value
		}
	}
	if timestamp, ok, err := providers.ProviderOptionalInt(record, "timestamp"); err == nil && ok {
		out["timestamp"] = timestamp
	}

	return out
}

func fmpContains(values []string, target string) bool {
	for _, value := range values {
		if value == target {
			return true
		}
	}

	return false
}

func fmpScalar(value any) string {
	switch v := value.(type) {
	case string:
		return v
	case bool:
		return strconv.FormatBool(v)
	case float64:
		return strconv.FormatFloat(v, 'f', -1, 64)
	case int:
		return strconv.Itoa(v)
	default:
		return ""
	}
}

func fmpErrorPayload(record map[string]any) bool {
	for _, key := range []string{"error", "message", "Error Message"} {
		if _, ok := record[key].(string); ok {
			return true
		}
	}

	return false
}

func fmpErrorMessage(value any, status int) string {
	if text, ok := value.(string); ok && strings.TrimSpace(text) != "" {
		return strings.TrimSpace(text)
	}
	record, ok := value.(map[string]any)
	if !ok {
		return "Financial Modeling Prep request failed with status " + strconv.Itoa(status)
	}
	for _, key := range []string{"error", "message", "Error Message"} {
		if message, ok := record[key].(string); ok && strings.TrimSpace(message) != "" {
			return strings.TrimSpace(message)
		}
	}

	return "Financial Modeling Prep request failed with status " + strconv.Itoa(status)
}

func fmpStatusError(status int, message string) error {
	lower := strings.ToLower(message)
	if status == http.StatusTooManyRequests || strings.Contains(lower, "rate limit") || strings.Contains(lower, "limit exceeded") {
		return &contract.RuntimeError{Code: "rate_limited", Status: http.StatusTooManyRequests, Message: message}
	}
	if status == http.StatusPaymentRequired || strings.Contains(lower, "restricted endpoint") || strings.Contains(lower, "upgrade your plan") {
		return providers.ProviderStatusError(http.StatusBadRequest, message)
	}
	if status == http.StatusBadRequest || status == http.StatusNotFound || status == http.StatusUnprocessableEntity {
		return providers.ProviderStatusError(status, message)
	}

	return providers.ProviderStatusError(http.StatusBadGateway, message)
}
