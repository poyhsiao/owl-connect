package finance

import (
	"context"
	"net/http"
	"net/url"

	"app/services/contract"
	"app/services/providers"
)

const coinmarketcapAPIBaseURL = "https://pro-api.coinmarketcap.com"

// CoinmarketcapExecutor implements CoinMarketCap key, map, quotes, listings and conversion actions.
type CoinmarketcapExecutor struct {
	client  *http.Client
	baseURL string
}

func NewCoinmarketcapExecutor() *CoinmarketcapExecutor {
	return &CoinmarketcapExecutor{client: http.DefaultClient, baseURL: coinmarketcapAPIBaseURL}
}

func (e *CoinmarketcapExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	var path string
	var query url.Values
	switch req.ActionID {
	case "coinmarketcap.get_key_info":
		path = "/v1/key/info"
	case "coinmarketcap.get_cryptocurrency_map":
		path = "/v1/cryptocurrency/map"
		query = coinmarketcapQuery(req.Input, []string{
			"id", "listing_status", "slug", "symbol", "aux", "sort", "start", "limit",
		}, nil)
	case "coinmarketcap.get_latest_cryptocurrency_quotes":
		if err := coinmarketcapExactlyOne(req.Input, "id", "symbol", "slug"); err != nil {
			return nil, err
		}
		if err := coinmarketcapMutuallyExclusive(req.Input, "convert", "convert_id"); err != nil {
			return nil, err
		}
		path = "/v1/cryptocurrency/quotes/latest"
		query = coinmarketcapQuery(req.Input, []string{"id", "symbol", "slug", "convert", "convert_id", "skip_invalid", "aux"}, nil)
	case "coinmarketcap.list_latest_cryptocurrency_listings":
		if err := coinmarketcapMutuallyExclusive(req.Input, "convert", "convert_id"); err != nil {
			return nil, err
		}
		path = "/v1/cryptocurrency/listings/latest"
		query = coinmarketcapQuery(req.Input, []string{
			"start", "limit", "price_min", "price_max", "market_cap_min", "market_cap_max",
			"volume_24h_min", "volume_24h_max", "circulating_supply_min", "circulating_supply_max",
			"percent_change_24h_min", "percent_change_24h_max", "convert", "convert_id", "sort",
			"sort_dir", "cryptocurrency_type", "tag", "aux",
		}, nil)
	case "coinmarketcap.get_latest_global_metrics_quotes":
		if err := coinmarketcapMutuallyExclusive(req.Input, "convert", "convert_id"); err != nil {
			return nil, err
		}
		path = "/v1/global-metrics/quotes/latest"
		query = coinmarketcapQuery(req.Input, []string{"convert", "convert_id"}, nil)
	case "coinmarketcap.convert_price":
		if err := coinmarketcapExactlyOne(req.Input, "id", "symbol"); err != nil {
			return nil, err
		}
		if err := coinmarketcapMutuallyExclusive(req.Input, "convert", "convert_id"); err != nil {
			return nil, err
		}
		amount, present, err := providers.ProviderOptionalNumber(req.Input, "amount")
		if err != nil || !present {
			return nil, contract.Errorf(contract.ErrInvalidInput, "amount must be a number.")
		}
		path = "/v1/tools/price-conversion"
		query = coinmarketcapQuery(req.Input, []string{"id", "symbol", "convert", "convert_id", "time"}, []string{"amount"})
		query.Set("amount", providers.ProviderStringValue(amount))
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "CoinMarketCap", providers.APIKeyHeader("X-CMC_PRO_API_KEY", ""))
	if err != nil {
		return nil, err
	}
	payload, err := providers.DoJSONAPIRequest(ctx, e.client, auth, secret, "CoinMarketCap", providers.JSONAPIRequest{
		Method:             http.MethodGet,
		BaseURL:            e.baseURL,
		Path:               path,
		Query:              query,
		ErrorMessageFields: []string{"error_message", "message", "error"},
	})
	if err != nil {
		return nil, err
	}
	record, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "CoinMarketCap returned a non-object JSON response.")
	}
	if status, ok := record["status"].(map[string]any); ok {
		if code, ok := status["error_code"].(float64); ok && code != 0 {
			message := providers.ProviderRedactKey(providers.ProviderStringOrEmpty(status["error_message"]), secret)
			if message == "" {
				message = "CoinMarketCap request failed."
			}
			return nil, providers.ProviderStatusError(http.StatusBadGateway, message)
		}
	}

	return record, nil
}

func coinmarketcapQuery(input map[string]any, names, numbers []string) url.Values {
	query := url.Values{}
	for _, name := range names {
		if value := providers.ProviderStringValue(input[name]); value != "" {
			query.Set(name, value)
		}
	}
	for _, name := range numbers {
		if value, present, err := providers.ProviderOptionalNumber(input, name); err == nil && present {
			query.Set(name, providers.ProviderStringValue(value))
		}
	}

	return query
}

func coinmarketcapExactlyOne(input map[string]any, fields ...string) error {
	present := 0
	for _, field := range fields {
		if providers.ProviderStringValue(input[field]) != "" {
			present++
		}
	}
	if present != 1 {
		return contract.Errorf(contract.ErrInvalidInput, "Exactly one of %v is required.", fields)
	}

	return nil
}

func coinmarketcapMutuallyExclusive(input map[string]any, left, right string) error {
	if providers.ProviderStringValue(input[left]) != "" && providers.ProviderStringValue(input[right]) != "" {
		return contract.Errorf(contract.ErrInvalidInput, "%s and %s cannot be used together.", left, right)
	}

	return nil
}
