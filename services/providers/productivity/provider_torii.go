package productivity

import (
	"context"
	"net/http"
	"strconv"

	"app/services/contract"
	"app/services/providers"
)

const toriiBaseURL = "https://api.toriihq.com/v1.0"

type toriiExecutor struct {
	client  *http.Client
	baseURL string
}

func NewToriiExecutor() *toriiExecutor {
	return &toriiExecutor{client: http.DefaultClient, baseURL: toriiBaseURL}
}

func (e *toriiExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	spec := providers.RESTSpec{
		Label:   "Torii",
		BaseURL: e.baseURL,
		Auth:    providers.APIKeyHeader("Authorization", "Bearer "),
		Headers: map[string]string{"accept": "application/json"},
		Message: func(payload any, status int) string {
			record, ok := payload.(map[string]any)
			if ok {
				for _, key := range []string{"message", "error", "detail"} {
					if message, ok := record[key].(string); ok && message != "" {
						return message
					}
				}
				if nested, ok := record["error"].(map[string]any); ok {
					if message, ok := nested["message"].(string); ok && message != "" {
						return message
					}
				}
			}
			return "Torii request failed with HTTP " + strconv.Itoa(status)
		},
		StatusError: func(status int, message string) error {
			if status == http.StatusTooManyRequests {
				return providers.ProviderStatusError(http.StatusTooManyRequests, message)
			}
			if status == http.StatusBadRequest || status == http.StatusNotFound || status == http.StatusUnprocessableEntity {
				return contract.Errorf(contract.ErrInvalidInput, "%s", message)
			}
			return providers.ProviderStatusError(http.StatusBadGateway, message)
		},
		Validate: func(action string, input map[string]any) error {
			switch action {
			case "torii.get_app", "torii.get_user", "torii.get_contract":
				key := "appId"
				if action == "torii.get_user" {
					key = "userId"
				} else if action == "torii.get_contract" {
					key = "contractId"
				}
				value, ok, err := providers.ProviderOptionalInt(input, key)
				if err != nil || !ok || value <= 0 {
					return contract.Errorf(contract.ErrInvalidInput, "%s is required and must be a positive integer.", key)
				}
			}
			return nil
		},
		ExtraHeaders: func(action string, input map[string]any) map[string]string {
			if action == "torii.list_contracts" || action == "torii.get_contract" {
				if version := providers.ProviderOptionalString(input, "apiVersion"); version != "" {
					return map[string]string{"x-api-version": version}
				}
			}
			return nil
		},
		ExtraQuery: func(action string, input map[string]any) map[string]string {
			if action != "torii.list_contracts" {
				return nil
			}
			filters, ok := input["filterFields"].(map[string]any)
			if !ok {
				return nil
			}
			query := map[string]string{}
			for key, value := range filters {
				if value != nil {
					query[key] = providers.ProviderQueryString(value)
				}
			}
			return query
		},
		Transform: func(action string, payload any, _ http.Header, _ map[string]any) (any, error) {
			record, ok := payload.(map[string]any)
			if !ok {
				return nil, contract.Errorf(contract.ErrProviderRequest, "Torii response must be an object.")
			}
			switch action {
			case "torii.get_organization":
				org, ok := record["org"].(map[string]any)
				if !ok {
					return nil, contract.Errorf(contract.ErrProviderRequest, "Torii organization response missing org.")
				}
				return map[string]any{"organization": org, "raw": record}, nil
			case "torii.get_app", "torii.get_user", "torii.get_contract":
				key := "app"
				if action == "torii.get_user" {
					key = "user"
				} else if action == "torii.get_contract" {
					key = "contract"
				}
				object, ok := record[key].(map[string]any)
				if !ok {
					return nil, contract.Errorf(contract.ErrProviderRequest, "Torii response missing %s.", key)
				}
				return map[string]any{key: object, "raw": record}, nil
			case "torii.list_workflows":
				items, ok := record["workflows"].([]any)
				if !ok {
					return nil, contract.Errorf(contract.ErrProviderRequest, "Torii workflows response must be an array.")
				}
				for _, item := range items {
					if _, ok := item.(map[string]any); !ok {
						return nil, contract.Errorf(contract.ErrProviderRequest, "Torii workflow item must be an object.")
					}
				}
				return map[string]any{"workflows": items, "raw": record}, nil
			default:
				key := toriiListKey(action)
				return toriiListResponse(record, key)
			}
		},
		Routes: map[string]providers.RESTRoute{
			"torii.get_organization": {Path: "/orgs/my"},
			"torii.list_apps": {
				Path:  "/apps",
				Query: []string{"fields", "aggs", "q", "sort", "filters", "size", "cursor", "includeLicenses"},
			},
			"torii.get_app": {Path: "/apps/{appId}", PathParams: map[string]string{"appId": "appId"}, Query: []string{"fields", "includeLicenses"}},
			"torii.list_users": {
				Path: "/users",
				Query: []string{
					"email", "lifecycleStatus", "isDeletedInIdentitySources", "isExternal",
					"firstName", "lastName", "idUsers", "sort", "size", "cursor",
					"aggs", "fields", "q", "view", "filters",
				},
			},
			"torii.get_user": {Path: "/users/{userId}", PathParams: map[string]string{"userId": "userId"}},
			"torii.list_contracts": {
				Path:  "/contracts",
				Query: []string{"fields", "q", "sort", "size", "cursor", "aggs", "filters"},
			},
			"torii.get_contract": {Path: "/contracts/{contractId}", PathParams: map[string]string{"contractId": "contractId"}, Query: []string{"fields"}},
			"torii.list_transactions": {
				Path:  "/transactions",
				Query: []string{"idApp", "source", "q", "mappingStatus", "sort", "size", "cursor", "fields"},
			},
			"torii.list_workflows": {Path: "/workflows", Query: []string{"type"}},
		},
	}

	return providers.ExecuteREST(ctx, e.client, spec, req)
}

func toriiListKey(action string) string {
	switch action {
	case "torii.list_apps":
		return "apps"
	case "torii.list_users":
		return "users"
	case "torii.list_contracts":
		return "contracts"
	default:
		return "transactions"
	}
}

func toriiListResponse(record map[string]any, key string) (any, error) {
	items, ok := record[key].([]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Torii %s response must be an array.", key)
	}
	for _, item := range items {
		if _, ok := item.(map[string]any); !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Torii %s item must be an object.", key)
		}
	}
	out := map[string]any{key: items, "count": nil, "total": nil, "nextCursor": nil, "raw": record}
	if value, ok := record["count"].(float64); ok {
		out["count"] = int(value)
	}
	if value, ok := record["total"].(float64); ok {
		out["total"] = int(value)
	}
	if value, ok := record["nextCursor"].(string); ok {
		out["nextCursor"] = value
	}
	return out, nil
}
