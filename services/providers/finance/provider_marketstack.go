package finance

import (
	"context"
	"net/http"
	"net/url"

	"app/services/contract"
	"app/services/providers"
)

const marketstackBaseURL = "https://api.marketstack.com/v2"

type marketstackExecutor struct {
	client  *http.Client
	baseURL string
}

func NewMarketstackExecutor() *marketstackExecutor {
	return &marketstackExecutor{client: http.DefaultClient, baseURL: marketstackBaseURL}
}

func (e *marketstackExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Marketstack", providers.APIKeyQuery("access_key"))
	if err != nil {
		return nil, err
	}

	query := url.Values{"access_key": {auth.QueryValue}}
	var path string
	switch req.ActionID {
	case "marketstack.list_tickers":
		path = "/tickers"
		marketstackSetQuery(query, req.Input, map[string]string{
			"limit": "limit", "offset": "offset", "search": "search", "exchange": "exchange",
		})
	case "marketstack.get_ticker_info":
		ticker, err := providers.ProviderInputString(req.Input, "ticker")
		if err != nil {
			return nil, err
		}
		path = "/tickers/" + providers.JSEncode(ticker)
	case "marketstack.get_latest_eod":
		symbol, err := providers.ProviderInputString(req.Input, "symbol")
		if err != nil {
			return nil, err
		}
		path = "/eod/latest"
		query.Set("symbols", symbol)
		if exchange := providers.ProviderOptionalString(req.Input, "exchange"); exchange != "" {
			query.Set("exchange", exchange)
		}
	case "marketstack.get_historical_eod":
		symbols, err := providers.ProviderInputString(req.Input, "symbols")
		if err != nil {
			return nil, err
		}
		path = "/eod"
		query.Set("symbols", symbols)
		marketstackSetQuery(query, req.Input, map[string]string{
			"exchange": "exchange", "dateFrom": "date_from", "dateTo": "date_to",
			"sort": "sort", "limit": "limit", "offset": "offset",
		})
	case "marketstack.list_exchanges":
		path = "/exchanges"
		marketstackSetQuery(query, req.Input, map[string]string{
			"search": "search", "limit": "limit", "offset": "offset",
		})
	case "marketstack.list_currencies":
		path = "/currencies"
		marketstackSetQuery(query, req.Input, map[string]string{"limit": "limit", "offset": "offset"})
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	raw, _, err := providers.ProviderRESTCall(ctx, e.client, providers.ProviderCall{
		Method: http.MethodGet,
		URL:    e.baseURL + path + "?" + query.Encode(),
	}, "Marketstack", secret, false)
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	object, err := providers.ProviderJSONObject(raw, "Marketstack response")
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	if errorObject, ok := object["error"].(map[string]any); ok {
		message, _ := errorObject["message"].(string)
		if message == "" {
			message = "Marketstack request failed"
		}
		return nil, providers.ProviderRESTError("Marketstack", http.StatusBadRequest, []byte(message), secret, false)
	}

	pagination, _ := object["pagination"].(map[string]any)
	if pagination == nil {
		pagination = map[string]any{}
	}
	switch req.ActionID {
	case "marketstack.list_tickers":
		return map[string]any{"tickers": object["data"], "pagination": pagination}, nil
	case "marketstack.get_ticker_info":
		return map[string]any{"ticker": marketstackDataObject(object)}, nil
	case "marketstack.get_latest_eod":
		return map[string]any{"eod": marketstackDataObject(object)}, nil
	case "marketstack.get_historical_eod":
		return map[string]any{"eod": object["data"], "pagination": pagination}, nil
	case "marketstack.list_exchanges":
		return map[string]any{"exchanges": object["data"], "pagination": pagination}, nil
	default:
		return map[string]any{"currencies": object["data"], "pagination": pagination}, nil
	}
}

func marketstackDataObject(object map[string]any) any {
	if data, ok := object["data"]; ok {
		return data
	}

	return object
}

func marketstackSetQuery(query url.Values, input map[string]any, mapping map[string]string) {
	for inputKey, queryKey := range mapping {
		if value := input[inputKey]; value != nil {
			query.Set(queryKey, providers.ProviderQueryString(value))
		}
	}
}
