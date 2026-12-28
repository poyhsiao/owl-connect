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

const twelvedataAPIBaseURL = "https://api.twelvedata.com"

type TwelveDataRoute struct {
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

var twelvedataRequiredFields = map[string][]string{
	"twelve_data.earliest_timestamp": []string{"interval"},
	"twelve_data.eod":                nil,
	"twelve_data.exchanges":          nil,
	"twelve_data.forex_pairs":        nil,
	"twelve_data.market_movers":      []string{"market"},
	"twelve_data.market_state":       nil,
	"twelve_data.price":              nil,
	"twelve_data.profile":            nil,
	"twelve_data.quote":              nil,
	"twelve_data.stocks":             nil,
	"twelve_data.symbol_search":      []string{"symbol"},
	"twelve_data.time_series":        []string{"interval"},
}

var twelvedataRoutes = map[string]TwelveDataRoute{
	"twelve_data.earliest_timestamp": {
		Method: "GET",
		Path:   "/earliest_timestamp",
		QueryMap: map[string]string{
			"cusip":    "cusip",
			"exchange": "exchange",
			"figi":     "figi",
			"interval": "interval",
			"isin":     "isin",
			"mic_code": "micCode",
			"symbol":   "symbol",
			"timezone": "timezone",
		},
	},
	"twelve_data.eod": {
		Method: "GET",
		Path:   "/eod",
		QueryMap: map[string]string{
			"country":  "country",
			"cusip":    "cusip",
			"date":     "date",
			"dp":       "dp",
			"exchange": "exchange",
			"figi":     "figi",
			"isin":     "isin",
			"mic_code": "micCode",
			"prepost":  "prepost",
			"symbol":   "symbol",
			"type":     "type",
		},
	},
	"twelve_data.exchanges": {
		Method: "GET",
		Path:   "/exchanges",
		QueryMap: map[string]string{
			"code":      "code",
			"country":   "country",
			"name":      "name",
			"show_plan": "showPlan",
			"type":      "type",
		},
	},
	"twelve_data.forex_pairs": {
		Method: "GET",
		Path:   "/forex_pairs",
		QueryMap: map[string]string{
			"currency_base":  "currencyBase",
			"currency_quote": "currencyQuote",
			"symbol":         "symbol",
		},
	},
	"twelve_data.market_movers": {
		Method:   "GET",
		Path:     "/market_movers/{market}",
		PathKeys: []string{"market"},
		QueryMap: map[string]string{
			"country":            "country",
			"direction":          "direction",
			"dp":                 "dp",
			"outputsize":         "outputSize",
			"price_greater_than": "priceGreaterThan",
		},
	},
	"twelve_data.market_state": {
		Method: "GET",
		Path:   "/market_state",
		QueryMap: map[string]string{
			"code":     "code",
			"country":  "country",
			"exchange": "exchange",
		},
	},
	"twelve_data.price": {
		Method: "GET",
		Path:   "/price",
		QueryMap: map[string]string{
			"country":  "country",
			"cusip":    "cusip",
			"dp":       "dp",
			"exchange": "exchange",
			"figi":     "figi",
			"isin":     "isin",
			"mic_code": "micCode",
			"prepost":  "prepost",
			"symbol":   "symbol",
			"type":     "type",
		},
	},
	"twelve_data.profile": {
		Method: "GET",
		Path:   "/profile",
		QueryMap: map[string]string{
			"country":  "country",
			"cusip":    "cusip",
			"exchange": "exchange",
			"figi":     "figi",
			"isin":     "isin",
			"mic_code": "micCode",
			"symbol":   "symbol",
		},
	},
	"twelve_data.quote": {
		Method: "GET",
		Path:   "/quote",
		QueryMap: map[string]string{
			"country":            "country",
			"cusip":              "cusip",
			"dp":                 "dp",
			"eod":                "eod",
			"exchange":           "exchange",
			"figi":               "figi",
			"interval":           "interval",
			"isin":               "isin",
			"mic_code":           "micCode",
			"prepost":            "prepost",
			"rolling_period":     "rollingPeriod",
			"symbol":             "symbol",
			"timezone":           "timezone",
			"type":               "type",
			"volume_time_period": "volumeTimePeriod",
		},
	},
	"twelve_data.stocks": {
		Method: "GET",
		Path:   "/stocks",
		QueryMap: map[string]string{
			"cik":              "cik",
			"country":          "country",
			"cusip":            "cusip",
			"exchange":         "exchange",
			"figi":             "figi",
			"include_delisted": "includeDelisted",
			"isin":             "isin",
			"mic_code":         "micCode",
			"show_plan":        "showPlan",
			"symbol":           "symbol",
			"type":             "type",
		},
	},
	"twelve_data.symbol_search": {
		Method: "GET",
		Path:   "/symbol_search",
		QueryMap: map[string]string{
			"outputsize": "outputSize",
			"show_plan":  "showPlan",
			"symbol":     "symbol",
		},
	},
	"twelve_data.time_series": {
		Method: "GET",
		Path:   "/time_series",
		QueryMap: map[string]string{
			"adjust":         "adjust",
			"country":        "country",
			"cusip":          "cusip",
			"date":           "date",
			"dp":             "dp",
			"end_date":       "endDate",
			"exchange":       "exchange",
			"figi":           "figi",
			"interval":       "interval",
			"isin":           "isin",
			"mic_code":       "micCode",
			"order":          "order",
			"outputsize":     "outputSize",
			"prepost":        "prepost",
			"previous_close": "previousClose",
			"start_date":     "startDate",
			"symbol":         "symbol",
			"timezone":       "timezone",
			"type":           "type",
		},
	},
}

type TwelveDataExecutor struct {
	client  *http.Client
	baseURL string
}

func NewTwelveDataExecutor() *TwelveDataExecutor {
	return &TwelveDataExecutor{client: http.DefaultClient, baseURL: twelvedataAPIBaseURL}
}

func (e *TwelveDataExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	route, ok := twelvedataRoutes[req.ActionID]
	if !ok {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	secret, err := providers.ProviderAPIKey(req.Credentials, "twelve_data", true)
	if err != nil {
		return nil, err
	}

	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	for _, field := range twelvedataRequiredFields[req.ActionID] {
		if err := twelvedataRequireField(input, field); err != nil {
			return nil, err
		}
	}
	for _, field := range route.ExtraRequired {
		if err := twelvedataRequireField(input, field); err != nil {
			return nil, err
		}
	}

	if twelveDataSelectorActions[req.ActionID] && !twelveDataHasSelector(input) {
		return nil, contract.Errorf(contract.ErrInvalidInput, "At least one of symbol, figi, isin, or cusip is required.")
	}

	path := route.Path
	for _, key := range route.PathKeys {
		value, err := twelvedataPathValue(input, key)
		if err != nil {
			return nil, err
		}
		path = strings.ReplaceAll(path, "{"+key+"}", value)
	}
	for segment, key := range route.PathMap {
		value, err := twelvedataPathValue(input, key)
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
	headers := map[string]string{"accept": "application/json", "authorization": "apikey " + secret}

	body, err := twelvedataBuildBody(input, route, secret)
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
		return nil, providers.ProviderRedactError(twelvedataStatusError(status, providers.ProviderJSONErrorMessage(raw, "message", "error", "detail", "error_description", "title")), secret)
	}
	if parseErr != nil {
		if len(strings.TrimSpace(string(raw))) == 0 {
			return map[string]any{}, nil
		}
		return nil, providers.ProviderRedactError(contract.Errorf(contract.ErrProviderRequest, "twelve_data"+" returned invalid JSON."), secret)
	}
	if route.OutputKey != "" {
		record, ok := payload.(map[string]any)
		if !ok {
			return nil, providers.ProviderRedactError(providers.ProviderStatusError(http.StatusBadGateway, "twelve_data"+" returned invalid JSON."), secret)
		}
		payload = record[route.OutputKey]
	}

	return payload, nil
}

func twelvedataBuildBody(input map[string]any, route TwelveDataRoute, secret string) (any, error) {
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

func twelvedataRequireField(input map[string]any, name string) error {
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

func twelvedataPathValue(input map[string]any, name string) (string, error) {
	if err := twelvedataRequireField(input, name); err != nil {
		return "", err
	}
	return strings.ReplaceAll(url.QueryEscape(providers.ProviderStringValue(input[name])), "+", "%20"), nil
}

func twelvedataStatusError(status int, message string) error {
	if status == http.StatusTooManyRequests {
		return &contract.RuntimeError{Code: "rate_limited", Status: status, Message: message}
	}
	if status == http.StatusBadRequest || status == http.StatusNotFound || status == http.StatusConflict || status == http.StatusUnprocessableEntity {
		return contract.Errorf(contract.ErrInvalidInput, "%s", message)
	}
	return providers.ProviderStatusError(status, message)
}

var twelveDataSelectorActions = map[string]bool{
	"twelve_data.price": true, "twelve_data.quote": true, "twelve_data.eod": true,
	"twelve_data.time_series": true, "twelve_data.profile": true, "twelve_data.earliest_timestamp": true,
}

func twelveDataHasSelector(input map[string]any) bool {
	for _, key := range []string{"symbol", "figi", "isin", "cusip"} {
		if providers.ProviderStringValue(input[key]) != "" {
			return true
		}
	}
	return false
}
