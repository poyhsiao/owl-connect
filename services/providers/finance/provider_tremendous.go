package finance

import (
	"context"
	"net/http"
	"strconv"

	"app/services/contract"
	"app/services/providers"
)

const tremendousBaseURL = "https://api.tremendous.com/api/v2"

type tremendousExecutor struct {
	client  *http.Client
	baseURL string
}

func NewTremendousExecutor() *tremendousExecutor {
	return &tremendousExecutor{client: http.DefaultClient, baseURL: tremendousBaseURL}
}

func (e *tremendousExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	spec := providers.RESTSpec{
		Label:   "Tremendous",
		BaseURL: e.baseURL,
		Auth:    providers.APIKeyHeader("Authorization", "Bearer "),
		Headers: map[string]string{"accept": "application/json"},
		Message: func(payload any, status int) string {
			record, ok := payload.(map[string]any)
			if ok {
				if errors, ok := record["errors"].(map[string]any); ok {
					if message, ok := errors["message"].(string); ok && message != "" {
						return message
					}
				}
				for _, key := range []string{"message", "error"} {
					if message, ok := record[key].(string); ok && message != "" {
						return message
					}
				}
			}
			return "Tremendous request failed with HTTP " + strconv.Itoa(status)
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
			case "tremendous.get_product", "tremendous.get_campaign", "tremendous.get_funding_source",
				"tremendous.get_order", "tremendous.get_reward", "tremendous.generate_reward_link":
				if _, err := providers.ProviderInputString(input, "id"); err != nil {
					return err
				}
			case "tremendous.create_order":
				if _, err := providers.ProviderInputString(input, "fundingSourceId"); err != nil {
					return err
				}
			}
			return nil
		},
		Prepare: func(action string, input map[string]any) (map[string]any, error) {
			out := map[string]any{}
			for key, value := range input {
				out[key] = value
			}
			switch action {
			case "tremendous.list_orders":
				for inputKey, queryKey := range map[string]string{
					"campaignId": "campaign_id", "externalId": "external_id",
					"createdAtGte": "created_at[gte]", "createdAtLte": "created_at[lte]",
				} {
					if value, ok := input[inputKey]; ok && value != nil {
						out[queryKey] = value
					}
				}
			case "tremendous.create_order":
				body := map[string]any{}
				if value, ok := input["externalId"]; ok && value != nil {
					body["external_id"] = value
				}
				body["payment"] = map[string]any{"funding_source_id": input["fundingSourceId"]}
				reward := map[string]any{}
				for inputKey, bodyKey := range map[string]string{
					"campaignId": "campaign_id", "products": "products", "value": "value",
					"recipient": "recipient", "deliverAt": "deliver_at", "customFields": "custom_fields",
					"language": "language", "delivery": "delivery",
				} {
					if value, ok := input[inputKey]; ok && value != nil {
						reward[bodyKey] = value
					}
				}
				body["reward"] = reward
				out = body
			}
			return out, nil
		},
		Transform: func(action string, payload any, _ http.Header, _ map[string]any) (any, error) {
			record, ok := payload.(map[string]any)
			if !ok {
				return nil, contract.Errorf(contract.ErrProviderRequest, "Tremendous response must be an object.")
			}
			if key, ok := tremendousListField(action); ok {
				items, ok := record[key].([]any)
				if !ok {
					return nil, contract.Errorf(contract.ErrProviderRequest, "Tremendous %s response must be an array.", key)
				}
				for _, item := range items {
					if _, ok := item.(map[string]any); !ok {
						return nil, contract.Errorf(contract.ErrProviderRequest, "Tremendous %s item must be an object.", key)
					}
				}
				out := map[string]any{tremendousOutputKey(action): items, "raw": record}
				if action == "tremendous.list_orders" || action == "tremendous.list_rewards" {
					total, ok := record["total_count"].(float64)
					if !ok {
						return nil, contract.Errorf(contract.ErrProviderRequest, "Tremendous response missing total_count.")
					}
					out["totalCount"] = int(total)
				}
				return out, nil
			}
			key := tremendousObjectField(action)
			object, ok := record[key].(map[string]any)
			if !ok {
				return nil, contract.Errorf(contract.ErrProviderRequest, "Tremendous response missing %s.", key)
			}
			return map[string]any{tremendousOutputKey(action): object, "raw": record}, nil
		},
		Routes: map[string]providers.RESTRoute{
			"tremendous.list_products":        {Path: "/products", Query: []string{"country", "currency", "subcategory"}},
			"tremendous.get_product":          {Path: "/products/{id}", PathParams: map[string]string{"id": "id"}},
			"tremendous.list_campaigns":       {Path: "/campaigns"},
			"tremendous.get_campaign":         {Path: "/campaigns/{id}", PathParams: map[string]string{"id": "id"}},
			"tremendous.list_funding_sources": {Path: "/funding_sources"},
			"tremendous.get_funding_source":   {Path: "/funding_sources/{id}", PathParams: map[string]string{"id": "id"}},
			"tremendous.list_organizations":   {Path: "/organizations"},
			"tremendous.list_orders": {
				Path: "/orders",
				Query: []string{
					"offset", "limit", "campaign_id", "external_id", "created_at[gte]", "created_at[lte]",
				},
			},
			"tremendous.get_order":    {Path: "/orders/{id}", PathParams: map[string]string{"id": "id"}},
			"tremendous.create_order": {Method: http.MethodPost, Path: "/orders", ForwardInput: true},
			"tremendous.list_rewards": {Path: "/rewards", Query: []string{"offset", "limit"}},
			"tremendous.get_reward":   {Path: "/rewards/{id}", PathParams: map[string]string{"id": "id"}},
			"tremendous.generate_reward_link": {
				Method: http.MethodPost, Path: "/rewards/{id}/generate_link",
				PathParams: map[string]string{"id": "id"},
			},
		},
	}

	return providers.ExecuteREST(ctx, e.client, spec, req)
}

func tremendousListField(action string) (string, bool) {
	switch action {
	case "tremendous.list_products":
		return "products", true
	case "tremendous.list_campaigns":
		return "campaigns", true
	case "tremendous.list_funding_sources":
		return "funding_sources", true
	case "tremendous.list_organizations":
		return "organizations", true
	case "tremendous.list_orders":
		return "orders", true
	case "tremendous.list_rewards":
		return "rewards", true
	default:
		return "", false
	}
}

func tremendousObjectField(action string) string {
	switch action {
	case "tremendous.get_product":
		return "product"
	case "tremendous.get_campaign":
		return "campaign"
	case "tremendous.get_funding_source":
		return "funding_source"
	case "tremendous.get_order", "tremendous.create_order":
		return "order"
	default:
		return "reward"
	}
}

func tremendousOutputKey(action string) string {
	switch action {
	case "tremendous.list_funding_sources":
		return "fundingSources"
	case "tremendous.get_funding_source":
		return "fundingSource"
	default:
		return tremendousObjectField(action)
	}
}
