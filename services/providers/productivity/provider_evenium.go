package productivity

import (
	"context"
	"net/http"
	"net/url"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const eveniumBaseURL = "https://evenium.com"

type eveniumExecutor struct {
	client  *http.Client
	baseURL string
}

func NewEveniumExecutor() *eveniumExecutor {
	return &eveniumExecutor{client: http.DefaultClient, baseURL: eveniumBaseURL}
}

var eveniumActions = map[string]bool{
	"evenium.list_events":           true,
	"evenium.get_event":             true,
	"evenium.list_guests":           true,
	"evenium.get_guest":             true,
	"evenium.get_guest_status":      true,
	"evenium.get_guest_post_status": true,
}

func (e *eveniumExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	if !eveniumActions[req.ActionID] {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Evenium", providers.APIKeyHeader("X-Evenium-Token", ""))
	if err != nil {
		return nil, err
	}

	query := url.Values{}
	path := ""
	switch req.ActionID {
	case "evenium.list_events":
		path = "/api/1/events"
		eveniumQueryFields(query, req.Input, []string{
			"maxResults", "firstResult", "startsAfter", "startsBefore", "endsAfter", "endsBefore",
			"createdAfter", "createdBefore", "title", "status",
		})
	case "evenium.get_event":
		eventID, err := providers.ProviderInputString(req.Input, "eventId")
		if err != nil {
			return nil, err
		}
		path = "/api/1/events/" + providers.JSEncode(eventID)
	case "evenium.list_guests":
		eventID, err := providers.ProviderInputString(req.Input, "eventId")
		if err != nil {
			return nil, err
		}
		path = "/api/1/events/" + providers.JSEncode(eventID) + "/guests"
		eveniumQueryFields(query, req.Input, []string{
			"maxResults", "firstResult", "status", "since", "until", "lastName", "firstName", "email", "company",
		})
		if fields, ok := req.Input["fields"].([]any); ok {
			names := make([]string, 0, len(fields))
			for _, item := range fields {
				if text, ok := item.(string); ok && strings.TrimSpace(text) != "" {
					names = append(names, strings.TrimSpace(text))
				}
			}
			if len(names) > 0 {
				query.Set("fields", strings.Join(names, ","))
			}
		}
	case "evenium.get_guest":
		eventID, err := providers.ProviderInputString(req.Input, "eventId")
		if err != nil {
			return nil, err
		}
		contactID := providers.ProviderOptionalString(req.Input, "contactId")
		guestCode := providers.ProviderOptionalString(req.Input, "guestCode")
		if (contactID == "" && guestCode == "") || (contactID != "" && guestCode != "") {
			return nil, contract.Errorf(contract.ErrInvalidInput, "Provide exactly one of contactId or guestCode.")
		}
		path = "/api/1/events/" + providers.JSEncode(eventID) + "/guests/"
		if guestCode != "" {
			path += "guestCode/" + providers.JSEncode(guestCode)
		} else {
			path += providers.JSEncode(contactID)
		}
		if fields, ok := req.Input["fields"].([]any); ok {
			names := make([]string, 0, len(fields))
			for _, item := range fields {
				if text, ok := item.(string); ok && strings.TrimSpace(text) != "" {
					names = append(names, strings.TrimSpace(text))
				}
			}
			if len(names) > 0 {
				query.Set("fields", strings.Join(names, ","))
			}
		}
	case "evenium.get_guest_status", "evenium.get_guest_post_status":
		eventID, err := providers.ProviderInputString(req.Input, "eventId")
		if err != nil {
			return nil, err
		}
		contactID, err := providers.ProviderInputString(req.Input, "contactId")
		if err != nil {
			return nil, err
		}
		suffix := "status"
		if req.ActionID == "evenium.get_guest_post_status" {
			suffix = "postStatus"
		}
		path = "/api/1/events/" + providers.JSEncode(eventID) + "/guests/" + providers.JSEncode(contactID) + "/" + suffix
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	target := strings.TrimRight(e.baseURL, "/") + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  http.MethodGet,
		URL:     target,
		Headers: map[string]string{auth.HeaderName: auth.HeaderValue},
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	if status < 200 || status >= 300 {
		return nil, providers.ProviderRedactError(providers.ProviderStatusError(status, eveniumErrorMessage(raw)), secret)
	}
	value, err := providers.ProviderJSONValue(raw)
	if err != nil {
		return nil, providers.ProviderRedactError(contract.Errorf(contract.ErrProviderRequest, "Evenium returned invalid JSON."), secret)
	}
	object, _ := value.(map[string]any)
	if object == nil {
		return nil, providers.ProviderRedactError(contract.Errorf(contract.ErrProviderRequest, "Evenium returned an unexpected response."), secret)
	}
	switch req.ActionID {
	case "evenium.list_events":
		events, _ := object["event"].([]any)
		if events == nil {
			events = []any{}
		}
		return map[string]any{"nbrResults": object["nbrResults"], "maxResults": object["maxResults"], "firstResult": object["firstResult"], "more": object["more"], "events": events}, nil
	case "evenium.list_guests":
		guests, _ := object["guests"].([]any)
		if guests == nil {
			guests = []any{}
		}
		return map[string]any{"nbrResults": object["nbrResults"], "maxResults": object["maxResults"], "firstResult": object["firstResult"], "more": object["more"], "guests": guests}, nil
	case "evenium.get_event":
		return map[string]any{"event": object}, nil
	case "evenium.get_guest":
		return map[string]any{"guest": object}, nil
	case "evenium.get_guest_status":
		return map[string]any{"guestStatus": object}, nil
	case "evenium.get_guest_post_status":
		return map[string]any{"guestPostStatus": object}, nil
	default:
		return object, nil
	}
}

func eveniumQueryFields(query url.Values, input map[string]any, fields []string) {
	for _, field := range fields {
		if value := providers.ProviderStringValue(input[field]); value != "" {
			query.Set(field, value)
		}
	}
}

func eveniumErrorMessage(raw []byte) string {
	object, err := providers.ProviderJSONObject(raw, "")
	if err != nil {
		return ""
	}
	for _, key := range []string{"message", "error", "errorMessage"} {
		if message := providers.ProviderOptionalString(object, key); message != "" {
			return message
		}
	}
	return ""
}
