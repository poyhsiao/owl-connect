package finance

import (
	"context"
	"net/http"
	"net/url"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const intrinioDefaultBaseURL = "https://api-v2.intrinio.com"

type intrinioExecutor struct {
	client  *http.Client
	baseURL string
}

func NewIntrinioExecutor() *intrinioExecutor {
	return &intrinioExecutor{client: http.DefaultClient, baseURL: intrinioDefaultBaseURL}
}

func (e *intrinioExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, apiKey, err := providers.ResolveAPIKeySecret(req.Credentials, "Intrinio", providers.APIKeyHeader("Authorization", "Bearer "))
	if err != nil {
		return nil, err
	}

	path := ""
	query := url.Values{}
	switch action := strings.TrimPrefix(req.ActionID, "intrinio."); action {
	case "search_companies":
		search, err := providers.ProviderInputString(req.Input, "query")
		if err != nil {
			return nil, err
		}
		path = "/companies/search"
		query.Set("query", search)
		intrinioSetQuery(query, req.Input, map[string]string{"active": "active", "mode": "mode", "pageSize": "page_size"})
	case "lookup_company", "lookup_security":
		identifier, err := providers.ProviderInputString(req.Input, "identifier")
		if err != nil {
			return nil, err
		}
		if action == "lookup_company" {
			path = "/companies/" + providers.JSEncode(identifier)
		} else {
			path = "/securities/" + providers.JSEncode(identifier)
		}
	case "get_security_stock_prices":
		identifier, err := providers.ProviderInputString(req.Input, "identifier")
		if err != nil {
			return nil, err
		}
		path = "/securities/" + providers.JSEncode(identifier) + "/prices"
		intrinioSetQuery(query, req.Input, map[string]string{
			"startDate": "start_date", "endDate": "end_date", "frequency": "frequency",
			"pageSize": "page_size", "nextPage": "next_page",
		})
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	requestURL := strings.TrimRight(e.baseURL, "/") + path
	if len(query) > 0 {
		requestURL += "?" + query.Encode()
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: http.MethodGet, URL: requestURL, Headers: map[string]string{"authorization": auth.HeaderValue},
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, apiKey)
	}
	record, err := providers.ProviderJSONObject(raw, "Intrinio")
	if err != nil {
		return nil, providers.ProviderRedactError(err, apiKey)
	}
	if status < 200 || status >= 300 {
		message := providers.ProviderStringOrEmpty(record["message"])
		if message == "" {
			message = providers.ProviderStringOrEmpty(record["error"])
		}
		if message == "" {
			message = http.StatusText(status)
		}
		return nil, providers.ProviderRedactError(providers.ProviderStatusError(status, message), apiKey)
	}

	switch strings.TrimPrefix(req.ActionID, "intrinio.") {
	case "search_companies":
		return map[string]any{"companies": record["companies"]}, nil
	case "lookup_company":
		return map[string]any{"company": record}, nil
	case "lookup_security":
		return map[string]any{"security": record}, nil
	default:
		return map[string]any{
			"stockPrices": record["stock_prices"],
			"security":    record["security"],
			"nextPage":    record["next_page"],
		}, nil
	}
}

func intrinioSetQuery(query url.Values, input map[string]any, fields map[string]string) {
	for inputKey, queryKey := range fields {
		value, ok := input[inputKey]
		if !ok || value == nil {
			continue
		}
		switch typed := value.(type) {
		case string:
			if typed != "" {
				query.Set(queryKey, typed)
			}
		case bool:
			query.Set(queryKey, providers.ProviderStringValue(typed))
		case float64:
			query.Set(queryKey, providers.ProviderStringValue(typed))
		}
	}
}
