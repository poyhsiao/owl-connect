package productivity

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const outlookcalendarAPIBaseURL = "https://graph.microsoft.com/v1.0"

type OutlookCalendarRoute struct {
	Method        string
	Path          string
	PathKeys      []string
	PathMap       map[string]string
	Query         []string
	QueryMap      map[string]string
	FixedQuery    map[string]string
	Body          []string
	BodyMap       map[string]string
	FixedBody     map[string]any
	BodyObject    string
	ExtraRequired []string
	OutputKey     string
	QueryJSON     []string
	QueryCSV      []string
	BodyCSV       []string
}

var outlookcalendarRequiredFields = map[string][]string{
	"outlook_calendar.accept_event":             []string{"eventId"},
	"outlook_calendar.cancel_event":             []string{"eventId"},
	"outlook_calendar.create_event":             []string{"event"},
	"outlook_calendar.decline_event":            []string{"eventId"},
	"outlook_calendar.delete_event":             []string{"eventId"},
	"outlook_calendar.find_meeting_times":       nil,
	"outlook_calendar.get_calendar":             []string{"calendarId"},
	"outlook_calendar.get_current_user":         nil,
	"outlook_calendar.get_event":                []string{"eventId"},
	"outlook_calendar.get_schedule":             []string{"schedules", "startTime", "endTime"},
	"outlook_calendar.list_calendar_view":       []string{"startDateTime", "endDateTime"},
	"outlook_calendar.list_calendars":           nil,
	"outlook_calendar.list_events":              nil,
	"outlook_calendar.tentatively_accept_event": []string{"eventId"},
	"outlook_calendar.update_event":             []string{"eventId", "event"},
}

var outlookcalendarRoutes = map[string]OutlookCalendarRoute{
	"outlook_calendar.accept_event": {
		Method: "POST",
		Path:   "/me/events/{eventId}/accept",
		PathMap: map[string]string{
			"{eventId}": "eventId",
		},
		Body: []string{"comment", "sendResponse", "proposedNewTime"},
	},
	"outlook_calendar.cancel_event": {
		Method: "POST",
		Path:   "/me/events/{eventId}/cancel",
		PathMap: map[string]string{
			"{eventId}": "eventId",
		},
		Body: []string{"comment"},
	},
	"outlook_calendar.create_event": {
		Method:     "POST",
		Path:       "/me/events",
		BodyObject: "event",
	},
	"outlook_calendar.decline_event": {
		Method: "POST",
		Path:   "/me/events/{eventId}/decline",
		PathMap: map[string]string{
			"{eventId}": "eventId",
		},
		Body: []string{"comment", "sendResponse", "proposedNewTime"},
	},
	"outlook_calendar.delete_event": {
		Method: "DELETE",
		Path:   "/me/events/{eventId}",
		PathMap: map[string]string{
			"{eventId}": "eventId",
		},
	},
	"outlook_calendar.find_meeting_times": {
		Method: "POST",
		Path:   "/me/findMeetingTimes",
		Body:   []string{"attendees", "locationConstraint", "timeConstraint", "meetingDuration", "maxCandidates", "isOrganizerOptional", "returnSuggestionReasons", "minimumAttendeePercentage"},
	},
	"outlook_calendar.get_calendar": {
		Method: "GET",
		Path:   "/me/calendars/{calendarId}",
		PathMap: map[string]string{
			"{calendarId}": "calendarId",
		},
		Query: []string{"$select"},
	},
	"outlook_calendar.get_current_user": {
		Method: "GET",
		Path:   "/me",
	},
	"outlook_calendar.get_event": {
		Method: "GET",
		Path:   "/me/events/{eventId}",
		PathMap: map[string]string{
			"{eventId}": "eventId",
		},
		Query: []string{"$select"},
	},
	"outlook_calendar.get_schedule": {
		Method: "POST",
		Path:   "/me/calendar/getSchedule",
		Body:   []string{"schedules", "startTime", "endTime", "availabilityViewInterval"},
	},
	"outlook_calendar.list_calendar_view": {
		Method: "GET",
		Path:   "/me/calendarView",
		Query:  []string{"startDateTime", "endDateTime", "$top", "$skip", "$select", "$filter", "$orderby", "delta", "deltaLink", "nextLink"},
	},
	"outlook_calendar.list_calendars": {
		Method: "GET",
		Path:   "/me/calendars",
		Query:  []string{"$top", "$skip", "$select"},
	},
	"outlook_calendar.list_events": {
		Method: "GET",
		Path:   "/me/events",
		Query:  []string{"$top", "$skip", "$filter", "$select", "$orderby", "$expand", "nextLink"},
	},
	"outlook_calendar.tentatively_accept_event": {
		Method: "POST",
		Path:   "/me/events/{eventId}/tentativelyAccept",
		PathMap: map[string]string{
			"{eventId}": "eventId",
		},
		Body: []string{"comment", "sendResponse", "proposedNewTime"},
	},
	"outlook_calendar.update_event": {
		Method: "PATCH",
		Path:   "/me/events/{eventId}",
		PathMap: map[string]string{
			"{eventId}": "eventId",
		},
		BodyObject: "event",
	},
}

