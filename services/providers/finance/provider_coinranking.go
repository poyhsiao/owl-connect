package finance

import (
	"context"
	"net/http"
	"net/url"

	"app/services/contract"
	"app/services/providers"
)

const coinrankingAPIBaseURL = "https://api.coinranking.com/v2"

// CoinrankingExecutor implements Coinranking search, coin, reference currency and stats actions.
type CoinrankingExecutor struct {
	client  *http.Client
	baseURL string
}

func NewCoinrankingExecutor() *CoinrankingExecutor {
	return &CoinrankingExecutor{client: http.DefaultClient, baseURL: coinrankingAPIBaseURL}
}

func (e *CoinrankingExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	var path string
	var query url.Values
	switch req.ActionID {
	case "coinranking.search_suggestions":
		q, err := providers.ProviderInputString(req.Input, "query")
		if err != nil {
			return nil, err
		}
		path, query = "/search-suggestions", url.Values{"query": {q}}
	case "coinranking.list_coins":
		path = "/coins"
		query = coinrankingQuery(req.Input, "limit", "offset", "search", "orderBy", "orderDirection", "referenceCurrencyUuid", "timePeriod")
	case "coinranking.get_coin_details":
		uuid, err := providers.ProviderInputString(req.Input, "uuid")
		if err != nil {
			return nil, err
		}
		path = "/coin/" + providers.JSEncode(uuid)
		query = coinrankingQuery(req.Input, "referenceCurrencyUuid", "timePeriod")
	case "coinranking.get_coin_price_history":
		uuid, err := providers.ProviderInputString(req.Input, "uuid")
		if err != nil {
			return nil, err
		}
		path = "/coin/" + providers.JSEncode(uuid) + "/price-history"
		query = coinrankingQuery(req.Input, "referenceCurrencyUuid", "timePeriod")
	case "coinranking.get_reference_currencies":
		path = "/reference-currencies"
	case "coinranking.get_global_stats":
		path = "/stats"
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Coinranking", providers.APIKeyHeader("x-access-token", ""))
	if err != nil {
		return nil, err
	}
	payload, err := providers.DoJSONAPIRequest(ctx, e.client, auth, secret, "Coinranking", providers.JSONAPIRequest{
		Method:             http.MethodGet,
		BaseURL:            e.baseURL,
		Path:               path,
		Query:              query,
		ErrorMessageFields: []string{"message"},
	})
	if err != nil {
		return nil, err
	}
	record, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Coinranking returned a non-object JSON response.")
	}
	if status, ok := record["status"].(string); ok && status != "success" {
		message := providers.ProviderRedactKey(providers.ProviderStringOrEmpty(record["message"]), secret)
		if message == "" {
			message = "Coinranking request failed."
		}
		return nil, providers.ProviderStatusError(http.StatusBadGateway, message)
	}
	data, ok := record["data"].(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Coinranking response is missing data.")
	}
	switch req.ActionID {
	case "coinranking.search_suggestions":
		results := data["results"]
		if results == nil {
			results = data
		}
		return map[string]any{"results": results}, nil
	case "coinranking.list_coins":
		return map[string]any{"stats": providers.ProviderNullableObject(data["stats"]), "coins": providers.ProviderNullableArray(data["coins"])}, nil
	case "coinranking.get_coin_details":
		return map[string]any{"coin": providers.ProviderNullableObject(data["coin"])}, nil
	case "coinranking.get_coin_price_history":
		return map[string]any{"change": providers.ProviderNullableString(data["change"]), "history": providers.ProviderNullableArray(data["history"])}, nil
	case "coinranking.get_reference_currencies":
		return map[string]any{"currencies": providers.ProviderNullableArray(data["currencies"])}, nil
	default:
		return map[string]any{"stats": providers.ProviderNullableObject(data["stats"])}, nil
	}
}

func coinrankingQuery(input map[string]any, names ...string) url.Values {
	query := url.Values{}
	for _, name := range names {
		if value := providers.ProviderStringValue(input[name]); value != "" {
			query.Set(name, value)
		}
	}

	return query
}
