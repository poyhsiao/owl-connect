package comms

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const frontDefaultBaseURL = "https://api2.frontapp.com"

type frontExecutor struct {
	client  *http.Client
	baseURL string
}

func NewFrontExecutor() *frontExecutor {
	return &frontExecutor{client: http.DefaultClient, baseURL: frontDefaultBaseURL}
}

func (e *frontExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	spec := providers.RESTSpec{
		Label:   "Front",
		BaseURL: e.baseURL,
		Auth:    providers.APIKeyHeader("Authorization", "Bearer "),
		Routes: map[string]providers.RESTRoute{
			"front.list_contacts": {
				Path:  "/contacts",
				Query: []string{"query", "limit", "pageToken", "sortBy", "sortOrder"},
			},
			"front.get_contact": {
				Path:       "/contacts/{contactId}",
				PathParams: map[string]string{"contactId": "contactId"},
			},
			"front.create_contact": {
				Method:       http.MethodPost,
				Path:         "/contacts",
				ForwardInput: true,
			},
			"front.update_contact": {
				Method:       http.MethodPatch,
				Path:         "/contacts/{contactId}",
				PathParams:   map[string]string{"contactId": "contactId"},
				ForwardInput: true,
			},
			"front.list_teammates": {Path: "/teammates"},
		},
		Validate: func(action string, input map[string]any) error {
			if action != "front.create_contact" && action != "front.update_contact" {
				return nil
			}
			if _, ok := input["contact"].(map[string]any); !ok {
				return contract.Errorf(contract.ErrInvalidInput, "contact must be an object.")
			}
			if action == "front.update_contact" && providers.ProviderOptionalString(input, "contactId") == "" {
				return contract.Errorf(contract.ErrInvalidInput, "contactId is required.")
			}
			return nil
		},
		ExtraQuery: func(action string, input map[string]any) map[string]string {
			if action != "front.list_contacts" {
				return nil
			}
			query := map[string]string{}
			frontQueryString(query, "q", input["query"])
			frontQueryString(query, "limit", input["limit"])
			frontQueryString(query, "page_token", input["pageToken"])
			frontQueryString(query, "sort_by", input["sortBy"])
			frontQueryString(query, "sort_order", input["sortOrder"])
			return query
		},
		Prepare: func(action string, input map[string]any) (map[string]any, error) {
			copied := make(map[string]any, len(input))
			for key, value := range input {
				copied[key] = value
			}
			if action == "front.create_contact" || action == "front.update_contact" {
				contact, ok := input["contact"].(map[string]any)
				if !ok {
					return nil, contract.Errorf(contract.ErrInvalidInput, "contact must be an object.")
				}
				delete(copied, "contact")
				delete(copied, "handles")
				var handles any
				if action == "front.create_contact" {
					handles = input["handles"]
				}
				for key, value := range frontContactBody(contact, handles) {
					copied[key] = value
				}
			}
			return copied, nil
		},
		Message: frontErrorMessage,
		StatusError: func(status int, message string) error {
			if status == http.StatusTooManyRequests {
				return &contract.RuntimeError{Code: "rate_limited", Status: http.StatusTooManyRequests, Message: message}
			}
			if status == http.StatusBadRequest || status == http.StatusNotFound || status == http.StatusUnprocessableEntity {
				return contract.Errorf(contract.ErrInvalidInput, "%s", message)
			}
			if status == http.StatusUnauthorized || status == http.StatusForbidden || status >= 500 {
				return providers.ProviderStatusError(http.StatusBadGateway, message)
			}
			return providers.ProviderStatusError(status, message)
		},
		Transform: func(action string, payload any, _ http.Header, _ map[string]any) (any, error) {
			switch action {
			case "front.create_contact", "front.get_contact":
				record, ok := payload.(map[string]any)
				if !ok {
					return nil, contract.Errorf(contract.ErrProviderRequest, "Front contact response must be an object.")
				}
				return map[string]any{"contact": frontNormalizeContact(record)}, nil
			case "front.update_contact":
				return map[string]any{"success": true}, nil
			case "front.list_contacts":
				record, ok := payload.(map[string]any)
				if !ok {
					return nil, contract.Errorf(contract.ErrProviderRequest, "Front list response must be an object.")
				}
				items, ok := record["_results"].([]any)
				if !ok {
					return nil, contract.Errorf(contract.ErrProviderRequest, "Front response is missing _results.")
				}
				contacts := make([]any, 0, len(items))
				for _, item := range items {
					entry, ok := item.(map[string]any)
					if !ok {
						return nil, contract.Errorf(contract.ErrProviderRequest, "Front contact must be an object.")
					}
					contacts = append(contacts, frontNormalizeContact(entry))
				}
				next := any(nil)
				nextPageToken := any(nil)
				if pagination, ok := record["_pagination"].(map[string]any); ok {
					if value, ok := pagination["next"].(string); ok && value != "" {
						next = value
						if parsed, err := url.Parse(value); err == nil {
							nextPageToken = providers.ProviderNullableString(any(parsed.Query().Get("page_token")))
						}
					}
				}
				return map[string]any{
					"contacts":   contacts,
					"pagination": map[string]any{"next": next, "nextPageToken": nextPageToken},
				}, nil
			case "front.list_teammates":
				record, ok := payload.(map[string]any)
				if !ok {
					return nil, contract.Errorf(contract.ErrProviderRequest, "Front list response must be an object.")
				}
				items, ok := record["_results"].([]any)
				if !ok {
					return nil, contract.Errorf(contract.ErrProviderRequest, "Front response is missing _results.")
				}
				teammates := make([]any, 0, len(items))
				for _, item := range items {
					entry, ok := item.(map[string]any)
					if !ok {
						return nil, contract.Errorf(contract.ErrProviderRequest, "Front teammate must be an object.")
					}
					teammates = append(teammates, frontNormalizeTeammate(entry))
				}
				return map[string]any{"teammates": teammates}, nil
			default:
				return payload, nil
			}
		},
	}

	return providers.ExecuteREST(ctx, e.client, spec, req)
}

