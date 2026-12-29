package comms

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const zoomAPIBaseURL = "https://api.zoom.us/v2"

type ZoomRoute struct {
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

var zoomRequiredFields = map[string][]string{
	"zoom.create_meeting": nil,
	"zoom.get_user":       nil,
	"zoom.list_meetings":  []string{"userId"},
	"zoom.update_meeting": []string{"meetingId"},
}

var zoomRoutes = map[string]ZoomRoute{
	"zoom.create_meeting": {
		Method: "POST",
		Path:   "/users/{userId}/meetings",
		PathMap: map[string]string{
			"{userId}": "userId",
		},
	},
	"zoom.get_user": {
		Method: "GET",
		Path:   "/users/{userId}",
		PathMap: map[string]string{
			"{userId}": "userId",
		},
	},
	"zoom.list_meetings": {
		Method: "GET",
		Path:   "/users/{userId}/meetings",
		PathMap: map[string]string{
			"{userId}": "userId",
		},
		QueryMap: map[string]string{
			"from":            "from",
			"next_page_token": "nextPageToken",
			"page_size":       "pageSize",
			"timezone":        "timezone",
			"to":              "to",
			"type":            "type",
		},
	},
	"zoom.update_meeting": {
		Method: "PATCH",
		Path:   "/meetings/{meetingId}",
		PathMap: map[string]string{
			"{meetingId}": "meetingId",
		},
		ExtraRequired: []string{"meetingId"},
	},
}

type ZoomExecutor struct {
	client   *http.Client
	baseURL  string
	tokenURL string
}

func NewZoomExecutor() *ZoomExecutor {
	return &ZoomExecutor{client: http.DefaultClient, baseURL: zoomAPIBaseURL, tokenURL: "https://zoom.us/oauth/token"}
}

func (e *ZoomExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	route, ok := zoomRoutes[req.ActionID]
	if !ok {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	credential, err := providers.ReadOAuth2Credential(req.Credentials, "Zoom")
	if err != nil {
		return nil, err
	}
	secrets := credential.Secrets()
	tokenEndpoint := "https://zoom.us/oauth/token"
	if credential.TokenURL != "" {
		tokenEndpoint = credential.TokenURL
	}
	token, err := providers.OAuth2AccessToken(ctx, e.client, "Zoom", providers.OAuth2TokenExchange{
		URL:        tokenEndpoint,
		AuthMethod: "basic",
		GrantType:  "client_credentials",
	}, credential)
	if err != nil {
		return nil, err
	}

	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	for _, field := range zoomRequiredFields[req.ActionID] {
		if err := zoomRequireField(input, field); err != nil {
			return nil, err
		}
	}
	for _, field := range route.ExtraRequired {
		if err := zoomRequireField(input, field); err != nil {
			return nil, err
		}
	}

	path := route.Path
	if strings.TrimSpace(providers.ProviderOptionalString(input, "userId")) == "" {
		copied := make(map[string]any, len(input)+1)
		for k, v := range input {
			copied[k] = v
		}
		copied["userId"] = "me"
		input = copied
	}

	for _, key := range route.PathKeys {
		value, err := zoomPathValue(input, key)
		if err != nil {
			return nil, err
		}
		path = strings.ReplaceAll(path, "{"+key+"}", value)
	}
	for segment, key := range route.PathMap {
		value, err := zoomPathValue(input, key)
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

	body, err := zoomBuildMeetingBody(input, req.ActionID == "zoom.update_meeting")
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
		return nil, providers.ProviderRedactAll(providers.ProviderUpstreamError(raw, status, "", "Zoom"), secrets...)
	}
	if parseErr != nil {
		if len(strings.TrimSpace(string(raw))) == 0 {
			return map[string]any{}, nil
		}
		return nil, providers.ProviderRedactAll(contract.Errorf(contract.ErrProviderRequest, "Zoom"+" returned invalid JSON."), secrets...)
	}
	if route.OutputKey != "" {
		record, ok := payload.(map[string]any)
		if !ok {
			return nil, providers.ProviderRedactAll(providers.ProviderStatusError(http.StatusBadGateway, "Zoom"+" returned invalid JSON."), secrets...)
		}
		payload = record[route.OutputKey]
	}

	return payload, nil
}

func zoomBuildBody(input map[string]any, route ZoomRoute) (any, error) {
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

func zoomRequireField(input map[string]any, name string) error {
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

func zoomPathValue(input map[string]any, name string) (string, error) {
	if err := zoomRequireField(input, name); err != nil {
		return "", err
	}
	return strings.ReplaceAll(url.QueryEscape(providers.ProviderStringValue(input[name])), "+", "%20"), nil
}

func zoomBuildMeetingBody(input map[string]any, requireField bool) (any, error) {
	payload := map[string]any{}
	for key, field := range map[string]string{
		"topic": "topic", "type": "type", "start_time": "startTime", "duration": "duration",
		"timezone": "timezone", "agenda": "agenda", "password": "password", "schedule_for": "scheduleFor",
	} {
		if value, ok := input[field]; ok && value != nil {
			payload[key] = value
		}
	}
	if settings, ok := input["settings"].(map[string]any); ok {
		nested := map[string]any{}
		for key, field := range map[string]string{
			"host_video": "hostVideo", "participant_video": "participantVideo",
			"join_before_host": "joinBeforeHost", "waiting_room": "waitingRoom",
			"mute_upon_entry": "muteUponEntry", "auto_recording": "autoRecording",
			"audio": "audio", "approval_type": "approvalType",
			"registration_type": "registrationType", "enforce_login": "enforceLogin",
		} {
			if value, ok := settings[field]; ok && value != nil {
				nested[key] = value
			}
		}
		if len(nested) > 0 {
			payload["settings"] = nested
		}
	}
	if recurrence, ok := input["recurrence"].(map[string]any); ok {
		nested := map[string]any{}
		for key, field := range map[string]string{
			"type": "type", "repeat_interval": "repeatInterval", "weekly_days": "weeklyDays",
			"monthly_day": "monthlyDay", "end_times": "endTimes", "end_date_time": "endDateTime",
		} {
			if value, ok := recurrence[field]; ok && value != nil {
				nested[key] = value
			}
		}
		if len(nested) > 0 {
			payload["recurrence"] = nested
		}
	}
	if requireField && len(payload) == 0 {
		return nil, contract.Errorf(contract.ErrInvalidInput, "at least one meeting field is required.")
	}
	if len(payload) == 0 {
		return nil, nil
	}
	return payload, nil
}
