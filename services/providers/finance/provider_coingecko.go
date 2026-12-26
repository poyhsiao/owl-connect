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

const (
	coingeckoDemoBaseURL = "https://api.coingecko.com/api/v3"
	coingeckoProBaseURL  = "https://pro-api.coingecko.com/api/v3"
)

type coingeckoRoute struct {
	path    string
	wrapper string
}

var coingeckoRoutes = map[string]coingeckoRoute{
	"coingecko.list_asset_platforms":      {path: "/asset_platforms", wrapper: "platforms"},
	"coingecko.get_token_prices":          {path: "/simple/token_price/{asset_platform_id}", wrapper: "prices"},
	"coingecko.get_coin_by_contract":      {path: "/coins/{asset_platform_id}/contract/{contract_address}"},
	"coingecko.list_category_markets":     {path: "/coins/categories", wrapper: "categories"},
	"coingecko.list_coin_tickers":         {path: "/coins/{id}/tickers"},
	"coingecko.get_coin_ohlc":             {path: "/coins/{id}/ohlc", wrapper: "candles"},
	"coingecko.get_coin_history":          {path: "/coins/{id}/history"},
	"coingecko.list_onchain_networks":     {path: "/onchain/networks"},
	"coingecko.search_onchain_pools":      {path: "/onchain/search/pools"},
	"coingecko.get_onchain_token":         {path: "/onchain/networks/{network}/tokens/{token_address}"},
	"coingecko.get_onchain_token_info":    {path: "/onchain/networks/{network}/tokens/{token_address}/info"},
	"coingecko.list_token_pools":          {path: "/onchain/networks/{network}/tokens/{token_address}/pools"},
	"coingecko.get_onchain_pool":          {path: "/onchain/networks/{network}/pools/{pool_address}"},
	"coingecko.get_pool_ohlcv":            {path: "/onchain/networks/{network}/pools/{pool_address}/ohlcv/{timeframe}"},
	"coingecko.list_pool_trades":          {path: "/onchain/networks/{network}/pools/{pool_address}/trades"},
	"coingecko.search":                    {path: "/search"},
	"coingecko.list_supported_currencies": {path: "/simple/supported_vs_currencies", wrapper: "currencies"},
	"coingecko.list_coins":                {path: "/coins/list", wrapper: "coins"},
	"coingecko.get_prices":                {path: "/simple/price", wrapper: "prices"},
	"coingecko.list_coin_markets":         {path: "/coins/markets", wrapper: "coins"},
	"coingecko.get_coin":                  {path: "/coins/{id}"},
	"coingecko.get_market_chart":          {path: "/coins/{id}/market_chart"},
	"coingecko.get_market_chart_range":    {path: "/coins/{id}/market_chart/range"},
	"coingecko.get_trending":              {path: "/search/trending"},
	"coingecko.get_global_market_data":    {path: "/global"},
}

type coingeckoCredential struct {
	APIKey string `json:"apiKey"`
	Plan   string `json:"plan"`
}

// CoingeckoExecutor implements CoinGecko market and onchain read actions.
type CoingeckoExecutor struct {
	client  *http.Client
	baseURL string
}

func NewCoingeckoExecutor() *CoingeckoExecutor {
	return &CoingeckoExecutor{client: http.DefaultClient, baseURL: coingeckoDemoBaseURL}
}

func (e *CoingeckoExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	route, ok := coingeckoRoutes[req.ActionID]
	if !ok {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	var credential coingeckoCredential
	if err := json.Unmarshal([]byte(req.Credentials), &credential); err != nil || strings.TrimSpace(credential.APIKey) == "" {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The CoinGecko Connection credential must be JSON with an apiKey.")
	}
	plan := strings.TrimSpace(credential.Plan)
	if plan != "demo" && plan != "pro" {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The CoinGecko Connection credential needs a plan of demo or pro.")
	}
	apiKey := strings.TrimSpace(credential.APIKey)
	header := "x-cg-demo-api-key"
	baseURL := coingeckoDemoBaseURL
	if plan == "pro" {
		header, baseURL = "x-cg-pro-api-key", coingeckoProBaseURL
	}
	if e.baseURL != coingeckoDemoBaseURL {
		baseURL = e.baseURL
	}

	query := url.Values{}
	for key, value := range req.Input {
		if value == nil {
			continue
		}
		query.Set(key, providers.ProviderStringValue(value))
	}
	path := route.path
	for _, segment := range strings.Split(route.path, "/") {
		if !strings.HasPrefix(segment, "{") || !strings.HasSuffix(segment, "}") {
			continue
		}
		field := segment[1 : len(segment)-1]
		value, err := providers.ProviderInputString(req.Input, field)
		if err != nil {
			return nil, err
		}
		if value == "." || value == ".." {
			return nil, contract.Errorf(contract.ErrInvalidInput, "CoinGecko %s cannot be a dot path segment.", field)
		}
		path = strings.Replace(path, segment, providers.JSEncode(value), 1)
		query.Del(field)
	}

	target := strings.TrimRight(baseURL, "/") + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  http.MethodGet,
		URL:     target,
		Headers: map[string]string{header: apiKey, "accept": "application/json"},
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, apiKey)
	}
	payload, parseErr := providers.ProviderJSONValue(raw)
	record, _ := payload.(map[string]any)
	message := coingeckoErrorMessage(record)
	if status >= 400 || message != "" {
		if message == "" {
			message = "CoinGecko API error (HTTP " + http.StatusText(status) + ")."
		}
		message = providers.ProviderRedactKey("CoinGecko API error: "+message, apiKey)
		return nil, providers.ProviderStatusError(status, message)
	}
	if parseErr != nil {
		return nil, providers.ProviderRedactError(parseErr, apiKey)
	}
	if payload == nil {
		return nil, contract.Errorf(contract.ErrProviderRequest, "CoinGecko returned an invalid JSON response.")
	}

	if route.wrapper == "" {
		object, ok := payload.(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "CoinGecko returned a non-object JSON response.")
		}
		return object, nil
	}
	if route.wrapper != "prices" {
		items, ok := payload.([]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "CoinGecko returned a non-array list response.")
		}
		return map[string]any{route.wrapper: items}, nil
	}
	object, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "CoinGecko returned a non-object JSON response.")
	}

	return map[string]any{route.wrapper: object}, nil
}

func coingeckoErrorMessage(record map[string]any) string {
	if status, ok := record["status"].(map[string]any); ok {
		if message, ok := status["error_message"].(string); ok && strings.TrimSpace(message) != "" {
			return strings.TrimSpace(message)
		}
	}
	if message, ok := record["error"].(string); ok && strings.TrimSpace(message) != "" {
		return strings.TrimSpace(message)
	}

	return ""
}
