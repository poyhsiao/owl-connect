package finance

import (
	"context"
	"net/http"
	"net/url"
	"strconv"

	"app/services/contract"
	"app/services/providers"
)

const coinmarketcalAPIBaseURL = "https://developers.coinmarketcal.com/v1"

var coinmarketcalRankingToSortBy = map[string]string{
	"trending":    "trending_events",
	"popular":     "popular_events",
	"influential": "influential_events",
	"catalyst":    "catalyst_events",
}

// CoinmarketcalExecutor implements CoinMarketCal category, coin and event listing actions.
type CoinmarketcalExecutor struct {
	client  *http.Client
	baseURL string
}

func NewCoinmarketcalExecutor() *CoinmarketcalExecutor {
	return &CoinmarketcalExecutor{client: http.DefaultClient, baseURL: coinmarketcalAPIBaseURL}
}

func (e *CoinmarketcalExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	var path, key string
	var query url.Values
	switch req.ActionID {
	case "coinmarketcal.list_event_categories":
		path, key = "/categories", "categories"
	case "coinmarketcal.list_coins":
		path, key = "/coins", "coins"
	case "coinmarketcal.list_events", "coinmarketcal.list_ranked_events", "coinmarketcal.list_confirmed_events":
		path, key = "/events", "events"
		query = coinmarketcalEventsQuery(req.Input)
		if req.ActionID == "coinmarketcal.list_ranked_events" {
			ranking := providers.ProviderOptionalString(req.Input, "ranking")
			if ranking == "" {
				ranking = "trending"
			}
			sortBy, ok := coinmarketcalRankingToSortBy[ranking]
			if !ok {
				return nil, contract.Errorf(contract.ErrInvalidInput, "ranking must be trending, popular, influential or catalyst.")
			}
			query.Set("sortBy", sortBy)
		}
		if req.ActionID == "coinmarketcal.list_confirmed_events" {
			query.Set("showOnly", "confirmed_by_representatives")
		}
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "CoinMarketCal", providers.APIKeyHeader("x-api-key", ""))
	if err != nil {
		return nil, err
	}
	payload, err := providers.DoJSONAPIRequest(ctx, e.client, auth, secret, "CoinMarketCal", providers.JSONAPIRequest{
		Method:             http.MethodGet,
		BaseURL:            e.baseURL,
		Path:               path,
		Query:              query,
		ErrorMessageFields: []string{"error", "message", "error_message"},
	})
	if err != nil {
		return nil, err
	}
	record, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "CoinMarketCal returned a non-object JSON response.")
	}
	envelope := record
	if nested, ok := record["data"].(map[string]any); ok {
		if _, hasStatus := nested["status"]; hasStatus {
			envelope = nested
		} else if _, hasBody := nested["body"]; hasBody {
			envelope = nested
		}
	}
	items, ok := envelope["body"].([]any)
	if !ok {
		items, _ = envelope["data"].([]any)
	}
	if items == nil {
		items = []any{}
	}

	return map[string]any{"status": providers.ProviderNullableObject(envelope["status"]), key: items}, nil
}

func coinmarketcalEventsQuery(input map[string]any) url.Values {
	query := url.Values{}
	for _, name := range []string{"coins", "categories", "dateRangeStart", "dateRangeEnd", "sortBy", "showOnly", "translations"} {
		if value := providers.ProviderOptionalString(input, name); value != "" {
			query.Set(name, value)
		}
	}
	for _, name := range []string{"page", "max"} {
		if value, present, err := providers.ProviderOptionalInt(input, name); err == nil && present {
			query.Set(name, strconv.Itoa(value))
		}
	}
	for _, name := range []string{"showViews", "showVotes"} {
		if value, ok := input[name].(bool); ok {
			query.Set(name, strconv.FormatBool(value))
		}
	}

	return query
}
