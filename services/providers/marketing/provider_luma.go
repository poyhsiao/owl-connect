package marketing

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const lumaDefaultBaseURL = "https://public-api.luma.com"

// lumaExecutor implements Luma calendar, event, and guest read actions.
type lumaExecutor struct {
	client  *http.Client
	baseURL string
}

func NewLumaExecutor() *lumaExecutor {
	return &lumaExecutor{client: http.DefaultClient, baseURL: lumaDefaultBaseURL}
}

func (e *lumaExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Luma", providers.APIKeyHeader("x-luma-api-key", ""))
	if err != nil {
		return nil, err
	}

	path, query, err := lumaRequestSpec(req.ActionID, req.Input)
	if err != nil {
		return nil, err
	}
	target := e.baseURL + path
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
		return nil, providers.ProviderRedactError(providers.ProviderStatusError(status, lumaErrorMessage(raw, status)), secret)
	}

	object, err := providers.ProviderJSONObject(raw, "Luma")
	if err != nil {
		return nil, err
	}
	switch req.ActionID {
	case "luma.get_self":
		return map[string]any{"user": object}, nil
	case "luma.get_calendar":
		return map[string]any{"calendar": object}, nil
	case "luma.get_event":
		return map[string]any{"event": object}, nil
	case "luma.get_event_guest":
		return map[string]any{"guest": object}, nil
	}
	entries, ok := object["entries"].([]any)
	hasMore, okHasMore := object["has_more"].(bool)
	if !ok || !okHasMore {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Luma returned an invalid page response.")
	}
	out := map[string]any{
		"hasMore":    hasMore,
		"nextCursor": providers.ProviderNullableString(object["next_cursor"]),
	}
	if req.ActionID == "luma.list_calendar_events" {
		out["events"] = entries
	} else {
		out["guests"] = entries
	}

	return out, nil
}

func lumaRequestSpec(action string, input map[string]any) (string, url.Values, error) {
	query := url.Values{}
	switch action {
	case "luma.get_self":
		return "/v1/users/get-self", query, nil
	case "luma.get_calendar":
		return "/v1/calendars/get", query, nil
	case "luma.get_event":
		lumaSetQuery(query, input, "event_id")
		return "/v1/events/get", query, nil
	case "luma.get_event_guest":
		if _, err := providers.ProviderInputString(input, "event_id"); err != nil {
			return "", nil, err
		}
		if _, err := providers.ProviderInputString(input, "id"); err != nil {
			return "", nil, err
		}
		lumaSetQuery(query, input, "event_id", "id")
		return "/v1/events/guests/get", query, nil
	case "luma.list_calendar_events":
		if status := providers.ProviderOptionalString(input, "status"); status != "" && status != "approved" && status != "pending" {
			return "", nil, contract.Errorf(contract.ErrInvalidInput, "status must be approved or pending.")
		}
		if sortColumn := providers.ProviderOptionalString(input, "sort_column"); sortColumn != "" && sortColumn != "start_at" {
			return "", nil, contract.Errorf(contract.ErrInvalidInput, "sort_column must be start_at.")
		}
		lumaSetQuery(query, input, "before", "after", "pagination_cursor", "pagination_limit", "platforms", "sort_column", "sort_direction", "status", "access")
		return "/v1/calendars/events/list", query, nil
	case "luma.list_event_guests":
		if _, err := providers.ProviderInputString(input, "event_id"); err != nil {
			return "", nil, err
		}
		if status := providers.ProviderOptionalString(input, "approval_status"); status != "" {
			switch status {
			case "approved", "session", "pending_approval", "invited", "declined", "waitlist":
			default:
				return "", nil, contract.Errorf(contract.ErrInvalidInput, "approval_status is invalid.")
			}
		}
		lumaSetQuery(query, input, "event_id", "approval_status", "pagination_cursor", "pagination_limit", "sort_column", "sort_direction")
		return "/v1/events/guests/list", query, nil
	default:
		return "", nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", action)
	}
}

func lumaSetQuery(query url.Values, input map[string]any, keys ...string) {
	for _, key := range keys {
		value, present := input[key]
		if !present || value == nil {
			continue
		}
		if list, ok := value.([]any); ok {
			for _, item := range list {
				query.Add(key, providers.ProviderStringValue(item))
			}
			continue
		}
		if _, isNumber := value.(float64); isNumber {
			query.Set(key, providers.ProviderStringValue(value))
			continue
		}
		if text := providers.ProviderStringOrEmpty(value); text != "" {
			query.Set(key, text)
			continue
		}
		text := fmt.Sprint(value)
		if text != "" {
			query.Set(key, text)
		}
	}
}

func lumaErrorMessage(raw []byte, status int) string {
	object, err := providers.ProviderJSONObject(raw, "Luma")
	if err != nil {
		return strings.TrimSpace(string(raw))
	}
	for _, key := range []string{"message", "error", "detail"} {
		if text := providers.ProviderStringOrEmpty(object[key]); text != "" {
			return text
		}
	}

	return http.StatusText(status)
}
