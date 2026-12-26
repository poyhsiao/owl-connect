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

const finageDefaultBaseURL = "https://api.finage.co.uk"

type finageExecutor struct {
	client  *http.Client
	baseURL string
}

func NewFinageExecutor() *finageExecutor {
	return &finageExecutor{client: http.DefaultClient, baseURL: finageDefaultBaseURL}
}

func (e *finageExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Finage", providers.APIKeyQuery("apikey"))
	if err != nil {
		return nil, err
	}

	path := ""
	query := url.Values{"apikey": {auth.QueryValue}}
	switch req.ActionID {
	case "finage.list_stock_symbols":
		path = "/symbol-list/us-stock"
		if value, ok, err := providers.ProviderOptionalInt(req.Input, "page"); err != nil {
			return nil, err
		} else if ok {
			query.Set("page", strconv.Itoa(value))
		}
		if value := providers.ProviderOptionalString(req.Input, "search"); value != "" {
			query.Set("search", value)
		}
	case "finage.get_last_quote":
		symbol, err := providers.ProviderInputString(req.Input, "symbol")
		if err != nil {
			return nil, err
		}
		path = "/last/stock/" + providers.JSEncode(symbol)
	case "finage.get_last_trade":
		symbol, err := providers.ProviderInputString(req.Input, "symbol")
		if err != nil {
			return nil, err
		}
		path = "/last/trade/stock/" + providers.JSEncode(symbol)
	case "finage.get_aggregates":
		symbol, err := providers.ProviderInputString(req.Input, "symbol")
		if err != nil {
			return nil, err
		}
		multiplier, ok, err := providers.ProviderOptionalInt(req.Input, "multiplier")
		if err != nil || !ok {
			return nil, contract.Errorf(contract.ErrInvalidInput, "multiplier must be an integer.")
		}
		timespan, err := providers.ProviderInputString(req.Input, "timespan")
		if err != nil {
			return nil, err
		}
		dateFrom, err := providers.ProviderInputString(req.Input, "dateFrom")
		if err != nil {
			return nil, err
		}
		dateTo, err := providers.ProviderInputString(req.Input, "dateTo")
		if err != nil {
			return nil, err
		}
		if dateFrom > dateTo {
			return nil, contract.Errorf(contract.ErrInvalidInput, "dateTo must be greater than or equal to dateFrom.")
		}
		path = "/agg/stock/" + providers.JSEncode(symbol) + "/" + strconv.Itoa(multiplier) + "/" +
			providers.JSEncode(timespan) + "/" + providers.JSEncode(dateFrom) + "/" + providers.JSEncode(dateTo)
		if value, ok, err := providers.ProviderOptionalInt(req.Input, "limit"); err != nil {
			return nil, err
		} else if ok {
			query.Set("limit", strconv.Itoa(value))
		}
		if value := providers.ProviderOptionalString(req.Input, "sort"); value != "" {
			query.Set("sort", value)
		}
	case "finage.get_previous_close":
		symbol, err := providers.ProviderInputString(req.Input, "symbol")
		if err != nil {
			return nil, err
		}
		path = "/agg/stock/prev-close/" + providers.JSEncode(symbol)
	case "finage.get_snapshot":
		rawSymbols, ok := req.Input["symbols"].([]any)
		if !ok || len(rawSymbols) == 0 {
			return nil, contract.Errorf(contract.ErrInvalidInput, "symbols must be a non-empty string array.")
		}
		symbols := make([]string, 0, len(rawSymbols))
		for _, item := range rawSymbols {
			symbol, ok := item.(string)
			if !ok || strings.TrimSpace(symbol) == "" {
				return nil, contract.Errorf(contract.ErrInvalidInput, "symbols must contain non-empty strings.")
			}
			symbols = append(symbols, symbol)
		}
		includeQuotes := true
		if value, ok := req.Input["includeQuotes"].(bool); ok {
			includeQuotes = value
		} else if req.Input["includeQuotes"] != nil {
			return nil, contract.Errorf(contract.ErrInvalidInput, "includeQuotes must be a boolean.")
		}
		includeTrades := false
		if value, ok := req.Input["includeTrades"].(bool); ok {
			includeTrades = value
		} else if req.Input["includeTrades"] != nil {
			return nil, contract.Errorf(contract.ErrInvalidInput, "includeTrades must be a boolean.")
		}
		if !includeQuotes && !includeTrades {
			return nil, contract.Errorf(contract.ErrInvalidInput, "at least one of includeQuotes or includeTrades must be enabled.")
		}
		path = "/snapshot/stock"
		query.Set("quotes", strconv.FormatBool(includeQuotes))
		query.Set("trades", strconv.FormatBool(includeTrades))
		query.Set("symbols", strings.Join(symbols, ","))
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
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
	record, isRecord := value.(map[string]any)
	if !isRecord {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Finage returned a non-object JSON response.")
	}
	if status < 200 || status >= 300 || finageErrorPayload(record) {
		return nil, providers.ProviderStatusError(status, providers.ProviderRedactKey(finageErrorMessage(record, status), secret))
	}

	switch req.ActionID {
	case "finage.list_stock_symbols":
		page, ok, err := providers.ProviderOptionalInt(record, "page")
		if err != nil || !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Finage response is missing page.")
		}
		symbols, err := finageRecords(record["symbols"], "symbols")
		if err != nil {
			return nil, err
		}
		out := make([]any, 0, len(symbols))
		for _, item := range symbols {
			out = append(out, map[string]any{
				"symbol": finageRequiredString(item, "symbol"),
				"name":   finageRequiredString(item, "name"),
			})
		}
		return map[string]any{"page": page, "symbols": out}, nil
	case "finage.get_last_quote":
		return finageNormalizeQuote(record)
	case "finage.get_last_trade":
		return finageNormalizeTrade(record)
	case "finage.get_aggregates", "finage.get_previous_close":
		return finageNormalizeAggregates(record)
	case "finage.get_snapshot":
		total, ok, err := providers.ProviderOptionalInt(record, "totalResults")
		if err != nil || !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Finage response is missing totalResults.")
		}
		quotes := []any{}
		if query.Get("quotes") == "true" {
			items, err := finageRecords(record["lastQuotes"], "lastQuotes")
			if err != nil {
				return nil, err
			}
			for _, item := range items {
				quote, err := finageNormalizeSnapshotQuote(item)
				if err != nil {
					return nil, err
				}
				quotes = append(quotes, quote)
			}
		}
		trades := []any{}
		if query.Get("trades") == "true" {
			items, err := finageRecords(record["lastTrades"], "lastTrades")
			if err != nil {
				return nil, err
			}
			for _, item := range items {
				trade, err := finageNormalizeSnapshotTrade(item)
				if err != nil {
					return nil, err
				}
				trades = append(trades, trade)
			}
		}
		return map[string]any{"totalResults": total, "lastQuotes": quotes, "lastTrades": trades}, nil
	default:
		return record, nil
	}
}

