package finance

import (
	"context"
	"net/http"

	"app/services/contract"
	"app/services/providers"
)

const wiseDefaultBaseURL = "https://api.wise.com"

type wiseExecutor struct {
	client  *http.Client
	baseURL string
}

func NewWiseExecutor() *wiseExecutor {
	return &wiseExecutor{client: http.DefaultClient, baseURL: wiseDefaultBaseURL}
}

func (e *wiseExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	return providers.ExecuteREST(ctx, e.client, providers.RESTSpec{
		Label:   "Wise",
		BaseURL: e.baseURL,
		Auth:    providers.APIKeyHeader("Authorization", "Bearer "),
		Routes: map[string]providers.RESTRoute{
			"wise.list_profiles": {
				Method: http.MethodGet,
				Path:   "/v2/profiles",
			},
			"wise.list_currencies": {
				Method: http.MethodGet,
				Path:   "/v1/currencies",
			},
			"wise.get_rates": {
				Method: http.MethodGet,
				Path:   "/v1/rates",
				Query:  []string{"source", "target", "time", "from", "to", "group"},
			},
		},
		Message: func(payload any, _ int) string {
			record, ok := payload.(map[string]any)
			if !ok {
				return ""
			}
			if message := providers.ProviderOptionalString(record, "message"); message != "" {
				return message
			}
			if message := providers.ProviderOptionalString(record, "error"); message != "" {
				return message
			}
			if errors, ok := record["errors"].([]any); ok {
				for _, item := range errors {
					if m, ok := item.(map[string]any); ok {
						if message := providers.ProviderOptionalString(m, "message"); message != "" {
							return message
						}
					} else if message, ok := item.(string); ok && message != "" {
						return message
					}
				}
			}
			return ""
		},
		Transform: wiseTransform,
	}, req)
}

func wiseTransform(action string, payload any, _ http.Header, _ map[string]any) (any, error) {
	record, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Wise returned an invalid payload.")
	}
	key := ""
	switch action {
	case "wise.list_profiles":
		key = "profiles"
	case "wise.list_currencies":
		key = "currencies"
	case "wise.get_rates":
		key = "rates"
	}
	items, ok := record[key].([]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Wise returned an invalid %s payload.", key)
	}
	return map[string]any{key: items}, nil
}
