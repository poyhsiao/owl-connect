package finance

import (
	"context"
	"net/http"
	"net/url"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const eodhdApisBaseURL = "https://eodhd.com/api"

type eodhdApisExecutor struct {
	client  *http.Client
	baseURL string
}

func NewEodhdApisExecutor() *eodhdApisExecutor {
	return &eodhdApisExecutor{client: http.DefaultClient, baseURL: eodhdApisBaseURL}
}

var eodhdApisActions = map[string]bool{
	"eodhd_apis.search_instruments":   true,
	"eodhd_apis.list_exchanges":       true,
	"eodhd_apis.get_real_time_quote":  true,
	"eodhd_apis.get_eod":              true,
	"eodhd_apis.get_id_mapping":       true,
	"eodhd_apis.get_macro_indicators": true,
	"eodhd_apis.get_ust_yield_rates":  true,
	"eodhd_apis.get_user_info":        true,
}

func (e *eodhdApisExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	if !eodhdApisActions[req.ActionID] {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "EODHD APIs", providers.APIKeyQuery("api_token"))
	if err != nil {
		return nil, err
	}

	query := url.Values{"fmt": {"json"}}
	path := strings.TrimPrefix(req.ActionID, "eodhd_apis.")
	switch path {
	case "search_instruments":
		search, err := providers.ProviderInputString(req.Input, "query")
		if err != nil {
			return nil, err
		}
		path = "/search/" + providers.JSEncode(search)
		eodhdApisOptionalQuery(query, req.Input, map[string]string{
			"type": "type", "exchange": "exchange", "limit": "limit",
		})
		if bondsOnly, ok := req.Input["bondsOnly"].(bool); ok {
			if bondsOnly {
				query.Set("bonds_only", "1")
			} else {
				query.Set("bonds_only", "0")
			}
		}
		payload, err := e.get(ctx, auth, secret, path, query)
		if err != nil {
			return nil, err
		}
		return map[string]any{"results": eodhdApisObjectArray(payload)}, nil
	case "list_exchanges":
		payload, err := e.get(ctx, auth, secret, "/exchanges-list", query)
		if err != nil {
			return nil, err
		}
		return map[string]any{"exchanges": eodhdApisObjectArray(payload)}, nil
	case "get_real_time_quote":
		ticker, err := providers.ProviderInputString(req.Input, "ticker")
		if err != nil {
			return nil, err
		}
		path = "/real-time/" + providers.JSEncode(ticker)
		eodhdApisOptionalQuery(query, req.Input, map[string]string{"exchange": "exchange"})
		if list, ok := req.Input["additionalTickers"].([]any); ok {
			items := make([]string, 0, len(list))
			for _, item := range list {
				if text, ok := item.(string); ok && strings.TrimSpace(text) != "" {
					items = append(items, strings.TrimSpace(text))
				}
			}
			if len(items) > 0 {
				query.Set("s", strings.Join(items, ","))
			}
		}
		payload, err := e.get(ctx, auth, secret, path, query)
		if err != nil {
			return nil, err
		}
		items := eodhdApisObjectArray(payload)
		return map[string]any{"quotes": items}, nil
	case "get_eod":
		ticker, err := providers.ProviderInputString(req.Input, "ticker")
		if err != nil {
			return nil, err
		}
		path = "/eod/" + providers.JSEncode(ticker)
		eodhdApisOptionalQuery(query, req.Input, map[string]string{
			"dateFrom": "from", "dateTo": "to", "period": "period", "filter": "filter",
		})
		payload, err := e.get(ctx, auth, secret, path, query)
		if err != nil {
			return nil, err
		}
		switch typed := payload.(type) {
		case []any:
			return map[string]any{"rows": typed, "value": nil, "raw": nil}, nil
		case string, float64:
			return map[string]any{"rows": []any{}, "value": typed, "raw": nil}, nil
		default:
			return map[string]any{"rows": []any{}, "value": nil, "raw": typed}, nil
		}
	case "get_id_mapping":
		filters := map[string]string{
			"filterSymbol": "filter[symbol]", "filterExchange": "filter[ex]", "filterIsin": "filter[isin]",
			"filterFigi": "filter[figi]", "filterLei": "filter[lei]", "filterCusip": "filter[cusip]", "filterCik": "filter[cik]",
		}
		hasFilter := false
		for inputKey, queryKey := range filters {
			if value, _ := req.Input[inputKey].(string); strings.TrimSpace(value) != "" {
				query.Set(queryKey, strings.TrimSpace(value))
				hasFilter = true
			}
		}
		if !hasFilter {
			return nil, contract.Errorf(contract.ErrInvalidInput, "At least one identifier filter is required.")
		}
		eodhdApisOptionalQuery(query, req.Input, map[string]string{
			"pageLimit": "page[limit]", "pageOffset": "page[offset]",
		})
		payload, err := e.get(ctx, auth, secret, "/id-mapping", query)
		if err != nil {
			return nil, err
		}
		return map[string]any{"mappings": eodhdApisObjectArray(payload)}, nil
	case "get_macro_indicators":
		country, err := providers.ProviderInputString(req.Input, "country")
		if err != nil {
			return nil, err
		}
		path = "/macro-indicator/" + providers.JSEncode(strings.ToUpper(country))
		eodhdApisOptionalQuery(query, req.Input, map[string]string{"indicator": "indicator"})
		payload, err := e.get(ctx, auth, secret, path, query)
		if err != nil {
			return nil, err
		}
		return map[string]any{"indicators": eodhdApisObjectArray(payload)}, nil
	case "get_ust_yield_rates":
		eodhdApisOptionalQuery(query, req.Input, map[string]string{
			"dateFrom": "from", "dateTo": "to", "filterYear": "filter[year]",
			"pageLimit": "page[limit]", "pageOffset": "page[offset]",
		})
		payload, err := e.get(ctx, auth, secret, "/ust/yield-rates", query)
		if err != nil {
			return nil, err
		}
		return map[string]any{"rates": eodhdApisObjectArray(payload)}, nil
	case "get_user_info":
		payload, err := e.get(ctx, auth, secret, "/user", query)
		if err != nil {
			return nil, err
		}
		if _, ok := payload.(map[string]any); !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "EODHD APIs returned an invalid user payload.")
		}
		return map[string]any{"user": payload}, nil
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
}

