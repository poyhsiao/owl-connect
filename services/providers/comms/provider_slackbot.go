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

const slackbotAPIBaseURL = "https://slack.com/api"

type SlackBotRoute struct {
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

var slackbotRequiredFields = map[string][]string{
	"slackbot.add_reaction":           []string{"channelId", "messageTs", "name"},
	"slackbot.conversations_members":  []string{"channelId"},
	"slackbot.delete_file":            []string{"fileId"},
	"slackbot.delete_message":         []string{"channelId", "messageTs"},
	"slackbot.download_file":          []string{"fileId"},
	"slackbot.get_channel_messages":   []string{"channelId"},
	"slackbot.get_conversation":       []string{"channelId"},
	"slackbot.get_file":               []string{"fileId"},
	"slackbot.get_installation":       nil,
	"slackbot.get_message_permalink":  []string{"channelId", "messageTs"},
	"slackbot.get_reactions":          []string{"channelId", "messageTs"},
	"slackbot.get_thread":             []string{"channelId", "threadTs"},
	"slackbot.get_user":               []string{"userId"},
	"slackbot.list_channels":          nil,
	"slackbot.list_conversations":     nil,
	"slackbot.list_files":             nil,
	"slackbot.list_reactions":         nil,
	"slackbot.list_users":             nil,
	"slackbot.open_conversation":      []string{"userIds"},
	"slackbot.post_ephemeral_message": []string{"channelId", "userId"},
	"slackbot.post_message":           []string{"channelId"},
	"slackbot.remove_reaction":        []string{"channelId", "messageTs", "name"},
	"slackbot.reply_message":          []string{"channelId", "threadTs"},
	"slackbot.schedule_message":       []string{"channelId", "postAt"},
	"slackbot.update_message":         []string{"channelId", "messageTs"},
	"slackbot.upload_file":            []string{"filename", "fileUrl"},
}

var slackbotRoutes = map[string]SlackBotRoute{
	"slackbot.add_reaction": {
		Method: "POST",
		Path:   "/add-reaction",
		Body:   []string{"channelId", "messageTs", "name"},
	},
	"slackbot.conversations_members": {
		Method: "GET",
		Path:   "/conversations-members",
		Query:  []string{"channelId", "cursor", "limit"},
	},
	"slackbot.delete_file": {
		Method: "DELETE",
		Path:   "/delete-file",
		Body:   []string{"fileId"},
	},
	"slackbot.delete_message": {
		Method: "DELETE",
		Path:   "/delete-message",
		Body:   []string{"channelId", "messageTs"},
	},
	"slackbot.download_file": {
		Method: "GET",
		Path:   "/download-file",
		Query:  []string{"fileId"},
	},
	"slackbot.get_channel_messages": {
		Method: "GET",
		Path:   "/get-channel-messages",
		Query:  []string{"channelId", "limit", "cursor"},
	},
	"slackbot.get_conversation": {
		Method: "GET",
		Path:   "/get-conversation",
		Query:  []string{"channelId"},
	},
	"slackbot.get_file": {
		Method: "GET",
		Path:   "/get-file",
		Query:  []string{"fileId"},
	},
	"slackbot.get_installation": {
		Method: "GET",
		Path:   "/get-installation",
	},
	"slackbot.get_message_permalink": {
		Method: "GET",
		Path:   "/get-message-permalink",
		Query:  []string{"channelId", "messageTs"},
	},
	"slackbot.get_reactions": {
		Method: "GET",
		Path:   "/get-reactions",
		Query:  []string{"channelId", "messageTs"},
	},
	"slackbot.get_thread": {
		Method: "GET",
		Path:   "/get-thread",
		Query:  []string{"channelId", "threadTs", "limit", "cursor"},
	},
	"slackbot.get_user": {
		Method: "GET",
		Path:   "/get-user",
		Query:  []string{"userId"},
	},
	"slackbot.list_channels": {
		Method: "GET",
		Path:   "/list-channels",
		Query:  []string{"limit"},
	},
	"slackbot.list_conversations": {
		Method: "GET",
		Path:   "/list-conversations",
		Query:  []string{"limit", "cursor"},
	},
	"slackbot.list_files": {
		Method: "GET",
		Path:   "/list-files",
		Query:  []string{"page"},
	},
	"slackbot.list_reactions": {
		Method: "GET",
		Path:   "/list-reactions",
		Query:  []string{"limit", "cursor"},
	},
	"slackbot.list_users": {
		Method: "GET",
		Path:   "/list-users",
		Query:  []string{"limit", "cursor"},
	},
	"slackbot.open_conversation": {
		Method: "POST",
		Path:   "/open-conversation",
		Body:   []string{"userIds", "preventCreation"},
	},
	"slackbot.post_ephemeral_message": {
		Method: "POST",
		Path:   "/post-ephemeral-message",
		Body:   []string{"channelId", "userId", "text", "blocks", "attachments", "unfurlLinks", "unfurlMedia", "metadata"},
	},
	"slackbot.post_message": {
		Method: "POST",
		Path:   "/post-message",
		Body:   []string{"channelId", "text", "blocks", "attachments", "unfurlLinks", "unfurlMedia", "metadata"},
	},
	"slackbot.remove_reaction": {
		Method: "POST",
		Path:   "/remove-reaction",
		Body:   []string{"channelId", "messageTs", "name"},
	},
	"slackbot.reply_message": {
		Method: "POST",
		Path:   "/reply-message",
		Body:   []string{"channelId", "threadTs", "text", "blocks", "attachments", "unfurlLinks", "unfurlMedia", "metadata", "replyBroadcast"},
	},
	"slackbot.schedule_message": {
		Method: "POST",
		Path:   "/schedule-message",
		Body:   []string{"channelId", "postAt", "text", "blocks", "attachments", "unfurlLinks", "unfurlMedia", "metadata"},
	},
	"slackbot.update_message": {
		Method: "PATCH",
		Path:   "/update-message",
		Body:   []string{"channelId", "messageTs", "text", "blocks", "attachments", "unfurlLinks", "unfurlMedia", "metadata"},
	},
	"slackbot.upload_file": {
		Method: "POST",
		Path:   "/upload-file",
		Body:   []string{"filename", "fileUrl", "title", "channelId", "initialComment", "threadTs", "mimeType", "altText", "snippetType"},
	},
}

type SlackBotExecutor struct {
	client   *http.Client
	baseURL  string
	tokenURL string
}

func NewSlackbotExecutor() *SlackBotExecutor {
	return &SlackBotExecutor{client: http.DefaultClient, baseURL: slackbotAPIBaseURL, tokenURL: "https://slack.com/api/oauth.v2.access"}
}

func (e *SlackBotExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	route, ok := slackbotRoutes[req.ActionID]
	if !ok {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	credential, err := providers.ReadOAuth2Credential(req.Credentials, "Slack Bot")
	if err != nil {
		return nil, err
	}
	secrets := credential.Secrets()
	tokenEndpoint := "https://slack.com/api/oauth.v2.access"
	if credential.TokenURL != "" {
		tokenEndpoint = credential.TokenURL
	}
	token, err := providers.OAuth2AccessToken(ctx, e.client, "Slack Bot", providers.OAuth2TokenExchange{
		URL: tokenEndpoint,
	}, credential)
	if err != nil {
		return nil, err
	}

	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	for _, field := range slackbotRequiredFields[req.ActionID] {
		if err := slackbotRequireField(input, field); err != nil {
			return nil, err
		}
	}
	for _, field := range route.ExtraRequired {
		if err := slackbotRequireField(input, field); err != nil {
			return nil, err
		}
	}

	path := route.Path

	for _, key := range route.PathKeys {
		value, err := slackbotPathValue(input, key)
		if err != nil {
			return nil, err
		}
		path = strings.ReplaceAll(path, "{"+key+"}", value)
	}
	for segment, key := range route.PathMap {
		value, err := slackbotPathValue(input, key)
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

	body, err := slackbotBuildBody(input, route)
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
		return nil, providers.ProviderRedactAll(providers.ProviderUpstreamError(raw, status, "", "Slack Bot"), secrets...)
	}
	if parseErr != nil {
		if len(strings.TrimSpace(string(raw))) == 0 {
			return map[string]any{}, nil
		}
		return nil, providers.ProviderRedactAll(contract.Errorf(contract.ErrProviderRequest, "Slack Bot"+" returned invalid JSON."), secrets...)
	}
	if route.OutputKey != "" {
		record, ok := payload.(map[string]any)
		if !ok {
			return nil, providers.ProviderRedactAll(providers.ProviderStatusError(http.StatusBadGateway, "Slack Bot"+" returned invalid JSON."), secrets...)
		}
		payload = record[route.OutputKey]
	}

	return payload, nil
}

func slackbotBuildBody(input map[string]any, route SlackBotRoute) (any, error) {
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

func slackbotRequireField(input map[string]any, name string) error {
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

func slackbotPathValue(input map[string]any, name string) (string, error) {
	if err := slackbotRequireField(input, name); err != nil {
		return "", err
	}
	return strings.ReplaceAll(url.QueryEscape(providers.ProviderStringValue(input[name])), "+", "%20"), nil
}
