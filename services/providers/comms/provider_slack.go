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

const slackAPIBaseURL = "https://slack.com/api"

type SlackRoute struct {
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

var slackRequiredFields = map[string][]string{
	"slack.add_reaction":           []string{"channelId", "messageTs", "name"},
	"slack.conversations_members":  []string{"channelId"},
	"slack.delete_file":            []string{"fileId"},
	"slack.delete_message":         []string{"channelId", "messageTs"},
	"slack.download_file":          []string{"fileId"},
	"slack.get_channel_messages":   []string{"channelId"},
	"slack.get_conversation":       []string{"channelId"},
	"slack.get_current_user":       nil,
	"slack.get_file":               []string{"fileId"},
	"slack.get_message_permalink":  []string{"channelId", "messageTs"},
	"slack.get_reactions":          []string{"channelId", "messageTs"},
	"slack.get_thread":             []string{"channelId", "threadTs"},
	"slack.get_user":               []string{"userId"},
	"slack.list_channels":          nil,
	"slack.list_conversations":     nil,
	"slack.list_files":             nil,
	"slack.list_reactions":         nil,
	"slack.list_users":             nil,
	"slack.open_conversation":      []string{"userIds"},
	"slack.post_ephemeral_message": []string{"channelId", "userId"},
	"slack.post_message":           []string{"channelId"},
	"slack.remove_reaction":        []string{"channelId", "messageTs", "name"},
	"slack.reply_message":          []string{"channelId", "threadTs"},
	"slack.schedule_message":       []string{"channelId", "postAt"},
	"slack.search_context":         []string{"query"},
	"slack.search_messages":        []string{"query"},
	"slack.update_message":         []string{"channelId", "messageTs"},
	"slack.upload_file":            []string{"filename", "fileUrl"},
}

var slackRoutes = map[string]SlackRoute{
	"slack.add_reaction": {
		Method: "POST",
		Path:   "/add-reaction",
		Body:   []string{"channelId", "messageTs", "name"},
	},
	"slack.conversations_members": {
		Method: "GET",
		Path:   "/conversations-members",
		Query:  []string{"channelId", "cursor", "limit"},
	},
	"slack.delete_file": {
		Method: "DELETE",
		Path:   "/delete-file",
		Body:   []string{"fileId"},
	},
	"slack.delete_message": {
		Method: "DELETE",
		Path:   "/delete-message",
		Body:   []string{"channelId", "messageTs"},
	},
	"slack.download_file": {
		Method: "GET",
		Path:   "/download-file",
		Query:  []string{"fileId"},
	},
	"slack.get_channel_messages": {
		Method: "GET",
		Path:   "/get-channel-messages",
		Query:  []string{"channelId", "limit", "cursor"},
	},
	"slack.get_conversation": {
		Method: "GET",
		Path:   "/get-conversation",
		Query:  []string{"channelId"},
	},
	"slack.get_current_user": {
		Method: "GET",
		Path:   "/get-current-user",
	},
	"slack.get_file": {
		Method: "GET",
		Path:   "/get-file",
		Query:  []string{"fileId"},
	},
	"slack.get_message_permalink": {
		Method: "GET",
		Path:   "/get-message-permalink",
		Query:  []string{"channelId", "messageTs"},
	},
	"slack.get_reactions": {
		Method: "GET",
		Path:   "/get-reactions",
		Query:  []string{"channelId", "messageTs"},
	},
	"slack.get_thread": {
		Method: "GET",
		Path:   "/get-thread",
		Query:  []string{"channelId", "threadTs", "limit", "cursor"},
	},
	"slack.get_user": {
		Method: "GET",
		Path:   "/get-user",
		Query:  []string{"userId"},
	},
	"slack.list_channels": {
		Method: "GET",
		Path:   "/list-channels",
		Query:  []string{"limit"},
	},
	"slack.list_conversations": {
		Method: "GET",
		Path:   "/list-conversations",
		Query:  []string{"limit", "cursor"},
	},
	"slack.list_files": {
		Method: "GET",
		Path:   "/list-files",
		Query:  []string{"page"},
	},
	"slack.list_reactions": {
		Method: "GET",
		Path:   "/list-reactions",
		Query:  []string{"limit", "cursor"},
	},
	"slack.list_users": {
		Method: "GET",
		Path:   "/list-users",
		Query:  []string{"limit", "cursor"},
	},
	"slack.open_conversation": {
		Method: "POST",
		Path:   "/open-conversation",
		Body:   []string{"userIds", "preventCreation"},
	},
	"slack.post_ephemeral_message": {
		Method: "POST",
		Path:   "/post-ephemeral-message",
		Body:   []string{"channelId", "userId", "text", "blocks", "attachments", "unfurlLinks", "unfurlMedia", "metadata"},
	},
	"slack.post_message": {
		Method: "POST",
		Path:   "/post-message",
		Body:   []string{"channelId", "text", "blocks", "attachments", "unfurlLinks", "unfurlMedia", "metadata"},
	},
	"slack.remove_reaction": {
		Method: "POST",
		Path:   "/remove-reaction",
		Body:   []string{"channelId", "messageTs", "name"},
	},
	"slack.reply_message": {
		Method: "POST",
		Path:   "/reply-message",
		Body:   []string{"channelId", "threadTs", "text", "blocks", "attachments", "unfurlLinks", "unfurlMedia", "metadata", "replyBroadcast"},
	},
	"slack.schedule_message": {
		Method: "POST",
		Path:   "/schedule-message",
		Body:   []string{"channelId", "postAt", "text", "blocks", "attachments", "unfurlLinks", "unfurlMedia", "metadata"},
	},
	"slack.search_context": {
		Method: "GET",
		Path:   "/search-context",
		Query:  []string{"query", "cursor", "limit", "sort"},
	},
	"slack.search_messages": {
		Method: "GET",
		Path:   "/search-messages",
		Query:  []string{"query", "page", "cursor", "sort"},
	},
	"slack.update_message": {
		Method: "PATCH",
		Path:   "/update-message",
		Body:   []string{"channelId", "messageTs", "text", "blocks", "attachments", "unfurlLinks", "unfurlMedia", "metadata"},
	},
	"slack.upload_file": {
		Method: "POST",
		Path:   "/upload-file",
		Body:   []string{"filename", "fileUrl", "title", "channelId", "initialComment", "threadTs", "mimeType", "altText", "snippetType"},
	},
}

type SlackExecutor struct {
	client   *http.Client
	baseURL  string
	tokenURL string
}

func NewSlackExecutor() *SlackExecutor {
	return &SlackExecutor{client: http.DefaultClient, baseURL: slackAPIBaseURL, tokenURL: "https://slack.com/api/oauth.v2.user.access"}
}

func (e *SlackExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	route, ok := slackRoutes[req.ActionID]
	if !ok {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	credential, err := providers.ReadOAuth2Credential(req.Credentials, "Slack")
	if err != nil {
		return nil, err
	}
	secrets := credential.Secrets()
	tokenEndpoint := "https://slack.com/api/oauth.v2.user.access"
	if credential.TokenURL != "" {
		tokenEndpoint = credential.TokenURL
	}
	token, err := providers.OAuth2AccessToken(ctx, e.client, "Slack", providers.OAuth2TokenExchange{
		URL: tokenEndpoint,
	}, credential)
	if err != nil {
		return nil, err
	}

	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	for _, field := range slackRequiredFields[req.ActionID] {
		if err := slackRequireField(input, field); err != nil {
			return nil, err
		}
	}
	for _, field := range route.ExtraRequired {
		if err := slackRequireField(input, field); err != nil {
			return nil, err
		}
	}

	path := route.Path

	for _, key := range route.PathKeys {
		value, err := slackPathValue(input, key)
		if err != nil {
			return nil, err
		}
		path = strings.ReplaceAll(path, "{"+key+"}", value)
	}
	for segment, key := range route.PathMap {
		value, err := slackPathValue(input, key)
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

	body, err := slackBuildBody(input, route)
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
		return nil, providers.ProviderRedactAll(providers.ProviderUpstreamError(raw, status, "", "Slack"), secrets...)
	}
	if parseErr != nil {
		if len(strings.TrimSpace(string(raw))) == 0 {
			return map[string]any{}, nil
		}
		return nil, providers.ProviderRedactAll(contract.Errorf(contract.ErrProviderRequest, "Slack"+" returned invalid JSON."), secrets...)
	}
	if route.OutputKey != "" {
		record, ok := payload.(map[string]any)
		if !ok {
			return nil, providers.ProviderRedactAll(providers.ProviderStatusError(http.StatusBadGateway, "Slack"+" returned invalid JSON."), secrets...)
		}
		payload = record[route.OutputKey]
	}

	return payload, nil
}

func slackBuildBody(input map[string]any, route SlackRoute) (any, error) {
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

func slackRequireField(input map[string]any, name string) error {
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

func slackPathValue(input map[string]any, name string) (string, error) {
	if err := slackRequireField(input, name); err != nil {
		return "", err
	}
	return strings.ReplaceAll(url.QueryEscape(providers.ProviderStringValue(input[name])), "+", "%20"), nil
}