func frontQueryString(query map[string]string, key string, value any) {
	switch typed := value.(type) {
	case string:
		if typed != "" {
			query[key] = typed
		}
	case float64:
		query[key] = fmt.Sprintf("%.0f", typed)
	case int:
		query[key] = fmt.Sprintf("%d", typed)
	}
}

func frontContactBody(contact map[string]any, handles any) map[string]any {
	body := map[string]any{}
	for inputKey, upstream := range map[string]string{
		"name": "name", "description": "description", "links": "links",
		"listNames": "list_names", "customFields": "custom_fields",
	} {
		if value, ok := contact[inputKey]; ok && value != nil {
			body[upstream] = value
		}
	}
	if handles != nil {
		items, ok := handles.([]any)
		if !ok {
			return body
		}
		normalized := make([]any, 0, len(items))
		for _, item := range items {
			entry, ok := item.(map[string]any)
			if !ok {
				continue
			}
			normalized = append(normalized, map[string]any{
				"handle": providers.ProviderOptionalString(entry, "handle"),
				"source": providers.ProviderOptionalString(entry, "source"),
			})
		}
		body["handles"] = normalized
	}
	return body
}

func frontNormalizeContact(record map[string]any) map[string]any {
	lists := []any{}
	if entries, ok := record["lists"].([]any); ok {
		for _, item := range entries {
			if entry, ok := item.(map[string]any); ok {
				lists = append(lists, map[string]any{
					"id":        providers.ProviderOptionalString(entry, "id"),
					"name":      providers.ProviderOptionalString(entry, "name"),
					"isPrivate": entry["is_private"] == true,
				})
			}
		}
	}
	handles := []any{}
	if entries, ok := record["handles"].([]any); ok {
		for _, item := range entries {
			if entry, ok := item.(map[string]any); ok {
				handles = append(handles, map[string]any{
					"handle": providers.ProviderOptionalString(entry, "handle"),
					"source": providers.ProviderOptionalString(entry, "source"),
				})
			}
		}
	}
	customFields, _ := record["custom_fields"].(map[string]any)
	if customFields == nil {
		customFields = map[string]any{}
	}
	links := []any{}
	if entries, ok := record["links"].([]any); ok {
		links = entries
	}
	return map[string]any{
		"id":           providers.ProviderOptionalString(record, "id"),
		"name":         providers.ProviderNullableString(record["name"]),
		"description":  providers.ProviderNullableString(record["description"]),
		"avatarUrl":    providers.ProviderNullableString(record["avatar_url"]),
		"links":        links,
		"lists":        lists,
		"handles":      handles,
		"customFields": customFields,
		"isPrivate":    record["is_private"] == true,
	}
}

func frontNormalizeTeammate(record map[string]any) map[string]any {
	customFields, _ := record["custom_fields"].(map[string]any)
	if customFields == nil {
		customFields = map[string]any{}
	}
	return map[string]any{
		"id":           providers.ProviderOptionalString(record, "id"),
		"email":        providers.ProviderOptionalString(record, "email"),
		"username":     providers.ProviderOptionalString(record, "username"),
		"firstName":    providers.ProviderOptionalString(record, "first_name"),
		"lastName":     providers.ProviderOptionalString(record, "last_name"),
		"isAdmin":      record["is_admin"] == true,
		"isAvailable":  record["is_available"] == true,
		"isBlocked":    record["is_blocked"] == true,
		"type":         providers.ProviderOptionalString(record, "type"),
		"customFields": customFields,
	}
}

func frontErrorMessage(payload any, status int) string {
	if text, ok := payload.(string); ok && strings.TrimSpace(text) != "" {
		return text
	}
	record, ok := payload.(map[string]any)
	if !ok {
		return fmt.Sprintf("front request failed with status %d", status)
	}
	for _, key := range []string{"message", "_error", "error"} {
		if value, ok := record[key].(string); ok && value != "" {
			return value
		}
	}
	if nested, ok := record["error"].(map[string]any); ok {
		if value, ok := nested["message"].(string); ok && value != "" {
			return value
		}
	}
	return fmt.Sprintf("front request failed with status %d", status)
}
