package productivity

import (
	"context"
	"net/http"
	"net/url"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const eventzillaBaseURL = "https://www.eventzillaapi.net/api/v2"

type eventzillaExecutor struct {
	client  *http.Client
	baseURL string
}

func NewEventzillaExecutor() *eventzillaExecutor {
	return &eventzillaExecutor{client: http.DefaultClient, baseURL: eventzillaBaseURL}
}

var eventzillaActions = map[string]bool{
	"eventzilla.list_events":             true,
	"eventzilla.get_event":               true,
	"eventzilla.list_event_tickets":      true,
	"eventzilla.list_event_transactions": true,
	"eventzilla.list_event_attendees":    true,
	"eventzilla.list_users":              true,
	"eventzilla.get_user":                true,
	"eventzilla.get_transaction":         true,
	"eventzilla.get_attendee":            true,
}

func (e *eventzillaExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	if !eventzillaActions[req.ActionID] {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Eventzilla", providers.APIKeyHeader("x-api-key", ""))
	if err != nil {
		return nil, err
	}

	query := url.Values{}
	path := ""
	action := strings.TrimPrefix(req.ActionID, "eventzilla.")
	switch action {
	case "list_events":
		path = "/events"
		eventzillaOptionalQuery(query, req.Input, []string{"offset", "limit", "status", "category"})
	case "list_users":
		path = "/users/"
		eventzillaOptionalQuery(query, req.Input, []string{"offset", "limit"})
	case "get_transaction":
		checkoutID, hasCheckout := eventzillaPositiveInt(req.Input, "checkout_id")
		refno := providers.ProviderOptionalString(req.Input, "refno")
		if hasCheckout == (refno != "") {
			return nil, contract.Errorf(contract.ErrInvalidInput, "Provide exactly one of checkout_id or refno.")
		}
		if hasCheckout {
			path = "/transactions/" + providers.JSEncode(providers.ProviderStringValue(float64(checkoutID)))
		} else {
			path = "/transactions/" + providers.JSEncode(refno)
		}
	case "list_event_tickets", "list_event_transactions", "list_event_attendees", "get_event":
		eventID, err := eventzillaRequiredPositiveInt(req.Input, "eventid")
		if err != nil {
			return nil, err
		}
		segment := providers.ProviderStringValue(float64(eventID))
		path = "/events/" + segment
		switch action {
		case "list_event_transactions":
			path += "/transactions"
			eventzillaOptionalQuery(query, req.Input, []string{"offset", "limit"})
		case "list_event_attendees":
			path += "/attendees"
			eventzillaOptionalQuery(query, req.Input, []string{"offset", "limit"})
		case "list_event_tickets":
			path += "/tickets"
		}
	case "get_user":
		userID, err := eventzillaRequiredPositiveInt(req.Input, "userid")
		if err != nil {
			return nil, err
		}
		path = "/users/" + providers.ProviderStringValue(float64(userID))
	case "get_attendee":
		attendeeID, err := eventzillaRequiredPositiveInt(req.Input, "attendeeid")
		if err != nil {
			return nil, err
		}
		path = "/attendees/" + providers.ProviderStringValue(float64(attendeeID))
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
		return nil, providers.ProviderRedactError(providers.ProviderStatusError(status, eventzillaErrorMessage(raw)), secret)
	}
	value, err := providers.ProviderJSONValue(raw)
	if err != nil {
		return nil, providers.ProviderRedactError(contract.Errorf(contract.ErrProviderRequest, "Eventzilla returned invalid JSON."), secret)
	}
	object, _ := value.(map[string]any)
	if object == nil {
		return nil, providers.ProviderRedactError(contract.Errorf(contract.ErrProviderRequest, "Eventzilla returned an unexpected response."), secret)
	}
	switch action {
	case "list_events":
		return map[string]any{"pagination": object["pagination"], "events": eventzillaArray(object, "events")}, nil
	case "get_event":
		return map[string]any{"event": eventzillaFirst(object, "events")}, nil
	case "list_event_tickets":
		return map[string]any{"tickets": eventzillaArray(object, "tickets"), "donation": eventzillaArray(object, "donation")}, nil
	case "list_event_transactions":
		return map[string]any{"pagination": object["pagination"], "transactions": eventzillaArray(object, "transactions")}, nil
	case "list_event_attendees":
		return map[string]any{"attendees": eventzillaArray(object, "attendees")}, nil
	case "list_users":
		return map[string]any{"pagination": object["pagination"], "users": eventzillaArray(object, "users")}, nil
	case "get_user":
		return map[string]any{"user": eventzillaFirst(object, "users")}, nil
	case "get_transaction":
		return map[string]any{"transaction": eventzillaFirst(object, "transaction")}, nil
	case "get_attendee":
		return map[string]any{"attendee": eventzillaFirst(object, "attendees")}, nil
	default:
		return object, nil
	}
}

func eventzillaOptionalQuery(query url.Values, input map[string]any, fields []string) {
	for _, field := range fields {
		if value := providers.ProviderStringValue(input[field]); value != "" {
			query.Set(field, value)
		}
	}
}

func eventzillaPositiveInt(input map[string]any, field string) (int, bool) {
	number, ok := providers.ProviderInteger(input[field])
	return number, ok && number > 0
}

func eventzillaRequiredPositiveInt(input map[string]any, field string) (int, error) {
	number, ok := eventzillaPositiveInt(input, field)
	if !ok {
		return 0, contract.Errorf(contract.ErrInvalidInput, "%s must be a positive integer.", field)
	}
	return number, nil
}

func eventzillaArray(object map[string]any, key string) []any {
	items, _ := object[key].([]any)
	if items == nil {
		return []any{}
	}
	return items
}

func eventzillaFirst(object map[string]any, key string) any {
	items := eventzillaArray(object, key)
	if len(items) == 0 {
		return nil
	}
	return items[0]
}

func eventzillaErrorMessage(raw []byte) string {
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
