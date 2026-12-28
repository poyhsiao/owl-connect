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

const googlemeetAPIBaseURL = "https://meet.googleapis.com/v2"

type GooglemeetRoute struct {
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

var googlemeetRequiredFields = map[string][]string{
	"googlemeet.create_space":              nil,
	"googlemeet.end_active_conference":     []string{"name"},
	"googlemeet.get_conference_record":     []string{"name"},
	"googlemeet.get_participant":           []string{"name"},
	"googlemeet.get_participant_session":   []string{"name"},
	"googlemeet.get_recording":             []string{"name"},
	"googlemeet.get_smart_note":            []string{"name"},
	"googlemeet.get_space":                 []string{"name"},
	"googlemeet.get_transcript":            []string{"name"},
	"googlemeet.get_transcript_entry":      []string{"name"},
	"googlemeet.list_conference_records":   nil,
	"googlemeet.list_participant_sessions": []string{"parent"},
	"googlemeet.list_participants":         []string{"parent"},
	"googlemeet.list_recordings":           []string{"parent"},
	"googlemeet.list_smart_notes":          []string{"parent"},
	"googlemeet.list_transcript_entries":   []string{"parent"},
	"googlemeet.list_transcripts":          []string{"parent"},
	"googlemeet.update_space":              []string{"name", "space"},
}

var googlemeetRoutes = map[string]GooglemeetRoute{
	"googlemeet.create_space": {
		Method: "POST",
		Path:   "/spaces",
		Body:   []string{"space"},
	},
	"googlemeet.end_active_conference": {
		Method: "POST",
		Path:   "/{name}:endActiveConference",
		PathMap: map[string]string{
			"{name}": "name",
		},
	},
	"googlemeet.get_conference_record": {
		Method: "GET",
		Path:   "/{name}",
		PathMap: map[string]string{
			"{name}": "name",
		},
	},
	"googlemeet.get_participant": {
		Method: "GET",
		Path:   "/{name}",
		PathMap: map[string]string{
			"{name}": "name",
		},
	},
	"googlemeet.get_participant_session": {
		Method: "GET",
		Path:   "/{name}",
		PathMap: map[string]string{
			"{name}": "name",
		},
	},
	"googlemeet.get_recording": {
		Method: "GET",
		Path:   "/{name}",
		PathMap: map[string]string{
			"{name}": "name",
		},
	},
	"googlemeet.get_smart_note": {
		Method: "GET",
		Path:   "/{name}",
		PathMap: map[string]string{
			"{name}": "name",
		},
	},
	"googlemeet.get_space": {
		Method: "GET",
		Path:   "/{name}",
		PathMap: map[string]string{
			"{name}": "name",
		},
	},
	"googlemeet.get_transcript": {
		Method: "GET",
		Path:   "/{name}",
		PathMap: map[string]string{
			"{name}": "name",
		},
	},
	"googlemeet.get_transcript_entry": {
		Method: "GET",
		Path:   "/{name}",
		PathMap: map[string]string{
			"{name}": "name",
		},
	},
	"googlemeet.list_conference_records": {
		Method: "GET",
		Path:   "/conferenceRecords",
	},
	"googlemeet.list_participant_sessions": {
		Method: "GET",
		Path:   "/{parent}/participantSessions",
		PathMap: map[string]string{
			"{parent}": "parent",
		},
	},
	"googlemeet.list_participants": {
		Method: "GET",
		Path:   "/{parent}/participants",
		PathMap: map[string]string{
			"{parent}": "parent",
		},
	},
	"googlemeet.list_recordings": {
		Method: "GET",
		Path:   "/{parent}/recordings",
		PathMap: map[string]string{
			"{parent}": "parent",
		},
	},
	"googlemeet.list_smart_notes": {
		Method: "GET",
		Path:   "/{parent}/smartNotes",
		PathMap: map[string]string{
			"{parent}": "parent",
		},
	},
	"googlemeet.list_transcript_entries": {
		Method: "GET",
		Path:   "/{parent}/transcriptEntries",
		PathMap: map[string]string{
			"{parent}": "parent",
		},
	},
	"googlemeet.list_transcripts": {
		Method: "GET",
		Path:   "/{parent}/transcripts",
		PathMap: map[string]string{
			"{parent}": "parent",
		},
	},
	"googlemeet.update_space": {
		Method: "PATCH",
		Path:   "/{name}",
		PathMap: map[string]string{
			"{name}": "name",
		},
		Body: []string{"space", "updateMask"},
	},
}

type GooglemeetExecutor struct {
	client  *http.Client
	baseURL string
}

func NewGooglemeetExecutor() *GooglemeetExecutor {
	return &GooglemeetExecutor{client: http.DefaultClient, baseURL: googlemeetAPIBaseURL}
}

func (e *GooglemeetExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	route, ok := googlemeetRoutes[req.ActionID]
	if !ok {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	credential, err := providers.ReadOAuth2Credential(req.Credentials, "Google Meet")
	if err != nil {
		return nil, err
	}
	secrets := credential.Secrets()
	tokenEndpoint := ""
	if credential.TokenURL != "" {
		tokenEndpoint = credential.TokenURL
	}
	token, err := providers.OAuth2AccessToken(ctx, e.client, "Google Meet", providers.OAuth2TokenExchange{
		URL: tokenEndpoint,
	}, credential)
	if err != nil {
		return nil, err
	}

	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	for _, field := range googlemeetRequiredFields[req.ActionID] {
		if err := googlemeetRequireField(input, field); err != nil {
			return nil, err
		}
	}
	for _, field := range route.ExtraRequired {
		if err := googlemeetRequireField(input, field); err != nil {
			return nil, err
		}
	}

	path := route.Path
	path = strings.ReplaceAll(path, "%2F", "/")

	for _, key := range route.PathKeys {
		value, err := googlemeetPathValue(input, key)
		if err != nil {
			return nil, err
		}
		path = strings.ReplaceAll(path, "{"+key+"}", value)
	}
	for segment, key := range route.PathMap {
		value, err := googlemeetPathValue(input, key)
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

	body, err := googlemeetBuildBody(input, route)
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
		return nil, providers.ProviderRedactAll(providers.ProviderUpstreamError(raw, status, "", "Google Meet"), secrets...)
	}
	if parseErr != nil {
		if len(strings.TrimSpace(string(raw))) == 0 {
			return map[string]any{}, nil
		}
		return nil, providers.ProviderRedactAll(contract.Errorf(contract.ErrProviderRequest, "Google Meet"+" returned invalid JSON."), secrets...)
	}
	if route.OutputKey != "" {
		record, ok := payload.(map[string]any)
		if !ok {
			return nil, providers.ProviderRedactAll(providers.ProviderStatusError(http.StatusBadGateway, "Google Meet"+" returned invalid JSON."), secrets...)
		}
		payload = record[route.OutputKey]
	}

	return payload, nil
}

func googlemeetBuildBody(input map[string]any, route GooglemeetRoute) (any, error) {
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

func googlemeetRequireField(input map[string]any, name string) error {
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

func googlemeetPathValue(input map[string]any, name string) (string, error) {
	if err := googlemeetRequireField(input, name); err != nil {
		return "", err
	}
	return strings.ReplaceAll(url.QueryEscape(providers.ProviderStringValue(input[name])), "+", "%20"), nil
}
