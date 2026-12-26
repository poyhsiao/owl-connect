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

const oncehubDefaultBaseURL = "https://api.oncehub.com"

type oncehubExecutor struct {
	client  *http.Client
	baseURL string
}

func NewOnceHubExecutor() *oncehubExecutor {
	return &oncehubExecutor{client: http.DefaultClient}
}

var oncehubPaths = map[string]string{
	"oncehub.list_booking_pages": "/v2/booking-pages",
	"oncehub.list_bookings":      "/v2/bookings",
	"oncehub.list_event_types":   "/v2/event-types",
}

func (e *oncehubExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	path, ok := oncehubPaths[req.ActionID]
	if !ok {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "OnceHub", providers.APIKeyHeader("API-Key", ""))
	if err != nil {
		return nil, err
	}
	input := req.Input
	if providers.ProviderOptionalString(input, "after") != "" && providers.ProviderOptionalString(input, "before") != "" {
		return nil, contract.Errorf(contract.ErrInvalidInput, "after and before cannot be used together.")
	}
	if limit, ok, err := providers.ProviderOptionalInt(input, "limit"); err != nil || ok && (limit < 1 || limit > 100) {
		return nil, contract.Errorf(contract.ErrInvalidInput, "limit must be between 1 and 100.")
	}
	query := url.Values{}
	for _, key := range []string{"limit", "after", "before"} {
		value := providers.ProviderStringValue(input[key])
		if number, ok := input[key].(int); ok {
			value = strconv.Itoa(number)
		}
		if value != "" {
			query.Set(key, value)
		}
	}
	if items, ok := input["expand"].([]any); ok && len(items) > 0 {
		parts := make([]string, 0, len(items))
		for _, item := range items {
			if text := providers.ProviderStringValue(item); text != "" {
				parts = append(parts, text)
			}
		}
		if len(parts) > 0 {
			query.Set("expand", strings.Join(parts, ","))
		}
	}
	if value := providers.ProviderOptionalString(input, "lastUpdatedTimeGt"); value != "" {
		query.Set("last_updated_time.gt", value)
	}

	baseURL := e.baseURL
	if baseURL == "" {
		baseURL = oncehubDefaultBaseURL
	}
	target := strings.TrimRight(baseURL, "/") + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	var headers http.Header
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:         http.MethodGet,
		URL:            target,
		Headers:        map[string]string{"API-Key": auth.HeaderValue},
		ResponseHeader: &headers,
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	object, err := providers.ProviderJSONObject(raw, "OnceHub")
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	if status < http.StatusOK || status >= http.StatusMultipleChoices {
		message := providers.ProviderOptionalString(object, "message")
		if message == "" {
			message = "OnceHub request failed."
		}
		return nil, providers.ProviderRedactError(providers.ProviderStatusError(status, message), secret)
	}
	data, ok := object["data"].([]any)
	if !ok {
		return nil, providers.ProviderRedactError(contract.Errorf(contract.ErrProviderRequest, "OnceHub returned invalid list response."), secret)
	}
	nextCursor, previousCursor := oncehubParseLink(headers.Get("link"))
	hasMore := nextCursor != ""
	if flag, ok := object["has_more"].(bool); ok {
		hasMore = flag
	}
	return map[string]any{
		"object":         oncehubObjectName(object["object"]),
		"data":           data,
		"hasMore":        hasMore,
		"nextCursor":     nextCursor,
		"previousCursor": previousCursor,
		"requestId":      headers.Get("request-id"),
	}, nil
}

func oncehubObjectName(value any) string {
	if text, ok := value.(string); ok && text != "" {
		return text
	}
	return "list"
}

func oncehubParseLink(header string) (string, string) {
	var next, previous string
	for _, segment := range strings.Split(header, ",") {
		parts := strings.Split(strings.TrimSpace(segment), ";")
		link := strings.TrimSpace(parts[0])
		if !strings.HasPrefix(link, "<") || !strings.HasSuffix(link, ">") {
			continue
		}
		for _, parameter := range parts[1:] {
			switch strings.TrimSpace(parameter) {
			case `rel="next"`:
				next = oncehubCursorFromURL(link[1:len(link)-1], "after")
			case `rel="previous"`:
				previous = oncehubCursorFromURL(link[1:len(link)-1], "before")
			}
		}
	}
	return next, previous
}

func oncehubCursorFromURL(raw, key string) string {
	parsed, err := url.Parse(raw)
	if err != nil {
		return ""
	}
	return parsed.Query().Get(key)
}
