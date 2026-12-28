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

const googlecalendarAPIBaseURL = "https://www.googleapis.com/calendar/v3"

type GooglecalendarRoute struct {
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

var googlecalendarRequiredFields = map[string][]string{
	"googlecalendar.add_attendee":               []string{"eventId", "attendeeEmail"},
	"googlecalendar.add_calendar_to_list":       []string{"calendarId"},
	"googlecalendar.clear_calendar":             []string{"calendarId"},
	"googlecalendar.create_acl_rule":            []string{"calendarId", "rule"},
	"googlecalendar.create_calendar":            []string{"summary"},
	"googlecalendar.create_event":               []string{"calendarId", "event"},
	"googlecalendar.delete_acl_rule":            []string{"calendarId", "ruleId"},
	"googlecalendar.delete_calendar":            []string{"calendarId"},
	"googlecalendar.delete_event":               []string{"calendarId", "eventId"},
	"googlecalendar.find_event":                 []string{"query"},
	"googlecalendar.find_free_slots":            []string{"items", "timeMin", "timeMax"},
	"googlecalendar.free_busy_query":            []string{"items", "timeMin", "timeMax"},
	"googlecalendar.get_acl_rule":               []string{"calendarId", "ruleId"},
	"googlecalendar.get_calendar":               []string{"calendarId"},
	"googlecalendar.get_calendar_list_entry":    []string{"calendarId"},
	"googlecalendar.get_colors":                 nil,
	"googlecalendar.get_event":                  []string{"calendarId", "eventId"},
	"googlecalendar.get_setting":                []string{"settingId"},
	"googlecalendar.import_event":               []string{"calendarId", "event"},
	"googlecalendar.list_acl":                   []string{"calendarId"},
	"googlecalendar.list_calendars":             nil,
	"googlecalendar.list_event_instances":       []string{"calendarId", "eventId"},
	"googlecalendar.list_events":                []string{"calendarId"},
	"googlecalendar.list_events_all_calendars":  []string{"timeMin", "timeMax"},
	"googlecalendar.list_settings":              nil,
	"googlecalendar.move_event":                 []string{"calendarId", "eventId", "destinationCalendarId"},
	"googlecalendar.patch_acl_rule":             []string{"calendarId", "ruleId", "rule"},
	"googlecalendar.patch_calendar":             []string{"calendarId", "calendar"},
	"googlecalendar.patch_calendar_list_entry":  []string{"calendarId", "entry"},
	"googlecalendar.patch_event":                []string{"calendarId", "eventId", "event"},
	"googlecalendar.quick_add_event":            []string{"calendarId", "text"},
	"googlecalendar.remove_attendee":            []string{"eventId", "attendeeEmail"},
	"googlecalendar.remove_calendar_from_list":  []string{"calendarId"},
	"googlecalendar.sync_events":                []string{"calendarId"},
	"googlecalendar.update_acl_rule":            []string{"calendarId", "ruleId", "rule"},
	"googlecalendar.update_calendar":            []string{"calendarId", "calendar"},
	"googlecalendar.update_calendar_list_entry": []string{"calendarId", "entry"},
	"googlecalendar.update_event":               []string{"calendarId", "eventId", "event"},
}

var googlecalendarRoutes = map[string]GooglecalendarRoute{
	"googlecalendar.add_attendee": {
		Method: "PATCH",
		Path:   "/calendars/{calendarId}/events/{eventId}",
		PathMap: map[string]string{
			"{calendarId}": "calendarId",
			"{eventId}":    "eventId",
		},
		Body: []string{"attendeeEmail", "sendUpdates", "displayName", "optional"},
	},
	"googlecalendar.add_calendar_to_list": {
		Method: "POST",
		Path:   "/users/me/calendarList",
		Body:   []string{"calendarId"},
	},
	"googlecalendar.clear_calendar": {
		Method: "POST",
		Path:   "/calendars/{calendarId}/clear",
		PathMap: map[string]string{
			"{calendarId}": "calendarId",
		},
	},
	"googlecalendar.create_acl_rule": {
		Method: "POST",
		Path:   "/calendars/{calendarId}/acl",
		PathMap: map[string]string{
			"{calendarId}": "calendarId",
		},
		Body: []string{"rule"},
	},
	"googlecalendar.create_calendar": {
		Method: "POST",
		Path:   "/calendars",
		Body:   []string{"summary", "description", "location", "timeZone"},
	},
	"googlecalendar.create_event": {
		Method: "POST",
		Path:   "/calendars/{calendarId}/events",
		PathMap: map[string]string{
			"{calendarId}": "calendarId",
		},
		Body: []string{"event", "sendUpdates"},
	},
	"googlecalendar.delete_acl_rule": {
		Method: "DELETE",
		Path:   "/calendars/{calendarId}/acl/{ruleId}",
		PathMap: map[string]string{
			"{calendarId}": "calendarId",
			"{ruleId}":     "ruleId",
		},
	},
	"googlecalendar.delete_calendar": {
		Method: "DELETE",
		Path:   "/calendars/{calendarId}",
		PathMap: map[string]string{
			"{calendarId}": "calendarId",
		},
	},
	"googlecalendar.delete_event": {
		Method: "DELETE",
		Path:   "/calendars/{calendarId}/events/{eventId}",
		PathMap: map[string]string{
			"{calendarId}": "calendarId",
			"{eventId}":    "eventId",
		},
	},
	"googlecalendar.find_event": {
		Method: "GET",
		Path:   "/calendars/{calendarId}/events",
		PathMap: map[string]string{
			"{calendarId}": "calendarId",
		},
	},
	"googlecalendar.find_free_slots": {
		Method: "POST",
		Path:   "/freeBusy",
		Body:   []string{"items", "timeMin", "timeMax", "timeZone", "groupExpansionMax", "calendarExpansionMax"},
	},
	"googlecalendar.free_busy_query": {
		Method: "POST",
		Path:   "/freeBusy",
		Body:   []string{"items", "timeMin", "timeMax", "timeZone", "groupExpansionMax", "calendarExpansionMax"},
	},
	"googlecalendar.get_acl_rule": {
		Method: "GET",
		Path:   "/calendars/{calendarId}/acl/{ruleId}",
		PathMap: map[string]string{
			"{calendarId}": "calendarId",
			"{ruleId}":     "ruleId",
		},
	},
	"googlecalendar.get_calendar": {
		Method: "GET",
		Path:   "/calendars/{calendarId}",
		PathMap: map[string]string{
			"{calendarId}": "calendarId",
		},
	},
	"googlecalendar.get_calendar_list_entry": {
		Method: "GET",
		Path:   "/users/me/calendarList/{calendarId}",
		PathMap: map[string]string{
			"{calendarId}": "calendarId",
		},
	},
	"googlecalendar.get_colors": {
		Method: "GET",
		Path:   "/colors",
	},
	"googlecalendar.get_event": {
		Method: "GET",
		Path:   "/calendars/{calendarId}/events/{eventId}",
		PathMap: map[string]string{
			"{calendarId}": "calendarId",
			"{eventId}":    "eventId",
		},
	},
	"googlecalendar.get_setting": {
		Method: "GET",
		Path:   "/users/me/settings/{settingId}",
		PathMap: map[string]string{
			"{settingId}": "settingId",
		},
	},
	"googlecalendar.import_event": {
		Method: "POST",
		Path:   "/calendars/{calendarId}/events/import",
		PathMap: map[string]string{
			"{calendarId}": "calendarId",
		},
		Body: []string{"event"},
	},
	"googlecalendar.list_acl": {
		Method: "GET",
		Path:   "/calendars/{calendarId}/acl",
		PathMap: map[string]string{
			"{calendarId}": "calendarId",
		},
	},
	"googlecalendar.list_calendars": {
		Method: "GET",
		Path:   "/users/me/calendarList",
	},
	"googlecalendar.list_event_instances": {
		Method: "GET",
		Path:   "/calendars/{calendarId}/events/{eventId}/instances",
		PathMap: map[string]string{
			"{calendarId}": "calendarId",
			"{eventId}":    "eventId",
		},
	},
	"googlecalendar.list_events": {
		Method: "GET",
		Path:   "/calendars/{calendarId}/events",
		PathMap: map[string]string{
			"{calendarId}": "calendarId",
		},
	},
	"googlecalendar.list_events_all_calendars": {
		Method: "GET",
		Path:   "/calendars/{calendarId}/events",
		PathMap: map[string]string{
			"{calendarId}": "calendarId",
		},
	},
	"googlecalendar.list_settings": {
		Method: "GET",
		Path:   "/users/me/settings",
	},
	"googlecalendar.move_event": {
		Method: "POST",
		Path:   "/calendars/{calendarId}/events/{eventId}/move",
		PathMap: map[string]string{
			"{calendarId}": "calendarId",
			"{eventId}":    "eventId",
		},
		Body: []string{"destinationCalendarId", "sendUpdates"},
	},
	"googlecalendar.patch_acl_rule": {
		Method: "PATCH",
		Path:   "/calendars/{calendarId}/acl/{ruleId}",
		PathMap: map[string]string{
			"{calendarId}": "calendarId",
			"{ruleId}":     "ruleId",
		},
		Body: []string{"rule"},
	},
	"googlecalendar.patch_calendar": {
		Method: "PATCH",
		Path:   "/calendars/{calendarId}",
		PathMap: map[string]string{
			"{calendarId}": "calendarId",
		},
		Body: []string{"calendar"},
	},
	"googlecalendar.patch_calendar_list_entry": {
		Method: "PATCH",
		Path:   "/users/me/calendarList/{calendarId}",
		PathMap: map[string]string{
			"{calendarId}": "calendarId",
		},
		Body: []string{"entry"},
	},
	"googlecalendar.patch_event": {
		Method: "PATCH",
		Path:   "/calendars/{calendarId}/events/{eventId}",
		PathMap: map[string]string{
			"{calendarId}": "calendarId",
			"{eventId}":    "eventId",
		},
		Body: []string{"event", "sendUpdates"},
	},
	"googlecalendar.quick_add_event": {
		Method: "POST",
		Path:   "/calendars/{calendarId}/events/quickAdd",
		PathMap: map[string]string{
			"{calendarId}": "calendarId",
		},
		Body: []string{"text", "sendUpdates"},
	},
	"googlecalendar.remove_attendee": {
		Method: "PATCH",
		Path:   "/calendars/{calendarId}/events/{eventId}",
		PathMap: map[string]string{
			"{calendarId}": "calendarId",
			"{eventId}":    "eventId",
		},
		Body: []string{"attendeeEmail", "sendUpdates"},
	},
	"googlecalendar.remove_calendar_from_list": {
		Method: "DELETE",
		Path:   "/users/me/calendarList/{calendarId}",
		PathMap: map[string]string{
			"{calendarId}": "calendarId",
		},
	},
	"googlecalendar.sync_events": {
		Method: "GET",
		Path:   "/calendars/{calendarId}/events",
		PathMap: map[string]string{
			"{calendarId}": "calendarId",
		},
	},
	"googlecalendar.update_acl_rule": {
		Method: "PUT",
		Path:   "/calendars/{calendarId}/acl/{ruleId}",
		PathMap: map[string]string{
			"{calendarId}": "calendarId",
			"{ruleId}":     "ruleId",
		},
		Body: []string{"rule"},
	},
	"googlecalendar.update_calendar": {
		Method: "PUT",
		Path:   "/calendars/{calendarId}",
		PathMap: map[string]string{
			"{calendarId}": "calendarId",
		},
		Body: []string{"calendar"},
	},
	"googlecalendar.update_calendar_list_entry": {
		Method: "PUT",
		Path:   "/users/me/calendarList/{calendarId}",
		PathMap: map[string]string{
			"{calendarId}": "calendarId",
		},
		Body: []string{"entry"},
	},
	"googlecalendar.update_event": {
		Method: "PUT",
		Path:   "/calendars/{calendarId}/events/{eventId}",
		PathMap: map[string]string{
			"{calendarId}": "calendarId",
			"{eventId}":    "eventId",
		},
		Body: []string{"event", "sendUpdates"},
	},
}

type GooglecalendarExecutor struct {
	client  *http.Client
	baseURL string
}

func NewGooglecalendarExecutor() *GooglecalendarExecutor {
	return &GooglecalendarExecutor{client: http.DefaultClient, baseURL: googlecalendarAPIBaseURL}
}

func (e *GooglecalendarExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	route, ok := googlecalendarRoutes[req.ActionID]
	if !ok {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	credential, err := providers.ReadOAuth2Credential(req.Credentials, "Google Calendar")
	if err != nil {
		return nil, err
	}
	secrets := credential.Secrets()
	tokenEndpoint := ""
	if credential.TokenURL != "" {
		tokenEndpoint = credential.TokenURL
	}
	token, err := providers.OAuth2AccessToken(ctx, e.client, "Google Calendar", providers.OAuth2TokenExchange{
		URL: tokenEndpoint,
	}, credential)
	if err != nil {
		return nil, err
	}

	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	for _, field := range googlecalendarRequiredFields[req.ActionID] {
		if err := googlecalendarRequireField(input, field); err != nil {
			return nil, err
		}
	}
	for _, field := range route.ExtraRequired {
		if err := googlecalendarRequireField(input, field); err != nil {
			return nil, err
		}
	}

	path := route.Path
	if strings.Contains(path, "{calendarId}") {
		if _, ok := input["calendarId"]; !ok {
			path = strings.Replace(path, "{calendarId}", "primary", 1)
		}
	}

	for _, key := range route.PathKeys {
		value, err := googlecalendarPathValue(input, key)
		if err != nil {
			return nil, err
		}
		path = strings.ReplaceAll(path, "{"+key+"}", value)
	}
	for segment, key := range route.PathMap {
		value, err := googlecalendarPathValue(input, key)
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

	body, err := googlecalendarBuildBody(input, route)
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
		return nil, providers.ProviderRedactAll(providers.ProviderUpstreamError(raw, status, "", "Google Calendar"), secrets...)
	}
	if parseErr != nil {
		if len(strings.TrimSpace(string(raw))) == 0 {
			return map[string]any{}, nil
		}
		return nil, providers.ProviderRedactAll(contract.Errorf(contract.ErrProviderRequest, "Google Calendar"+" returned invalid JSON."), secrets...)
	}
	if route.OutputKey != "" {
		record, ok := payload.(map[string]any)
		if !ok {
			return nil, providers.ProviderRedactAll(providers.ProviderStatusError(http.StatusBadGateway, "Google Calendar"+" returned invalid JSON."), secrets...)
		}
		payload = record[route.OutputKey]
	}

	return payload, nil
}

func googlecalendarBuildBody(input map[string]any, route GooglecalendarRoute) (any, error) {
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

func googlecalendarRequireField(input map[string]any, name string) error {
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

func googlecalendarPathValue(input map[string]any, name string) (string, error) {
	if err := googlecalendarRequireField(input, name); err != nil {
		return "", err
	}
	return strings.ReplaceAll(url.QueryEscape(providers.ProviderStringValue(input[name])), "+", "%20"), nil
}
