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

const futunnAPIBaseURL = "https://webapi.futunn.com"

type FutunnRoute struct {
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

var futunnRequiredFields = map[string][]string{
	"futunn.get_account_funds":          []string{"accountId", "currency"},
	"futunn.get_capital_distribution":   []string{"symbol"},
	"futunn.get_capital_flow":           []string{"symbol"},
	"futunn.get_capital_flow_history":   []string{"symbol"},
	"futunn.get_financial_statements":   []string{"symbol"},
	"futunn.get_history_kline":          []string{"symbol", "end"},
	"futunn.get_market_snapshot":        []string{"symbols"},
	"futunn.get_market_state":           []string{"symbols"},
	"futunn.get_operational_efficiency": []string{"symbol"},
	"futunn.get_order_details":          []string{"accountId", "exchange", "orderIds"},
	"futunn.get_revenue_breakdown":      []string{"symbol"},
	"futunn.get_security_info":          []string{"symbols"},
	"futunn.get_valuation":              []string{"symbol"},
	"futunn.list_accounts":              nil,
	"futunn.list_history_deals":         []string{"accountId", "market"},
	"futunn.list_history_orders":        []string{"accountId", "market"},
	"futunn.list_open_orders":           []string{"accountId", "market"},
	"futunn.list_positions":             []string{"accountId"},
	"futunn.list_today_deals":           []string{"accountId", "market"},
	"futunn.list_trading_days":          []string{"market", "start", "end"},
	"futunn.screen_stocks":              []string{"screenQueries"},
	"futunn.search_community":           []string{"keyword"},
	"futunn.search_news":                []string{"keyword"},
}

var futunnRoutes = map[string]FutunnRoute{
	"futunn.get_account_funds": {
		Method: "GET",
		Path:   "/api/v1.0/accounts/{accountId}/funds",
		PathMap: map[string]string{
			"{accountId}": "accountId",
		},
	},
	"futunn.get_capital_distribution": {
		Method: "GET",
		Path:   "/api/v1.0/quote/{symbol}/capital-distribution",
		PathMap: map[string]string{
			"{symbol}": "symbol",
		},
	},
	"futunn.get_capital_flow": {
		Method: "GET",
		Path:   "/api/v1.0/quote/{symbol}/capital-flow",
		PathMap: map[string]string{
			"{symbol}": "symbol",
		},
	},
	"futunn.get_capital_flow_history": {
		Method: "GET",
		Path:   "/api/v1.0/quote/{symbol}/capital-flow/history",
		PathMap: map[string]string{
			"{symbol}": "symbol",
		},
	},
	"futunn.get_financial_statements": {
		Method: "GET",
		Path:   "/api/v1.0/quote/{symbol}/financials/statements",
		PathMap: map[string]string{
			"{symbol}": "symbol",
		},
	},
	"futunn.get_history_kline": {
		Method: "GET",
		Path:   "/api/v1.0/quote/{symbol}/history-kline",
		PathMap: map[string]string{
			"{symbol}": "symbol",
		},
	},
	"futunn.get_market_snapshot": {
		Method: "POST",
		Path:   "/api/v1.0/quote/snapshot",
		Body:   []string{"symbols"},
	},
	"futunn.get_market_state": {
		Method: "GET",
		Path:   "/api/v1.0/quote/market-state",
	},
	"futunn.get_operational_efficiency": {
		Method: "GET",
		Path:   "/api/v1.0/quote/{symbol}/company/operational-efficiency",
		PathMap: map[string]string{
			"{symbol}": "symbol",
		},
	},
	"futunn.get_order_details": {
		Method: "GET",
		Path:   "/api/v1.0/accounts/{accountId}/orders/details",
		PathMap: map[string]string{
			"{accountId}": "accountId",
		},
	},
	"futunn.get_revenue_breakdown": {
		Method: "GET",
		Path:   "/api/v1.0/quote/{symbol}/financials/revenue-breakdown",
		PathMap: map[string]string{
			"{symbol}": "symbol",
		},
	},
	"futunn.get_security_info": {
		Method: "POST",
		Path:   "/api/v1.0/quote/stock-basicinfo",
		Body:   []string{"symbols"},
	},
	"futunn.get_valuation": {
		Method: "GET",
		Path:   "/api/v1.0/quote/{symbol}/valuation/detail",
		PathMap: map[string]string{
			"{symbol}": "symbol",
		},
	},
	"futunn.list_accounts": {
		Method: "GET",
		Path:   "/api/v1.0/accounts/authorized_trd_accs",
	},
	"futunn.list_history_deals": {
		Method: "GET",
		Path:   "/api/v1.0/accounts/{accountId}/fills_history",
		PathMap: map[string]string{
			"{accountId}": "accountId",
		},
	},
	"futunn.list_history_orders": {
		Method: "GET",
		Path:   "/api/v1.0/accounts/{accountId}/orders_history",
		PathMap: map[string]string{
			"{accountId}": "accountId",
		},
	},
	"futunn.list_open_orders": {
		Method: "GET",
		Path:   "/api/v1.0/accounts/{accountId}/orders",
		PathMap: map[string]string{
			"{accountId}": "accountId",
		},
	},
	"futunn.list_positions": {
		Method: "GET",
		Path:   "/api/v1.0/accounts/{accountId}/positions",
		PathMap: map[string]string{
			"{accountId}": "accountId",
		},
	},
	"futunn.list_today_deals": {
		Method: "GET",
		Path:   "/api/v1.0/accounts/{accountId}/order_fills",
		PathMap: map[string]string{
			"{accountId}": "accountId",
		},
	},
	"futunn.list_trading_days": {
		Method: "GET",
		Path:   "/api/v1.0/quote/trading-days",
	},
	"futunn.screen_stocks": {
		Method: "POST",
		Path:   "/api/v1.0/quote/stock-screen",
		Body:   []string{"screenQueries", "retrieveQueries", "sort", "sorts", "nextKey", "limit", "watchlistStockIds", "holdingStockIds", "userStockListMode"},
	},
	"futunn.search_community": {
		Method: "GET",
		Path:   "/api/v1.0/quote/find-community",
	},
	"futunn.search_news": {
		Method: "GET",
		Path:   "/api/v1.0/quote/find-news",
	},
}

type FutunnExecutor struct {
	client  *http.Client
	baseURL string
}

func NewFutunnExecutor() *FutunnExecutor {
	return &FutunnExecutor{client: http.DefaultClient, baseURL: futunnAPIBaseURL}
}

func (e *FutunnExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	route, ok := futunnRoutes[req.ActionID]
	if !ok {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	secret, tokenType, _, err := providers.ProviderOAuthCredential(req.Credentials, "Futunn")
	if err != nil {
		return nil, err
	}

	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	for _, field := range futunnRequiredFields[req.ActionID] {
		if err := futunnRequireField(input, field); err != nil {
			return nil, err
		}
	}
	for _, field := range route.ExtraRequired {
		if err := futunnRequireField(input, field); err != nil {
			return nil, err
		}
	}

	path := route.Path

	for _, key := range route.PathKeys {
		value, err := futunnPathValue(input, key)
		if err != nil {
			return nil, err
		}
		path = strings.ReplaceAll(path, "{"+key+"}", value)
	}
	for segment, key := range route.PathMap {
		value, err := futunnPathValue(input, key)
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

	body, err := futunnBuildBody(input, route, secret)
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
		return nil, providers.ProviderRedactError(futunnStatusError(status, providers.ProviderJSONErrorMessage(raw, "message", "error", "detail", "error_description", "title")), secret)
	}
	if parseErr != nil {
		if len(strings.TrimSpace(string(raw))) == 0 {
			return map[string]any{}, nil
		}
		return nil, providers.ProviderRedactError(contract.Errorf(contract.ErrProviderRequest, "Futunn"+" returned invalid JSON."), secret)
	}
	if route.OutputKey != "" {
		record, ok := payload.(map[string]any)
		if !ok {
			return nil, providers.ProviderRedactError(providers.ProviderStatusError(http.StatusBadGateway, "Futunn"+" returned invalid JSON."), secret)
		}
		payload = record[route.OutputKey]
	}

	return payload, nil
}

func futunnBuildBody(input map[string]any, route FutunnRoute, secret string) (any, error) {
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

func futunnRequireField(input map[string]any, name string) error {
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

func futunnPathValue(input map[string]any, name string) (string, error) {
	if err := futunnRequireField(input, name); err != nil {
		return "", err
	}
	return strings.ReplaceAll(url.QueryEscape(providers.ProviderStringValue(input[name])), "+", "%20"), nil
}

func futunnStatusError(status int, message string) error {
	if status == http.StatusTooManyRequests {
		return &contract.RuntimeError{Code: "rate_limited", Status: status, Message: message}
	}
	if status == http.StatusBadRequest || status == http.StatusNotFound || status == http.StatusConflict || status == http.StatusUnprocessableEntity {
		return contract.Errorf(contract.ErrInvalidInput, "%s", message)
	}
	return providers.ProviderStatusError(status, message)
}