type OutlookCalendarExecutor struct {
	client  *http.Client
	baseURL string
}

func NewOutlookCalendarExecutor() *OutlookCalendarExecutor {
	return &OutlookCalendarExecutor{client: http.DefaultClient, baseURL: outlookcalendarAPIBaseURL}
}

func (e *OutlookCalendarExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	route, ok := outlookcalendarRoutes[req.ActionID]
	if !ok {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	credential, err := providers.ReadOAuth2Credential(req.Credentials, "Outlook Calendar")
	if err != nil {
		return nil, err
	}
	secrets := credential.Secrets()
	tokenEndpoint := ""
	if credential.TokenURL != "" {
		tokenEndpoint = credential.TokenURL
	}
	token, err := providers.OAuth2AccessToken(ctx, e.client, "Outlook Calendar", providers.OAuth2TokenExchange{
		URL: tokenEndpoint,
	}, credential)
	if err != nil {
		return nil, err
	}

	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	for _, field := range outlookcalendarRequiredFields[req.ActionID] {
		if err := outlookcalendarRequireField(input, field); err != nil {
			return nil, err
		}
	}
	for _, field := range route.ExtraRequired {
		if err := outlookcalendarRequireField(input, field); err != nil {
			return nil, err
		}
	}

	path := route.Path

	for _, key := range route.PathKeys {
		value, err := outlookcalendarPathValue(input, key)
		if err != nil {
			return nil, err
		}
		path = strings.ReplaceAll(path, "{"+key+"}", value)
	}
	for segment, key := range route.PathMap {
		value, err := outlookcalendarPathValue(input, key)
		if err != nil {
			return nil, err
		}
		path = strings.ReplaceAll(path, "{"+segment+"}", value)
	}
	query := url.Values{}
	for key, value := range route.FixedQuery {
		query.Set(key, value)
	}
	for _, key := range route.Query {
		if value, ok := input[key]; ok && value != nil {
			query.Set(key, providers.ProviderStringValue(value))
		}
	}
	for key, field := range route.QueryMap {
		if value, ok := input[field]; ok && value != nil {
			query.Set(key, providers.ProviderStringValue(value))
		}
	}
	for _, key := range route.QueryJSON {
		if value, ok := input[key]; ok && value != nil {
			encoded, err := json.Marshal(value)
			if err != nil {
				return nil, contract.Errorf(contract.ErrInvalidInput, "%s must be JSON-serializable.", key)
			}
			query.Set(key, string(encoded))
		}
	}

	for _, key := range route.QueryCSV {
		if value, ok := input[key]; ok && value != nil {
			if items, ok := value.([]any); ok {
				parts := make([]string, 0, len(items))
				for _, item := range items {
					parts = append(parts, providers.ProviderStringValue(item))
				}
				query.Set(key, strings.Join(parts, ","))
			} else {
				query.Set(key, providers.ProviderStringValue(value))
			}
		}
	}
	target := strings.TrimRight(e.baseURL, "/") + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	method := route.Method
	if method == "" {
		method = http.MethodGet
	}
	headers := map[string]string{"accept": "application/json", "authorization": "Bearer " + token}

	body, err := outlookcalendarBuildBody(input, route)
	if err != nil {
		return nil, providers.ProviderRedactAll(err, secrets...)
	}

	if body != nil {
		headers["content-type"] = "application/json"
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: method, URL: target, Headers: headers, Body: body,
	})
	if err != nil {
		return nil, providers.ProviderRedactAll(err, secrets...)
	}
	payload, parseErr := providers.ProviderJSONValue(raw)
	if status < 200 || status >= 300 {
		return nil, providers.ProviderRedactAll(providers.ProviderUpstreamError(raw, status, "", "Outlook Calendar"), secrets...)
	}
	if parseErr != nil {
		if len(strings.TrimSpace(string(raw))) == 0 {
			return map[string]any{}, nil
		}
		return nil, providers.ProviderRedactAll(contract.Errorf(contract.ErrProviderRequest, "Outlook Calendar"+" returned invalid JSON."), secrets...)
	}
	if route.OutputKey != "" {
		record, ok := payload.(map[string]any)
		if !ok {
			return nil, providers.ProviderRedactAll(providers.ProviderStatusError(http.StatusBadGateway, "Outlook Calendar"+" returned invalid JSON."), secrets...)
		}
		payload = record[route.OutputKey]
	}

	return payload, nil
}

