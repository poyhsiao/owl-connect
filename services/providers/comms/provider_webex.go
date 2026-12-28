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

const webexAPIBaseURL = "https://webexapis.com/v1"

type WebexRoute struct {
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

var webexRequiredFields = map[string][]string{
	"webex.create_meeting":              []string{"title", "start", "end"},
	"webex.create_membership":           []string{"roomId"},
	"webex.create_message":              nil,
	"webex.create_room":                 []string{"title"},
	"webex.create_team":                 []string{"name"},
	"webex.create_team_membership":      []string{"teamId"},
	"webex.delete_meeting":              []string{"meetingId"},
	"webex.delete_membership":           []string{"membershipId"},
	"webex.delete_message":              []string{"messageId"},
	"webex.delete_room":                 []string{"roomId"},
	"webex.delete_team":                 []string{"teamId"},
	"webex.delete_team_membership":      []string{"membershipId"},
	"webex.download_meeting_transcript": []string{"transcriptId"},
	"webex.get_meeting":                 []string{"meetingId"},
	"webex.get_meeting_participant":     []string{"participantId"},
	"webex.get_meeting_summary":         []string{"meetingId"},
	"webex.get_membership":              []string{"membershipId"},
	"webex.get_message":                 []string{"messageId"},
	"webex.get_person":                  []string{"personId"},
	"webex.get_recording":               []string{"recordingId"},
	"webex.get_room":                    []string{"roomId"},
	"webex.get_team":                    []string{"teamId"},
	"webex.get_team_membership":         []string{"membershipId"},
	"webex.list_direct_messages":        nil,
	"webex.list_meeting_participants":   []string{"meetingId"},
	"webex.list_meeting_transcripts":    nil,
	"webex.list_meetings":               nil,
	"webex.list_memberships":            nil,
	"webex.list_messages":               []string{"roomId"},
	"webex.list_people":                 nil,
	"webex.list_recordings":             nil,
	"webex.list_rooms":                  nil,
	"webex.list_team_memberships":       []string{"teamId"},
	"webex.list_teams":                  nil,
	"webex.update_meeting":              []string{"meetingId"},
	"webex.update_membership":           []string{"membershipId", "isModerator", "isRoomHidden"},
	"webex.update_message":              []string{"messageId", "roomId"},
	"webex.update_room":                 []string{"roomId", "title"},
	"webex.update_team":                 []string{"teamId", "name"},
	"webex.update_team_membership":      []string{"membershipId", "isModerator"},
}

var webexRoutes = map[string]WebexRoute{
	"webex.create_meeting": {
		Method: "POST",
		Path:   "/meetings",
		Body:   []string{"title", "agenda", "password", "start", "end", "timezone", "recurrence", "enabledAutoRecordMeeting", "enabledJoinBeforeHost", "joinBeforeHostMinutes", "sendEmail", "integrationTags", "invitees", "siteUrl"},
	},
	"webex.create_membership": {
		Method: "POST",
		Path:   "/memberships",
		Body:   []string{"roomId", "personId", "personEmail", "isModerator"},
	},
	"webex.create_message": {
		Method: "POST",
		Path:   "/messages",
		Body:   []string{"roomId", "parentId", "toPersonId", "toPersonEmail", "text", "markdown", "files", "attachments"},
	},
	"webex.create_room": {
		Method: "POST",
		Path:   "/rooms",
		Body:   []string{"title", "teamId", "classificationId", "isLocked", "isPublic", "description", "isAnnouncementOnly"},
	},
	"webex.create_team": {
		Method: "POST",
		Path:   "/teams",
		Body:   []string{"name", "description"},
	},
	"webex.create_team_membership": {
		Method: "POST",
		Path:   "/team/memberships",
		Body:   []string{"teamId", "personId", "personEmail", "isModerator"},
	},
	"webex.delete_meeting": {
		Method: "DELETE",
		Path:   "/meetings/{meetingId}",
		PathMap: map[string]string{
			"{meetingId}": "meetingId",
		},
		Query:         []string{"sendEmail"},
		ExtraRequired: []string{"meetingId"},
	},
	"webex.delete_membership": {
		Method: "DELETE",
		Path:   "/memberships/{membershipId}",
		PathMap: map[string]string{
			"{membershipId}": "membershipId",
		},
		ExtraRequired: []string{"membershipId"},
	},
	"webex.delete_message": {
		Method: "DELETE",
		Path:   "/messages/{messageId}",
		PathMap: map[string]string{
			"{messageId}": "messageId",
		},
		ExtraRequired: []string{"messageId"},
	},
	"webex.delete_room": {
		Method: "DELETE",
		Path:   "/rooms/{roomId}",
		PathMap: map[string]string{
			"{roomId}": "roomId",
		},
		ExtraRequired: []string{"roomId"},
	},
	"webex.delete_team": {
		Method: "DELETE",
		Path:   "/teams/{teamId}",
		PathMap: map[string]string{
			"{teamId}": "teamId",
		},
		ExtraRequired: []string{"teamId"},
	},
	"webex.delete_team_membership": {
		Method: "DELETE",
		Path:   "/team/memberships/{membershipId}",
		PathMap: map[string]string{
			"{membershipId}": "membershipId",
		},
		ExtraRequired: []string{"membershipId"},
	},
	"webex.download_meeting_transcript": {
		Method: "GET",
		Path:   "/meetingTranscripts/{transcriptId}/download",
		PathMap: map[string]string{
			"{transcriptId}": "transcriptId",
		},
		Query:         []string{"format"},
		ExtraRequired: []string{"transcriptId"},
	},
	"webex.get_meeting": {
		Method: "GET",
		Path:   "/meetings/{meetingId}",
		PathMap: map[string]string{
			"{meetingId}": "meetingId",
		},
		Query:         []string{"current"},
		ExtraRequired: []string{"meetingId"},
	},
	"webex.get_meeting_participant": {
		Method: "GET",
		Path:   "/meetingParticipants/{participantId}",
		PathMap: map[string]string{
			"{participantId}": "participantId",
		},
		ExtraRequired: []string{"participantId"},
	},
	"webex.get_meeting_summary": {
		Method: "GET",
		Path:   "/meetingSummaries",
		Query:  []string{"meetingId"},
	},
	"webex.get_membership": {
		Method: "GET",
		Path:   "/memberships/{membershipId}",
		PathMap: map[string]string{
			"{membershipId}": "membershipId",
		},
		ExtraRequired: []string{"membershipId"},
	},
	"webex.get_message": {
		Method: "GET",
		Path:   "/messages/{messageId}",
		PathMap: map[string]string{
			"{messageId}": "messageId",
		},
		ExtraRequired: []string{"messageId"},
	},
	"webex.get_person": {
		Method: "GET",
		Path:   "/people/{personId}",
		PathMap: map[string]string{
			"{personId}": "personId",
		},
		Query:         []string{"callingData"},
		ExtraRequired: []string{"personId"},
	},
	"webex.get_recording": {
		Method: "GET",
		Path:   "/recordings/{recordingId}",
		PathMap: map[string]string{
			"{recordingId}": "recordingId",
		},
		ExtraRequired: []string{"recordingId"},
	},
	"webex.get_room": {
		Method: "GET",
		Path:   "/rooms/{roomId}",
		PathMap: map[string]string{
			"{roomId}": "roomId",
		},
		ExtraRequired: []string{"roomId"},
	},
	"webex.get_team": {
		Method: "GET",
		Path:   "/teams/{teamId}",
		PathMap: map[string]string{
			"{teamId}": "teamId",
		},
		ExtraRequired: []string{"teamId"},
	},
	"webex.get_team_membership": {
		Method: "GET",
		Path:   "/team/memberships/{membershipId}",
		PathMap: map[string]string{
			"{membershipId}": "membershipId",
		},
		ExtraRequired: []string{"membershipId"},
	},
	"webex.list_direct_messages": {
		Method: "GET",
		Path:   "/messages/direct",
		Query:  []string{"parentId", "personId", "personEmail"},
	},
	"webex.list_meeting_participants": {
		Method: "GET",
		Path:   "/meetingParticipants",
		Query:  []string{"meetingId", "breakoutSessionId", "meetingStartTimeFrom", "meetingStartTimeTo", "joinTimeFrom", "joinTimeTo", "max"},
	},
	"webex.list_meeting_transcripts": {
		Method: "GET",
		Path:   "/meetingTranscripts",
		Query:  []string{"from", "to", "meetingId", "siteUrl", "max"},
	},
	"webex.list_meetings": {
		Method: "GET",
		Path:   "/meetings",
		Query:  []string{"meetingNumber", "webLink", "meetingSeriesId", "from", "to", "meetingType", "state", "scheduledType", "current", "siteUrl", "integrationTag", "max"},
	},
	"webex.list_memberships": {
		Method: "GET",
		Path:   "/memberships",
		Query:  []string{"roomId", "personId", "personEmail", "max"},
	},
	"webex.list_messages": {
		Method: "GET",
		Path:   "/messages",
		Query:  []string{"roomId", "parentId", "mentionedPeople", "before", "beforeMessage", "max"},
	},
	"webex.list_people": {
		Method:   "GET",
		Path:     "/people",
		Query:    []string{"email", "displayName", "id", "roles", "callingData", "locationId", "max", "excludeStatus"},
		QueryCSV: []string{"id", "roles"},
	},
	"webex.list_recordings": {
		Method: "GET",
		Path:   "/recordings",
		Query:  []string{"from", "to", "meetingId", "siteUrl", "integrationTag", "topic", "format", "status", "max"},
	},
	"webex.list_rooms": {
		Method: "GET",
		Path:   "/rooms",
		Query:  []string{"teamId", "type", "orgPublicSpaces", "from", "to", "sortBy", "max"},
	},
	"webex.list_team_memberships": {
		Method: "GET",
		Path:   "/team/memberships",
		Query:  []string{"teamId", "max"},
	},
	"webex.list_teams": {
		Method: "GET",
		Path:   "/teams",
		Query:  []string{"max"},
	},
	"webex.update_meeting": {
		Method: "PATCH",
		Path:   "/meetings/{meetingId}",
		PathMap: map[string]string{
			"{meetingId}": "meetingId",
		},
		Body:          []string{"title", "agenda", "password", "start", "end", "timezone", "recurrence", "enabledAutoRecordMeeting", "enabledJoinBeforeHost", "joinBeforeHostMinutes", "sendEmail", "integrationTags"},
		ExtraRequired: []string{"meetingId"},
	},
	"webex.update_membership": {
		Method: "PUT",
		Path:   "/memberships/{membershipId}",
		PathMap: map[string]string{
			"{membershipId}": "membershipId",
		},
		Body:          []string{"isModerator", "isRoomHidden"},
		ExtraRequired: []string{"membershipId"},
	},
	"webex.update_message": {
		Method: "PUT",
		Path:   "/messages/{messageId}",
		PathMap: map[string]string{
			"{messageId}": "messageId",
		},
		Body:          []string{"roomId", "text", "markdown"},
		ExtraRequired: []string{"messageId"},
	},
	"webex.update_room": {
		Method: "PUT",
		Path:   "/rooms/{roomId}",
		PathMap: map[string]string{
			"{roomId}": "roomId",
		},
		Body:          []string{"title", "classificationId", "teamId", "isLocked", "isPublic", "description", "isAnnouncementOnly", "isReadOnly"},
		ExtraRequired: []string{"roomId"},
	},
	"webex.update_team": {
		Method: "PUT",
		Path:   "/teams/{teamId}",
		PathMap: map[string]string{
			"{teamId}": "teamId",
		},
		Body:          []string{"name", "description"},
		ExtraRequired: []string{"teamId"},
	},
	"webex.update_team_membership": {
		Method: "PUT",
		Path:   "/team/memberships/{membershipId}",
		PathMap: map[string]string{
			"{membershipId}": "membershipId",
		},
		Body:          []string{"isModerator"},
		ExtraRequired: []string{"membershipId"},
	},
}

type WebexExecutor struct {
	client   *http.Client
	baseURL  string
	tokenURL string
}

func NewWebexExecutor() *WebexExecutor {
	return &WebexExecutor{client: http.DefaultClient, baseURL: webexAPIBaseURL, tokenURL: "https://webexapis.com/v1/access_token"}
}

func (e *WebexExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	route, ok := webexRoutes[req.ActionID]
	if !ok {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	credential, err := providers.ReadOAuth2Credential(req.Credentials, "Webex")
	if err != nil {
		return nil, err
	}
	secrets := credential.Secrets()
	tokenEndpoint := "https://webexapis.com/v1/access_token"
	if credential.TokenURL != "" {
		tokenEndpoint = credential.TokenURL
	}
	token, err := providers.OAuth2AccessToken(ctx, e.client, "Webex", providers.OAuth2TokenExchange{
		URL:        tokenEndpoint,
		AuthMethod: "form",
		GrantType:  "client_credentials",
	}, credential)
	if err != nil {
		return nil, err
	}

	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	for _, field := range webexRequiredFields[req.ActionID] {
		if err := webexRequireField(input, field); err != nil {
			return nil, err
		}
	}
	for _, field := range route.ExtraRequired {
		if err := webexRequireField(input, field); err != nil {
			return nil, err
		}
	}

	path := route.Path

	for _, key := range route.PathKeys {
		value, err := webexPathValue(input, key)
		if err != nil {
			return nil, err
		}
		path = strings.ReplaceAll(path, "{"+key+"}", value)
	}
	for segment, key := range route.PathMap {
		value, err := webexPathValue(input, key)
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

	body, err := webexBuildBody(input, route)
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
		return nil, providers.ProviderRedactAll(providers.ProviderUpstreamError(raw, status, "", "Webex"), secrets...)
	}
	if parseErr != nil {
		if len(strings.TrimSpace(string(raw))) == 0 {
			return map[string]any{}, nil
		}
		return nil, providers.ProviderRedactAll(contract.Errorf(contract.ErrProviderRequest, "Webex"+" returned invalid JSON."), secrets...)
	}
	if route.OutputKey != "" {
		record, ok := payload.(map[string]any)
		if !ok {
			return nil, providers.ProviderRedactAll(providers.ProviderStatusError(http.StatusBadGateway, "Webex"+" returned invalid JSON."), secrets...)
		}
		payload = record[route.OutputKey]
	}

	return payload, nil
}

func webexBuildBody(input map[string]any, route WebexRoute) (any, error) {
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

func webexRequireField(input map[string]any, name string) error {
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

func webexPathValue(input map[string]any, name string) (string, error) {
	if err := webexRequireField(input, name); err != nil {
		return "", err
	}
	return strings.ReplaceAll(url.QueryEscape(providers.ProviderStringValue(input[name])), "+", "%20"), nil
}
