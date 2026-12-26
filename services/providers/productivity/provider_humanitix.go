package productivity

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const humanitixBaseURL = "https://api.humanitix.com/v1"

// humanitixExecutor implements Humanitix event and tag actions.
type humanitixExecutor struct {
	client  *http.Client
	baseURL string
}

func NewHumanitixExecutor() *humanitixExecutor {
	return &humanitixExecutor{client: http.DefaultClient, baseURL: humanitixBaseURL}
}

func (e *humanitixExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	switch req.ActionID {
	case "humanitix.list_events", "humanitix.get_event", "humanitix.list_tags":
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Humanitix", providers.APIKeyHeader("x-api-key", ""))
	if err != nil {
		return nil, err
	}
	path, query := "", url.Values{}
	switch req.ActionID {
	case "humanitix.list_events":
		path = "/events"
		if err := humanitixEventsQuery(req.Input, query); err != nil {
			return nil, err
		}
	case "humanitix.get_event":
		id, err := providers.ProviderInputString(req.Input, "eventId")
		if err != nil {
			return nil, err
		}
		path = "/events/" + providers.JSEncode(id)
	case "humanitix.list_tags":
		path = "/tags"
		if page, ok, err := providers.ProviderOptionalInt(req.Input, "page"); err != nil {
			return nil, err
		} else if ok {
			if page < 1 {
				return nil, contract.Errorf(contract.ErrInvalidInput, "page must be at least 1.")
			}
			query.Set("page", strconv.Itoa(page))
		}
	}
	target := e.baseURL + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  http.MethodGet,
		URL:     target,
		Headers: map[string]string{"x-api-key": auth.HeaderValue},
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	payload := humanitixPayload(raw)
	if status < 200 || status >= 300 {
		return nil, providers.ProviderRedactError(providers.ProviderStatusError(status, humanitixMessage(payload)), secret)
	}
	record, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Humanitix returned a non-object JSON response.")
	}
	switch req.ActionID {
	case "humanitix.list_events":
		return humanitixPage(record, "events")
	case "humanitix.get_event":
		event, ok := record["event"].(map[string]any)
		if !ok {
			event = record
		}
		return map[string]any{"event": event}, nil
	default:
		return humanitixPage(record, "tags")
	}
}

func humanitixEventsQuery(input map[string]any, query url.Values) error {
	if page, ok, err := providers.ProviderOptionalInt(input, "page"); err != nil {
		return err
	} else if ok {
		if page < 1 {
			return contract.Errorf(contract.ErrInvalidInput, "page must be at least 1.")
		}
		query.Set("page", strconv.Itoa(page))
	}
	if pageSize, ok, err := providers.ProviderOptionalInt(input, "pageSize"); err != nil {
		return err
	} else if ok {
		if pageSize < 1 || pageSize > 100 {
			return contract.Errorf(contract.ErrInvalidInput, "pageSize must be from 1 to 100.")
		}
		query.Set("pageSize", strconv.Itoa(pageSize))
	}
	if since := providers.ProviderOptionalString(input, "since"); since != "" {
		query.Set("since", since)
	}
	if value, ok := input["inFutureOnly"].(bool); ok {
		query.Set("inFutureOnly", strconv.FormatBool(value))
	}
	if location := providers.ProviderOptionalString(input, "overrideLocation"); location != "" {
		if len(location) != 2 {
			return contract.Errorf(contract.ErrInvalidInput, "overrideLocation must be a 2-letter code.")
		}
		query.Set("overrideLocation", strings.ToUpper(location))
	}
	return nil
}

func humanitixPage(record map[string]any, key string) (map[string]any, error) {
	items, ok := record[key].([]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Humanitix response missing %s array.", key)
	}
	pagination := map[string]any{}
	for _, field := range []string{"page", "pageSize", "total"} {
		value, ok := record[field].(float64)
		if !ok || value < 0 || value != float64(int(value)) {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Humanitix response missing integer field %s.", field)
		}
		pagination[field] = value
	}
	return map[string]any{key: items, "pagination": pagination}, nil
}

func humanitixPayload(raw []byte) any {
	if strings.TrimSpace(string(raw)) == "" {
		return map[string]any{}
	}
	payload, err := providers.ProviderJSONValue(raw)
	if err != nil {
		return strings.TrimSpace(string(raw))
	}
	return payload
}

func humanitixMessage(payload any) string {
	record, ok := payload.(map[string]any)
	if !ok {
		return ""
	}
	for _, key := range []string{"message", "error", "detail"} {
		if text, ok := record[key].(string); ok && strings.TrimSpace(text) != "" {
			return text
		}
	}
	return ""
}