func outlookcalendarBuildBody(input map[string]any, route OutlookCalendarRoute) (any, error) {
	var payload map[string]any
	if route.BodyObject != "" {
		value, ok := input[route.BodyObject].(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrInvalidInput, "%s must be an object.", route.BodyObject)
		}
		payload = map[string]any{}
		for k, v := range value {
			payload[k] = v
		}
	} else {
		payload = map[string]any{}
	}
	for key, value := range route.FixedBody {
		payload[key] = value
	}
	for _, key := range route.Body {
		if value, ok := input[key]; ok && value != nil {
			payload[key] = value
		}
	}
	for key, field := range route.BodyMap {
		if value, ok := input[field]; ok && value != nil {
			payload[key] = value
		}
	}
	for _, key := range route.BodyCSV {
		if value, ok := payload[key].([]any); ok {
			parts := make([]string, 0, len(value))
			for _, item := range value {
				parts = append(parts, providers.ProviderStringValue(item))
			}
			payload[key] = strings.Join(parts, ",")
		}
	}
	if len(payload) == 0 {
		return nil, nil
	}
	return payload, nil
}

func outlookcalendarRequireField(input map[string]any, name string) error {
	value, ok := input[name]
	if !ok || value == nil {
		return contract.Errorf(contract.ErrInvalidInput, "%s is required.", name)
	}
	switch typed := value.(type) {
	case string:
		if strings.TrimSpace(typed) == "" {
			return contract.Errorf(contract.ErrInvalidInput, "%s is required.", name)
		}
	case []any:
		if len(typed) == 0 {
			return contract.Errorf(contract.ErrInvalidInput, "%s must not be empty.", name)
		}
	case map[string]any:
		if len(typed) == 0 {
			return contract.Errorf(contract.ErrInvalidInput, "%s must not be empty.", name)
		}
	}
	return nil
}

func outlookcalendarPathValue(input map[string]any, name string) (string, error) {
	if err := outlookcalendarRequireField(input, name); err != nil {
		return "", err
	}
	return strings.ReplaceAll(url.QueryEscape(providers.ProviderStringValue(input[name])), "+", "%20"), nil
}
