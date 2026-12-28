package devtools

import (
	"context"
	"net/http"
	"strconv"

	"app/services/contract"
	"app/services/providers"
)

const webshareDefaultBaseURL = "https://proxy.webshare.io"

type webshareExecutor struct {
	client  *http.Client
	baseURL string
}

func NewWebshareExecutor() *webshareExecutor {
	return &webshareExecutor{client: http.DefaultClient, baseURL: webshareDefaultBaseURL}
}

func (e *webshareExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	return providers.ExecuteREST(ctx, e.client, providers.RESTSpec{
		Label:   "Webshare",
		BaseURL: e.baseURL,
		Auth:    providers.APIKeyHeader("Authorization", "Token "),
		Prepare: func(_ string, input map[string]any) (map[string]any, error) {
			prepared := make(map[string]any, len(input)+2)
			for key, value := range input {
				prepared[key] = value
			}
			if value, ok := input["planId"]; ok {
				prepared["plan_id"] = value
			}
			if value, ok := input["pageSize"]; ok {
				prepared["page_size"] = value
			}
			return prepared, nil
		},
		Routes: map[string]providers.RESTRoute{
			"webshare.get_profile": {
				Method: http.MethodGet,
				Path:   "/api/v2/profile/",
			},
			"webshare.list_proxies": {
				Method: http.MethodGet,
				Path:   "/api/v2/proxy/list/",
				Query: []string{
					"mode", "plan_id", "page", "page_size", "country_code__in", "search",
					"ordering", "created_at", "proxy_address", "proxy_address__in", "valid",
					"asn_number", "asn_name",
				},
			},
			"webshare.get_proxy_config": {
				Method: http.MethodGet,
				Path:   "/api/v3/proxy/config",
				Query:  []string{"plan_id"},
			},
			"webshare.list_stats": {
				Method: http.MethodGet,
				Path:   "/api/v2/stats/",
				Query:  []string{"plan_id", "timestamp__lte", "timestamp__gte"},
			},
		},
		Message: func(payload any, _ int) string {
			record, _ := payload.(map[string]any)
			for _, key := range []string{"detail", "error", "message"} {
				if text, ok := record[key].(string); ok && text != "" {
					return text
				}
			}
			return providers.ProviderRESTPayloadMessage(payload)
		},
		Transform: webshareTransform,
	}, req)
}

func webshareTransform(action string, payload any, _ http.Header, _ map[string]any) (any, error) {
	switch action {
	case "webshare.get_profile":
		profile, ok := payload.(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Webshare profile response was not an object.")
		}
		return map[string]any{"profile": profile}, nil
	case "webshare.list_proxies":
		envelope, ok := payload.(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Webshare list_proxies response was not an object.")
		}
		results, ok := envelope["results"].([]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Webshare list_proxies response did not include results.")
		}
		count := float64(len(results))
		if number, ok := envelope["count"].(float64); ok {
			count = number
		}
		return map[string]any{
			"count":    count,
			"next":     providers.ProviderNullableString(envelope["next"]),
			"previous": providers.ProviderNullableString(envelope["previous"]),
			"proxies":  results,
		}, nil
	case "webshare.get_proxy_config":
		config, ok := payload.(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Webshare get_proxy_config response was not an object.")
		}
		return map[string]any{"proxyConfig": config}, nil
	default:
		items, ok := payload.([]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Webshare list_stats response was not an array.")
		}
		stats := []any{}
		for index, item := range items {
			record, ok := item.(map[string]any)
			if !ok {
				return nil, contract.Errorf(contract.ErrProviderRequest, "Webshare list_stats returned a non-object item at index %s.", strconv.Itoa(index))
			}
			stats = append(stats, record)
		}
		return map[string]any{"stats": stats}, nil
	}
}
