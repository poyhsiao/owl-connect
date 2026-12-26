package comms

import (
	"context"
	"net/http"
	"net/url"

	"app/services/contract"
	"app/services/providers"
)

const textitBaseURL = "https://textit.com/api/v2"

type textitExecutor struct {
	client  *http.Client
	baseURL string
}

func NewTextitExecutor() *textitExecutor {
	return &textitExecutor{client: http.DefaultClient, baseURL: textitBaseURL}
}

func (e *textitExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	spec := providers.RESTSpec{
		Label:   "TextIt",
		BaseURL: e.baseURL,
		Auth:    providers.APIKeyHeader("Authorization", "Token "),
		Headers: map[string]string{"accept": "application/json", "content-type": "application/json"},
		Message: func(payload any, _ int) string { return providers.ProviderRESTPayloadMessage(payload) },
		Validate: func(action string, input map[string]any) error {
			switch action {
			case "textit.update_contact", "textit.delete_contact":
				uuid := providers.ProviderOptionalString(input, "uuid")
				urn := providers.ProviderOptionalString(input, "urn")
				if (uuid == "") == (urn == "") {
					return contract.Errorf(contract.ErrInvalidInput, "exactly one of uuid or urn is required.")
				}
				if action == "textit.update_contact" {
					if urn != "" {
						if items, ok := input["urns"].([]any); ok && len(items) > 0 {
							return contract.Errorf(contract.ErrInvalidInput, "urns must not be sent when updating by urn.")
						}
					}
					for _, key := range []string{"name", "language", "urns", "groups", "fields"} {
						if value, exists := input[key]; exists && value != nil {
							return nil
						}
					}
					return contract.Errorf(contract.ErrInvalidInput, "at least one contact field is required.")
				}
			case "textit.create_group":
				_, err := providers.ProviderInputString(input, "name")
				return err
			case "textit.update_group":
				for _, key := range []string{"uuid", "name"} {
					if _, err := providers.ProviderInputString(input, key); err != nil {
						return err
					}
				}
			case "textit.delete_group":
				_, err := providers.ProviderInputString(input, "uuid")
				return err
			case "textit.send_message":
				if _, err := providers.ProviderInputString(input, "text"); err != nil {
					return err
				}
			case "textit.send_broadcast":
				hasRecipients := false
				for _, key := range []string{"urns", "contacts", "groups"} {
					if items, ok := input[key].([]any); ok && len(items) > 0 {
						hasRecipients = true
					}
				}
				if !hasRecipients {
					return contract.Errorf(contract.ErrInvalidInput, "at least one of urns, contacts, or groups is required.")
				}
			}
			return nil
		},
		ExtraQuery: func(action string, input map[string]any) map[string]string {
			query := map[string]string{}
			switch action {
			case "textit.list_contacts":
				for _, key := range []string{"uuid", "urn", "group", "before", "after", "cursor"} {
					if value := input[key]; value != nil {
						query[key] = providers.ProviderQueryString(value)
					}
				}
			case "textit.list_groups":
				for _, key := range []string{"uuid", "name", "cursor"} {
					if value := input[key]; value != nil {
						query[key] = providers.ProviderQueryString(value)
					}
				}
				if manual, ok, _ := providers.OptionalBool(input, "manualOnly"); ok && manual {
					query["manual_only"] = "1"
				}
			case "textit.list_messages":
				for _, key := range []string{"uuid", "folder", "before", "after", "cursor"} {
					if value := input[key]; value != nil {
						query[key] = providers.ProviderQueryString(value)
					}
				}
			case "textit.list_broadcasts":
				for _, key := range []string{"uuid", "before", "after", "cursor"} {
					if value := input[key]; value != nil {
						query[key] = providers.ProviderQueryString(value)
					}
				}
			case "textit.update_contact", "textit.delete_contact", "textit.update_group", "textit.delete_group":
				for _, key := range []string{"uuid", "urn"} {
					if value := providers.ProviderOptionalString(input, key); value != "" {
						query[key] = value
					}
				}
			}
			return query
		},
		Prepare: func(action string, input map[string]any) (map[string]any, error) {
			keys := map[string][]string{
				"textit.create_contact": {"name", "language", "urns", "groups", "fields"},
				"textit.update_contact": {"name", "language", "urns", "groups", "fields"},
				"textit.create_group":   {"name"},
				"textit.update_group":   {"name"},
				"textit.send_message":   {"contact", "text", "attachments", "quick_replies"},
				"textit.send_broadcast": {"urns", "contacts", "groups", "text", "attachments", "quick_replies", "base_language"},
			}
			fields, ok := keys[action]
			if !ok {
				return input, nil
			}
			merged := make(map[string]any, len(input)+len(fields))
			for key, value := range input {
				merged[key] = value
			}
			for key, value := range providers.ProviderPickMap(input, fields...) {
				merged[key] = value
			}
			return merged, nil
		},
		Transform: func(action string, payload any, _ http.Header, _ map[string]any) (any, error) {
			switch action {
			case "textit.list_contacts", "textit.list_groups", "textit.list_messages", "textit.list_broadcasts":
				resource := map[string]string{
					"textit.list_contacts": "contacts", "textit.list_groups": "groups",
					"textit.list_messages": "messages", "textit.list_broadcasts": "broadcasts",
				}[action]
				record, ok := payload.(map[string]any)
				if !ok {
					return nil, contract.Errorf(contract.ErrProviderRequest, "TextIt returned an invalid %s page.", resource)
				}
				results, _ := record["results"].([]any)
				if results == nil {
					results = []any{}
				}
				return map[string]any{
					"nextCursor":     textitCursor(record["next"]),
					"previousCursor": textitCursor(record["previous"]),
					resource:         results,
					"raw":            record,
				}, nil
			case "textit.get_workspace":
				return map[string]any{"workspace": payload, "raw": payload}, nil
			case "textit.create_contact", "textit.update_contact":
				return map[string]any{"contact": payload, "raw": payload}, nil
			case "textit.create_group", "textit.update_group":
				return map[string]any{"group": payload, "raw": payload}, nil
			case "textit.send_message":
				return map[string]any{"message": payload, "raw": payload}, nil
			case "textit.send_broadcast":
				return map[string]any{"broadcast": payload, "raw": payload}, nil
			case "textit.delete_contact", "textit.delete_group":
				return map[string]any{"deleted": true}, nil
			}
			return payload, nil
		},
		Routes: map[string]providers.RESTRoute{
			"textit.get_workspace":   {Path: "/workspace.json"},
			"textit.list_contacts":   {Path: "/contacts.json"},
			"textit.create_contact":  {Method: http.MethodPost, Path: "/contacts.json", ForwardInput: true},
			"textit.update_contact":  {Method: http.MethodPost, Path: "/contacts.json", Query: []string{"uuid", "urn"}, ForwardInput: true},
			"textit.delete_contact":  {Method: http.MethodDelete, Path: "/contacts.json"},
			"textit.list_groups":     {Path: "/groups.json"},
			"textit.create_group":    {Method: http.MethodPost, Path: "/groups.json", ForwardInput: true},
			"textit.update_group":    {Method: http.MethodPost, Path: "/groups.json", Query: []string{"uuid"}, ForwardInput: true},
			"textit.delete_group":    {Method: http.MethodDelete, Path: "/groups.json"},
			"textit.list_messages":   {Path: "/messages.json"},
			"textit.send_message":    {Method: http.MethodPost, Path: "/messages.json", ForwardInput: true},
			"textit.list_broadcasts": {Path: "/broadcasts.json"},
			"textit.send_broadcast":  {Method: http.MethodPost, Path: "/broadcasts.json", ForwardInput: true},
		},
	}

	return providers.ExecuteREST(ctx, e.client, spec, req)
}

func textitCursor(value any) any {
	text, ok := value.(string)
	if !ok || text == "" {
		return nil
	}
	parsed, err := url.Parse(text)
	if err != nil {
		return nil
	}
	cursor := parsed.Query().Get("cursor")
	if cursor == "" {
		return nil
	}
	return cursor
}
