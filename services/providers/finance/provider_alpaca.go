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

const alpacaAPIBaseURL = "https://api.alpaca.markets"

type AlpacaRoute struct {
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

var alpacaRequiredFields = map[string][]string{
	"alpaca.get_account":                   nil,
	"alpaca.get_account_config":            nil,
	"alpaca.get_account_portfolio_history": nil,
	"alpaca.get_asset":                     nil,
	"alpaca.get_crypto_bars":               []string{"symbols", "timeframe"},
	"alpaca.get_crypto_snapshots":          []string{"symbols"},
	"alpaca.get_market_calendar":           nil,
	"alpaca.get_market_clock":              nil,
	"alpaca.get_option_contract":           nil,
	"alpaca.get_order":                     nil,
	"alpaca.get_position":                  nil,
	"alpaca.get_stock_bars":                []string{"symbols", "timeframe"},
	"alpaca.get_stock_snapshots":           []string{"symbols"},
	"alpaca.get_watchlist":                 nil,
	"alpaca.list_account_activities":       nil,
	"alpaca.list_assets":                   nil,
	"alpaca.list_corporate_actions":        nil,
	"alpaca.list_news":                     nil,
	"alpaca.list_option_contracts":         nil,
	"alpaca.list_orders":                   nil,
	"alpaca.list_positions":                nil,
	"alpaca.list_watchlists":               nil,
}

var alpacaRoutes = map[string]AlpacaRoute{
	"alpaca.get_account": {
		Method: "GET",
		Path:   "/v2/account",
	},
	"alpaca.get_account_config": {
		Method: "GET",
		Path:   "/v2/account/configurations",
	},
	"alpaca.get_account_portfolio_history": {
		Method: "GET",
		Path:   "/v2/account/portfolio/history",
		Query:  []string{"period", "timeframe", "intradayReporting", "start", "end", "pnlReset", "cashflowTypes"},
	},
	"alpaca.get_asset": {
		Method:   "GET",
		Path:     "/v2/assets/{symbolOrAssetId}",
		PathKeys: []string{"symbolOrAssetId"},
	},
	"alpaca.get_crypto_bars": {
		Method: "GET",
		Path:   "/v1beta3/crypto/{location}/bars",
		PathMap: map[string]string{
			"location": "location",
		},
		Query:    []string{"timeframe", "start", "end", "limit", "sort", "pageToken"},
		QueryCSV: []string{"symbols"},
	},
	"alpaca.get_crypto_snapshots": {
		Method: "GET",
		Path:   "/v1beta3/crypto/{location}/snapshots",
		PathMap: map[string]string{
			"location": "location",
		},
		QueryCSV: []string{"symbols"},
	},
	"alpaca.get_market_calendar": {
		Method: "GET",
		Path:   "/v2/calendar",
		Query:  []string{"start", "end", "dateType"},
	},
	"alpaca.get_market_clock": {
		Method: "GET",
		Path:   "/v2/clock",
	},
	"alpaca.get_option_contract": {
		Method:   "GET",
		Path:     "/v2/options/contracts/{symbolOrId}",
		PathKeys: []string{"symbolOrId"},
	},
	"alpaca.get_order": {
		Method:   "GET",
		Path:     "/v2/orders/{orderId}",
		PathKeys: []string{"orderId"},
	},
	"alpaca.get_position": {
		Method:   "GET",
		Path:     "/v2/positions/{symbolOrAssetId}",
		PathKeys: []string{"symbolOrAssetId"},
	},
	"alpaca.get_stock_bars": {
		Method:   "GET",
		Path:     "/v2/stocks/bars",
		Query:    []string{"timeframe", "start", "end", "limit", "adjustment", "feed", "sort", "pageToken", "asof", "currency"},
		QueryCSV: []string{"symbols"},
	},
	"alpaca.get_stock_snapshots": {
		Method:   "GET",
		Path:     "/v2/stocks/snapshots",
		Query:    []string{"feed", "currency"},
		QueryCSV: []string{"symbols"},
	},
	"alpaca.get_watchlist": {
		Method:   "GET",
		Path:     "/v2/watchlists/{watchlistId}",
		PathKeys: []string{"watchlistId"},
	},
	"alpaca.list_account_activities": {
		Method: "GET",
		Path:   "/v2/account/activities",
	},
	"alpaca.list_assets": {
		Method: "GET",
		Path:   "/v2/assets",
		Query:  []string{"status", "assetClass", "attributes"},
	},
	"alpaca.list_corporate_actions": {
		Method: "GET",
		Path:   "/v1/corporate-actions",
	},
	"alpaca.list_news": {
		Method:   "GET",
		Path:     "/v1beta1/news",
		Query:    []string{"limit", "includeContent", "excludeContentless", "start", "end", "sort", "pageToken"},
		QueryCSV: []string{"symbols"},
	},
	"alpaca.list_option_contracts": {
		Method:   "GET",
		Path:     "/v2/options/contracts",
		Query:    []string{"showDeliverables", "status", "expirationDate", "expirationDateGte", "expirationDateLte", "rootSymbol", "type", "style", "strikePriceGte", "strikePriceLte", "pageToken", "limit", "ppind"},
		QueryCSV: []string{"underlyingSymbols"},
	},
	"alpaca.list_orders": {
		Method: "GET",
		Path:   "/v2/orders",
		Query:  []string{"status", "limit", "after", "until", "direction", "nested", "symbols"},
	},
	"alpaca.list_positions": {
		Method: "GET",
		Path:   "/v2/positions",
	},
	"alpaca.list_watchlists": {
		Method: "GET",
		Path:   "/v2/watchlists",
	},
}

type AlpacaExecutor struct {
	client  *http.Client
	baseURL string
}

func NewAlpacaExecutor() *AlpacaExecutor {
	return &AlpacaExecutor{client: http.DefaultClient, baseURL: alpacaAPIBaseURL}
}

func (e *AlpacaExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	route, ok := alpacaRoutes[req.ActionID]
	if !ok {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	secret, tokenType, oauthValues, err := providers.ProviderOAuthCredential(req.Credentials, "Alpaca")
	if err != nil {
		return nil, err
	}
	_, _ = tokenType, oauthValues

	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	for _, field := range alpacaRequiredFields[req.ActionID] {
		if err := alpacaRequireField(input, field); err != nil {
			return nil, err
		}
	}
	for _, field := range route.ExtraRequired {
		if err := alpacaRequireField(input, field); err != nil {
			return nil, err
		}
	}

	path := route.Path

	for _, key := range route.PathKeys {
		value, err := alpacaPathValue(input, key)
		if err != nil {
			return nil, err
		}
		path = strings.ReplaceAll(path, "{"+key+"}", value)
	}
	for segment, key := range route.PathMap {
		value, err := alpacaPathValue(input, key)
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
	headers := map[string]string{"accept": "application/json", "authorization": tokenType + " " + secret}

	body, err := alpacaBuildBody(input, route, secret)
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
		return nil, providers.ProviderRedactError(alpacaStatusError(status, providers.ProviderJSONErrorMessage(raw, "message", "error", "detail", "error_description", "title")), secret)
	}
	if parseErr != nil {
		if len(strings.TrimSpace(string(raw))) == 0 {
			return map[string]any{}, nil
		}
		return nil, providers.ProviderRedactError(contract.Errorf(contract.ErrProviderRequest, "Alpaca"+" returned invalid JSON."), secret)
	}
	if route.OutputKey != "" {
		record, ok := payload.(map[string]any)
		if !ok {
			return nil, providers.ProviderRedactError(providers.ProviderStatusError(http.StatusBadGateway, "Alpaca"+" returned invalid JSON."), secret)
		}
		payload = record[route.OutputKey]
	}

	if payload == nil {
		return map[string]any{}, nil
	}
	return payload, nil
}

func alpacaBuildBody(input map[string]any, route AlpacaRoute, secret string) (any, error) {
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

func alpacaRequireField(input map[string]any, name string) error {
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

func alpacaPathValue(input map[string]any, name string) (string, error) {
	if err := alpacaRequireField(input, name); err != nil {
		return "", err
	}
	return strings.ReplaceAll(url.QueryEscape(providers.ProviderStringValue(input[name])), "+", "%20"), nil
}

func alpacaStatusError(status int, message string) error {
	if status == http.StatusTooManyRequests {
		return &contract.RuntimeError{Code: "rate_limited", Status: status, Message: message}
	}
	if status == http.StatusBadRequest || status == http.StatusNotFound || status == http.StatusConflict || status == http.StatusUnprocessableEntity {
		return contract.Errorf(contract.ErrInvalidInput, "%s", message)
	}
	return providers.ProviderStatusError(status, message)
}