func finageErrorPayload(record map[string]any) bool {
	if record["error"] != nil || record["message"] != nil {
		return true
	}
	status, _ := record["status"].(string)

	return status == "error"
}

func finageErrorMessage(record map[string]any, status int) string {
	if record == nil {
		return ""
	}
	for _, key := range []string{"error", "message"} {
		if message, ok := record[key].(string); ok && strings.TrimSpace(message) != "" {
			return strings.TrimSpace(message)
		}
	}

	return "Finage request failed with status " + strconv.Itoa(status)
}

func finageRecords(value any, label string) ([]map[string]any, error) {
	if value == nil {
		return []map[string]any{}, nil
	}
	items, ok := value.([]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Finage response %s is not an array.", label)
	}
	out := make([]map[string]any, 0, len(items))
	for _, item := range items {
		record, ok := item.(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Finage response %s contains an invalid item.", label)
		}
		out = append(out, record)
	}

	return out, nil
}

func finageRequiredString(record map[string]any, field string) string {
	value, _ := record[field].(string)

	return value
}

func finageRequiredFloat(record map[string]any, field string) (float64, error) {
	value, ok, err := providers.ProviderOptionalNumber(record, field)
	if err != nil || !ok {
		return 0, contract.Errorf(contract.ErrProviderRequest, "Finage response field %s must be a number.", field)
	}

	return value, nil
}

