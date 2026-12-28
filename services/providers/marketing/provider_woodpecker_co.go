package marketing

import (
	"context"
	"net/http"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const woodpeckerCoAPIBaseURL = "https://api.woodpecker.co/rest"

type woodpeckerCoExecutor struct {
	client  *http.Client
	baseURL string
}

func NewWoodpeckerCoExecutor() *woodpeckerCoExecutor {
	return &woodpeckerCoExecutor{client: http.DefaultClient, baseURL: woodpeckerCoAPIBaseURL}
}

var woodpeckerCoRoutes = map[string]providers.RESTRoute{
	"woodpecker_co.list_users": {
		Method: http.MethodGet, Path: "/v2/users",
		Query: []string{"page", "sort"},
	},
	"woodpecker_co.list_campaigns": {
		Method: http.MethodGet, Path: "/v1/campaign_list",
		Query: []string{"status"},
	},
	"woodpecker_co.get_campaign": {
		Method: http.MethodGet, Path: "/v2/campaigns/{campaign_id}",
		Required:   []string{"campaign_id"},
		PathParams: map[string]string{"campaign_id": "campaign_id"},
	},
	"woodpecker_co.get_campaign_statistics": {
		Method: http.MethodGet, Path: "/v1/campaign_list",
		Required: []string{"campaign_id"},
	},
	"woodpecker_co.list_prospects": {
		Method: http.MethodGet, Path: "/v1/prospects",
		Query: []string{"page", "per_page", "sort", "status", "interested", "activity", "diff"},
	},
	"woodpecker_co.list_mailboxes": {
		Method: http.MethodGet, Path: "/v2/mailboxes",
	},
	"woodpecker_co.get_mailbox": {
		Method: http.MethodGet, Path: "/v2/mailboxes/{mailbox_id}",
		Required:   []string{"mailbox_id"},
		PathParams: map[string]string{"mailbox_id": "mailbox_id"},
	},
}

func (e *woodpeckerCoExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	return providers.ExecuteREST(ctx, e.client, providers.RESTSpec{
		Label:   "Woodpecker.co",
		BaseURL: e.baseURL,
		Auth:    providers.APIKeyHeader("x-api-key", ""),
		Routes:  woodpeckerCoRoutes,
		Validate: func(action string, input map[string]any) error {
			switch action {
			case "woodpecker_co.get_campaign", "woodpecker_co.get_campaign_statistics":
				return woodpeckerCoPositiveInt(input, "campaign_id")
			case "woodpecker_co.get_mailbox":
				return woodpeckerCoPositiveInt(input, "mailbox_id")
			case "woodpecker_co.list_prospects":
				if ids, ok := input["ids"]; ok && ids != nil {
					if _, err := providers.ProviderInputStrings(input, "ids"); err != nil {
						return err
					}
				}
			}
			return nil
		},
		ExtraQuery: func(action string, input map[string]any) map[string]string {
			extra := map[string]string{}
			if action == "woodpecker_co.get_campaign_statistics" {
				extra["id"] = woodpeckerCoNumberString(input["campaign_id"])
			}
			if action == "woodpecker_co.list_prospects" {
				if ids, ok, err := providers.ProviderOptionalStrings(input, "ids"); err == nil && ok {
					numeric := make([]string, 0, len(ids))
					for _, id := range ids {
						if value, err := strconv.Atoi(strings.TrimSpace(id)); err == nil && value > 0 {
							numeric = append(numeric, strconv.Itoa(value))
						}
					}
					if len(numeric) > 0 {
						extra["id"] = strings.Join(numeric, ",")
					}
				}
				if contacted, ok, err := providers.ProviderOptionalBool(input, "contacted"); err == nil && ok {
					extra["contacted"] = strconv.FormatBool(contacted)
				}
			}
			return extra
		},
		Message: func(payload any, _ int) string {
			return providers.ProviderErrorMessage(payload)
		},
		Transform: woodpeckerCoTransform,
	}, req)
}

func woodpeckerCoPositiveInt(input map[string]any, name string) error {
	value, ok, err := providers.ProviderOptionalInt(input, name)
	if err != nil {
		return err
	}
	if !ok || value < 1 {
		return contract.Errorf(contract.ErrInvalidInput, "%s must be a positive integer.", name)
	}
	return nil
}

func woodpeckerCoNumberString(value any) string {
	switch typed := value.(type) {
	case float64:
		return strconv.FormatFloat(typed, 'f', -1, 64)
	case int:
		return strconv.Itoa(typed)
	case string:
		return strings.TrimSpace(typed)
	default:
		return ""
	}
}

func woodpeckerCoListPayload(payload any) []any {
	switch typed := payload.(type) {
	case []any:
		return typed
	case map[string]any:
		if items, ok := typed["content"].([]any); ok {
			return items
		}
	}
	return nil
}

func woodpeckerCoTransform(action string, payload any, _ http.Header, _ map[string]any) (any, error) {
	switch action {
	case "woodpecker_co.list_users":
		object, ok := payload.(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Woodpecker.co returned an invalid users payload.")
		}
		return map[string]any{
			"users":      woodpeckerCoListPayload(object["content"]),
			"pagination": providers.ProviderNullableObject(object["pagination_data"]),
			"raw":        object,
		}, nil
	case "woodpecker_co.list_campaigns", "woodpecker_co.list_prospects":
		items := woodpeckerCoListPayload(payload)
		if items == nil {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Woodpecker.co returned an invalid JSON array.")
		}
		key := "campaigns"
		if action == "woodpecker_co.list_prospects" {
			key = "prospects"
		}
		return map[string]any{key: items, "raw": items}, nil
	case "woodpecker_co.get_campaign":
		if _, ok := payload.(map[string]any); !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Woodpecker.co returned an invalid campaign payload.")
		}
		return map[string]any{"campaign": payload}, nil
	case "woodpecker_co.get_mailbox":
		if _, ok := payload.(map[string]any); !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Woodpecker.co returned an invalid mailbox payload.")
		}
		return map[string]any{"mailbox": payload}, nil
	case "woodpecker_co.list_mailboxes":
		items, ok := payload.([]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Woodpecker.co returned an invalid mailboxes payload.")
		}
		return map[string]any{"mailboxes": items, "raw": items}, nil
	case "woodpecker_co.get_campaign_statistics":
		items := woodpeckerCoListPayload(payload)
		first, _ := items[0].(map[string]any)
		if first == nil && len(items) == 0 {
			if object, ok := payload.(map[string]any); ok && len(object) == 0 {
				first = map[string]any{}
			}
		}
		return map[string]any{
			"statistics": providers.ProviderNullableObject(first["stats"]),
			"raw":        first,
		}, nil
	}
	return payload, nil
}
