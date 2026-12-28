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

const microsoftteamsAPIBaseURL = "https://graph.microsoft.com/v1.0"

type MicrosoftTeamsRoute struct {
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

var microsoftteamsRequiredFields = map[string][]string{
	"microsoft_teams.get_channel":              []string{"teamId", "channelId"},
	"microsoft_teams.get_current_user":         nil,
	"microsoft_teams.get_team":                 []string{"teamId"},
	"microsoft_teams.list_channel_messages":    []string{"teamId", "channelId"},
	"microsoft_teams.list_chat_messages":       []string{"chatId"},
	"microsoft_teams.list_chats":               nil,
	"microsoft_teams.list_joined_teams":        nil,
	"microsoft_teams.list_team_channels":       []string{"teamId"},
	"microsoft_teams.reply_to_channel_message": []string{"teamId", "channelId", "messageId", "body"},
	"microsoft_teams.send_channel_message":     []string{"teamId", "channelId", "body"},
	"microsoft_teams.send_chat_message":        []string{"chatId", "body"},
}

var microsoftteamsRoutes = map[string]MicrosoftTeamsRoute{
	"microsoft_teams.get_channel": {
		Method: "GET",
		Path:   "/teams/{teamId}/channels/{channelId}",
		PathMap: map[string]string{
			"channelId": "channelId",
			"teamId":    "teamId",
		},
	},
	"microsoft_teams.get_current_user": {
		Method: "GET",
		Path:   "/me",
		FixedQuery: map[string]string{
			"$select": "id,displayName,mail,userPrincipalName",
		},
	},
	"microsoft_teams.get_team": {
		Method: "GET",
		Path:   "/teams/{teamId}",
		PathMap: map[string]string{
			"teamId": "teamId",
		},
	},
	"microsoft_teams.list_channel_messages": {
		Method: "GET",
		Path:   "/teams/{teamId}/channels/{channelId}/messages",
		PathMap: map[string]string{
			"channelId": "channelId",
			"teamId":    "teamId",
		},
		QueryMap: map[string]string{
			"$top": "top",
		},
	},
	"microsoft_teams.list_chat_messages": {
		Method: "GET",
		Path:   "/chats/{chatId}/messages",
		PathMap: map[string]string{
			"chatId": "chatId",
		},
		QueryMap: map[string]string{
			"$filter":  "filter",
			"$orderby": "orderby",
			"$top":     "top",
		},
	},
	"microsoft_teams.list_chats": {
		Method: "GET",
		Path:   "/me/chats",
		QueryMap: map[string]string{
			"$expand":  "expand",
			"$filter":  "filter",
			"$orderby": "orderby",
			"$top":     "top",
		},
	},
	"microsoft_teams.list_joined_teams": {
		Method: "GET",
		Path:   "/me/joinedTeams",
	},
	"microsoft_teams.list_team_channels": {
		Method: "GET",
		Path:   "/teams/{teamId}/channels",
		PathMap: map[string]string{
			"teamId": "teamId",
		},
		QueryMap: map[string]string{
			"$filter": "filter",
		},
	},
	"microsoft_teams.reply_to_channel_message": {
		Method: "POST",
		Path:   "/teams/{teamId}/channels/{channelId}/messages/{messageId}/replies",
		PathMap: map[string]string{
			"channelId": "channelId",
			"messageId": "messageId",
			"teamId":    "teamId",
		},
	},
	"microsoft_teams.send_channel_message": {
		Method: "POST",
		Path:   "/teams/{teamId}/channels/{channelId}/messages",
		PathMap: map[string]string{
			"channelId": "channelId",
			"teamId":    "teamId",
		},
	},
	"microsoft_teams.send_chat_message": {
		Method: "POST",
		Path:   "/chats/{chatId}/messages",
		PathMap: map[string]string{
			"chatId": "chatId",
		},
	},
}

type MicrosoftTeamsExecutor struct {
	client  *http.Client
	baseURL string
}

func NewMicrosoftTeamsExecutor() *MicrosoftTeamsExecutor {
	return &MicrosoftTeamsExecutor{client: http.DefaultClient, baseURL: microsoftteamsAPIBaseURL}
}

func (e *MicrosoftTeamsExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	route, ok := microsoftteamsRoutes[req.ActionID]
	if !ok {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	secret, tokenType, oauthValues, err := providers.ProviderOAuthCredential(req.Credentials, "Microsoft Teams")
	if err != nil {
		return nil, err
	}
	_, _ = tokenType, oauthValues

	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	for _, field := range microsoftteamsRequiredFields[req.ActionID] {
		if err := microsoftteamsRequireField(input, field); err != nil {
			return nil, err
		}
	}
	for _, field := range route.ExtraRequired {
		if err := microsoftteamsRequireField(input, field); err != nil {
			return nil, err
		}
	}

	path := route.Path
	if link := strings.TrimSpace(providers.ProviderStringValue(input["nextLink"])); link != "" {
		parsed, err := url.Parse(link)
		if err != nil || !microsoftteamsAllowNextLink(parsed.Path) {
			return nil, providers.ProviderRedactError(contract.Errorf(contract.ErrInvalidInput, "nextLink is invalid."), secret)
		}
		path = parsed.Path
	}

	for _, key := range route.PathKeys {
		value, err := microsoftteamsPathValue(input, key)
		if err != nil {
			return nil, err
		}
		path = strings.ReplaceAll(path, "{"+key+"}", value)
	}
	for segment, key := range route.PathMap {
		value, err := microsoftteamsPathValue(input, key)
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
	switch req.ActionID {
	case "microsoft_teams.get_team", "microsoft_teams.get_channel", "microsoft_teams.list_team_channels":
		if items, ok := input["select"].([]any); ok && len(items) > 0 {
			parts := make([]string, 0, len(items))
			for _, item := range items {
				parts = append(parts, providers.ProviderStringValue(item))
			}
			query.Set("$select", strings.Join(parts, ","))
		}
	case "microsoft_teams.list_channel_messages":
		if input["includeReplies"] == true {
			query.Set("$expand", "replies")
		}
	}
	if link := strings.TrimSpace(providers.ProviderStringValue(input["nextLink"])); link != "" {
		if parsed, err := url.Parse(link); err == nil && microsoftteamsAllowNextLink(parsed.Path) {
			for k, values := range parsed.Query() {
				for _, value := range values {
					query.Add(k, value)
				}
			}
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
	headers := map[string]string{"accept": "application/json", "authorization": tokenType + " " + secret}

	body, err := microsoftteamsMessageBody(input)
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}

	if body != nil {
		headers["content-type"] = "application/json"
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: method, URL: target, Headers: headers, Body: body,
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	payload, parseErr := providers.ProviderJSONValue(raw)
	if status < 200 || status >= 300 {
		return nil, providers.ProviderRedactError(microsoftteamsStatusError(status, providers.ProviderJSONErrorMessage(raw, "message", "error", "detail", "error_description", "title")), secret)
	}
	if parseErr != nil {
		if len(strings.TrimSpace(string(raw))) == 0 {
			return map[string]any{}, nil
		}
		return nil, providers.ProviderRedactError(contract.Errorf(contract.ErrProviderRequest, "Microsoft Teams"+" returned invalid JSON."), secret)
	}
	if route.OutputKey != "" {
		record, ok := payload.(map[string]any)
		if !ok {
			return nil, providers.ProviderRedactError(providers.ProviderStatusError(http.StatusBadGateway, "Microsoft Teams"+" returned invalid JSON."), secret)
		}
		payload = record[route.OutputKey]
	}
	if record, ok := payload.(map[string]any); ok {
		if _, hasValue := record["value"]; hasValue {
			switch req.ActionID {
			case "microsoft_teams.list_joined_teams":
				payload = microsoftteamsListOutput(record, "teams")
			case "microsoft_teams.list_team_channels":
				payload = microsoftteamsListOutput(record, "channels")
			case "microsoft_teams.list_channel_messages", "microsoft_teams.list_chat_messages":
				payload = microsoftteamsListOutput(record, "messages")
			case "microsoft_teams.list_chats":
				payload = microsoftteamsListOutput(record, "chats")
			}
		}
	}

	if payload == nil {
		return map[string]any{}, nil
	}
	return payload, nil
}

func microsoftteamsBuildBody(input map[string]any, route MicrosoftTeamsRoute, secret string) (any, error) {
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

func microsoftteamsRequireField(input map[string]any, name string) error {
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

func microsoftteamsPathValue(input map[string]any, name string) (string, error) {
	if err := microsoftteamsRequireField(input, name); err != nil {
		return "", err
	}
	return strings.ReplaceAll(url.QueryEscape(providers.ProviderStringValue(input[name])), "+", "%20"), nil
}

func microsoftteamsStatusError(status int, message string) error {
	if status == http.StatusTooManyRequests {
		return &contract.RuntimeError{Code: "rate_limited", Status: status, Message: message}
	}
	if status == http.StatusBadRequest || status == http.StatusNotFound || status == http.StatusConflict || status == http.StatusUnprocessableEntity {
		return contract.Errorf(contract.ErrInvalidInput, "%s", message)
	}
	return providers.ProviderStatusError(status, message)
}

func microsoftteamsAllowNextLink(pathname string) bool {
	segments := strings.Split(strings.Trim(pathname, "/"), "/")
	if len(segments) > 0 && segments[0] == "v1.0" {
		segments = segments[1:]
	}
	switch {
	case len(segments) == 2 && segments[0] == "me" && segments[1] == "joinedTeams":
		return true
	case len(segments) == 4 && segments[0] == "teams" && segments[2] == "channels":
		return true
	case len(segments) == 6 && segments[0] == "teams" && segments[2] == "channels" && segments[4] == "messages":
		return true
	case len(segments) == 8 && segments[0] == "teams" && segments[2] == "channels" && segments[4] == "messages" && segments[6] == "replies":
		return true
	case len(segments) == 2 && segments[0] == "me" && segments[1] == "chats":
		return true
	case len(segments) == 4 && segments[0] == "chats" && segments[2] == "messages":
		return true
	default:
		return false
	}
}

func microsoftteamsListOutput(record map[string]any, key string) map[string]any {
	values, _ := record["value"].([]any)
	nextLink, _ := record["@odata.nextLink"].(string)
	return map[string]any{key: values, "nextLink": nextLink}
}

func microsoftteamsMessageBody(input map[string]any) (any, error) {
	payload := map[string]any{}
	body, ok := input["body"]
	if ok && body != nil {
		if _, isRecord := body.(map[string]any); !isRecord {
			return nil, contract.Errorf(contract.ErrInvalidInput, "body must be an object.")
		}
		payload["body"] = body
	}
	for _, key := range []string{"subject", "summary", "importance", "locale", "attachments", "mentions"} {
		if value, ok := input[key]; ok && value != nil {
			payload[key] = value
		}
	}
	if len(payload) == 0 {
		return nil, nil
	}
	return payload, nil
}