func (e *eodhdApisExecutor) get(ctx context.Context, auth providers.APIKeyAuth, secret, path string, query url.Values) (any, error) {
	if auth.QueryName != "" {
		query.Set(auth.QueryName, auth.QueryValue)
	}
	target := strings.TrimRight(e.baseURL, "/") + path + "?" + query.Encode()
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: http.MethodGet,
		URL:    target,
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	if status < 200 || status >= 300 {
		return nil, providers.ProviderRedactError(providers.ProviderStatusError(status, eodhdApisErrorMessage(raw)), secret)
	}
	value, err := providers.ProviderJSONValue(raw)
	if err != nil {
		return nil, providers.ProviderRedactError(contract.Errorf(contract.ErrProviderRequest, "EODHD APIs returned invalid JSON."), secret)
	}
	if message := eodhdApisErrorMessage(raw); message != "" {
		return nil, providers.ProviderRedactError(contract.Errorf(contract.ErrProviderRequest, "%s", message), secret)
	}
	return value, nil
}

func eodhdApisOptionalQuery(query url.Values, input map[string]any, fields map[string]string) {
	for inputKey, queryKey := range fields {
		if value := providers.ProviderStringValue(input[inputKey]); value != "" {
			query.Set(queryKey, value)
		}
	}
}

func eodhdApisObjectArray(value any) []any {
	items, ok := value.([]any)
	if !ok {
		return []any{}
	}
	return items
}

func eodhdApisErrorMessage(raw []byte) string {
	value, err := providers.ProviderJSONValue(raw)
	if err != nil {
		return ""
	}
	if text, ok := value.(string); ok {
		return strings.TrimSpace(text)
	}
	object, ok := value.(map[string]any)
	if !ok {
		return ""
	}
	if message := providers.ProviderOptionalString(object, "message"); message != "" {
		return message
	}
	return providers.ProviderOptionalString(object, "error")
}