func finageRequiredInt(record map[string]any, field string) (int, error) {
	value, ok, err := providers.ProviderOptionalInt(record, field)
	if err != nil || !ok {
		return 0, contract.Errorf(contract.ErrProviderRequest, "Finage response field %s must be an integer.", field)
	}

	return value, nil
}

func finageNormalizeQuote(record map[string]any) (any, error) {
	ask, err := finageRequiredFloat(record, "ask")
	if err != nil {
		return nil, err
	}
	bid, err := finageRequiredFloat(record, "bid")
	if err != nil {
		return nil, err
	}
	askSize, err := finageRequiredInt(record, "asize")
	if err != nil {
		return nil, err
	}
	bidSize, err := finageRequiredInt(record, "bsize")
	if err != nil {
		return nil, err
	}
	timestamp, err := finageRequiredInt(record, "timestamp")
	if err != nil {
		return nil, err
	}

	return map[string]any{
		"symbol": finageRequiredString(record, "symbol"),
		"ask":    ask, "bid": bid, "askSize": askSize, "bidSize": bidSize, "timestamp": timestamp,
	}, nil
}

func finageNormalizeTrade(record map[string]any) (any, error) {
	price, err := finageRequiredFloat(record, "price")
	if err != nil {
		return nil, err
	}
	tradeSize, err := finageRequiredInt(record, "size")
	if err != nil {
		return nil, err
	}
	timestamp, err := finageRequiredInt(record, "timestamp")
	if err != nil {
		return nil, err
	}

	return map[string]any{
		"symbol": finageRequiredString(record, "symbol"),
		"price":  price, "tradeSize": tradeSize, "timestamp": timestamp,
	}, nil
}

func finageNormalizeAggregates(record map[string]any) (any, error) {
	items, err := finageRecords(record["results"], "results")
	if err != nil {
		return nil, err
	}
	results := make([]any, 0, len(items))
	for _, item := range items {
		bar := map[string]any{}
		for _, key := range []string{"o", "h", "l", "c", "v"} {
			value, err := finageRequiredFloat(item, key)
			if err != nil {
				return nil, err
			}
			bar[key] = value
		}
		timestamp, err := finageRequiredInt(item, "t")
		if err != nil {
			return nil, err
		}
		results = append(results, map[string]any{
			"open": bar["o"], "high": bar["h"], "low": bar["l"], "close": bar["c"],
			"volume": bar["v"], "timestamp": timestamp,
		})
	}
	total := len(results)
	if value, ok, err := providers.ProviderOptionalInt(record, "totalResults"); err != nil {
		return nil, err
	} else if ok {
		total = value
	}

	return map[string]any{"symbol": finageRequiredString(record, "symbol"), "totalResults": total, "results": results}, nil
}

func finageNormalizeSnapshotQuote(record map[string]any) (any, error) {
	ask, err := finageRequiredFloat(record, "a")
	if err != nil {
		return nil, err
	}
	bid, err := finageRequiredFloat(record, "b")
	if err != nil {
		return nil, err
	}
	askSize, err := finageRequiredInt(record, "asz")
	if err != nil {
		return nil, err
	}
	bidSize, err := finageRequiredInt(record, "bsz")
	if err != nil {
		return nil, err
	}
	timestamp, err := finageRequiredInt(record, "t")
	if err != nil {
		return nil, err
	}

	return map[string]any{
		"symbol": finageRequiredString(record, "s"),
		"ask":    ask, "bid": bid, "askSize": askSize, "bidSize": bidSize, "timestamp": timestamp,
	}, nil
}

func finageNormalizeSnapshotTrade(record map[string]any) (any, error) {
	price, err := finageRequiredFloat(record, "p")
	if err != nil {
		return nil, err
	}
	tradeSize, err := finageRequiredInt(record, "sz")
	if err != nil {
		return nil, err
	}
	timestamp, err := finageRequiredInt(record, "t")
	if err != nil {
		return nil, err
	}

	return map[string]any{
		"symbol": finageRequiredString(record, "s"),
		"price":  price, "tradeSize": tradeSize, "timestamp": timestamp,
	}, nil
}
