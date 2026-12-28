package social

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const instagramAPIBaseURL = "https://graph.instagram.com/v25.0"

type InstagramRoute struct {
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

var instagramRequiredFields = map[string][]string{
	"instagram.create_comment":      []string{"mediaId", "message"},
	"instagram.get_current_user":    nil,
	"instagram.get_media":           []string{"mediaId"},
	"instagram.get_media_insights":  []string{"mediaId", "metrics"},
	"instagram.list_media":          nil,
	"instagram.list_media_comments": []string{"mediaId"},
	"instagram.publish_media":       nil,
	"instagram.reply_to_comment":    []string{"commentId", "message"},
	"instagram.send_message":        []string{"recipientId", "text"},
}

var instagramRoutes = map[string]InstagramRoute{
	"instagram.create_comment": {
		Method: "POST",
		Path:   "/{mediaId}/comments",
		PathMap: map[string]string{
			"{mediaId}": "mediaId",
		},
	},
	"instagram.get_current_user": {
		Method: "GET",
		Path:   "/me",
		FixedQuery: map[string]string{
			"fields": "id,user_id,username,name,account_type,profile_picture_url,followers_count,follows_count,media_count",
		},
	},
	"instagram.get_media": {
		Method: "GET",
		Path:   "/{mediaId}",
		PathMap: map[string]string{
			"{mediaId}": "mediaId",
		},
		FixedQuery: map[string]string{
			"fields": "id,caption,media_type,media_product_type,media_url,permalink,thumbnail_url,timestamp,username,comments_count,like_count",
		},
	},
	"instagram.get_media_insights": {
		Method: "GET",
		Path:   "/{mediaId}/insights",
		PathMap: map[string]string{
			"{mediaId}": "mediaId",
		},
		Query: []string{"period", "breakdown"},
		QueryMap: map[string]string{
			"metric": "metrics",
		},
		QueryCSV: []string{"metrics"},
	},
	"instagram.list_media": {
		Method: "GET",
		Path:   "/{accountId}/media",
		Query:  []string{"after", "before", "limit"},
		FixedQuery: map[string]string{
			"fields": "id,caption,media_type,media_product_type,media_url,permalink,thumbnail_url,timestamp,username,comments_count,like_count",
		},
	},
	"instagram.list_media_comments": {
		Method: "GET",
		Path:   "/{mediaId}/comments",
		PathMap: map[string]string{
			"{mediaId}": "mediaId",
		},
		Query: []string{"after", "before", "limit"},
		FixedQuery: map[string]string{
			"fields": "id,text,timestamp,username,from{id,username},parent_id",
		},
	},
	"instagram.publish_media": {
		Method: "POST",
		Path:   "/{accountId}/media_publish",
		Query:  []string{"creation_id"},
		QueryMap: map[string]string{
			"creation_id": "containerId",
		},
	},
	"instagram.reply_to_comment": {
		Method: "POST",
		Path:   "/{commentId}/replies",
		PathMap: map[string]string{
			"{commentId}": "commentId",
		},
	},
	"instagram.send_message": {
		Method: "POST",
		Path:   "/{accountId}/messages",
	},
}

type InstagramExecutor struct {
	client  *http.Client
	baseURL string
}

func NewInstagramExecutor() *InstagramExecutor {
	return &InstagramExecutor{client: http.DefaultClient, baseURL: instagramAPIBaseURL}
}

func (e *InstagramExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	route, ok := instagramRoutes[req.ActionID]
	if !ok {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	secret, tokenType, oauthValues, err := providers.ProviderOAuthCredential(req.Credentials, "Instagram")
	if err != nil {
		return nil, err
	}
	_, _ = tokenType, oauthValues

	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	for _, field := range instagramRequiredFields[req.ActionID] {
		if err := instagramRequireField(input, field); err != nil {
			return nil, err
		}
	}
	for _, field := range route.ExtraRequired {
		if err := instagramRequireField(input, field); err != nil {
			return nil, err
		}
	}

	path := route.Path
	if strings.Contains(path, "{accountId}") {
		accountID := strings.TrimSpace(providers.ProviderStringValue(oauthValues["accountId"]))
		if accountID == "" {
			accountID = strings.TrimSpace(providers.ProviderStringValue(oauthValues["userId"]))
		}
		if accountID == "" {
			return nil, contract.Errorf(contract.ErrCredentialInvalid, "The Instagram Connection credential needs an accountId.")
		}
		path = strings.ReplaceAll(path, "{accountId}", url.QueryEscape(accountID))
	}

	for _, key := range route.PathKeys {
		value, err := instagramPathValue(input, key)
		if err != nil {
			return nil, err
		}
		path = strings.ReplaceAll(path, "{"+key+"}", value)
	}
	for segment, key := range route.PathMap {
		value, err := instagramPathValue(input, key)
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
	headers := map[string]string{"accept": "application/json", "authorization": tokenType + " " + secret}

	body, err := instagramCustomBody(req.ActionID, input)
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
		return nil, providers.ProviderRedactError(instagramStatusError(status, providers.ProviderJSONErrorMessage(raw, "message", "error", "detail", "error_description", "title")), secret)
	}
	if parseErr != nil {
		if len(strings.TrimSpace(string(raw))) == 0 {
			return map[string]any{}, nil
		}
		return nil, providers.ProviderRedactError(contract.Errorf(contract.ErrProviderRequest, "Instagram"+" returned invalid JSON."), secret)
	}
	if route.OutputKey != "" {
		record, ok := payload.(map[string]any)
		if !ok {
			return nil, providers.ProviderRedactError(providers.ProviderStatusError(http.StatusBadGateway, "Instagram"+" returned invalid JSON."), secret)
		}
		payload = record[route.OutputKey]
	}

	if payload == nil {
		return map[string]any{}, nil
	}
	return payload, nil
}

func instagramBuildBody(input map[string]any, route InstagramRoute, secret string) (any, error) {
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

func instagramRequireField(input map[string]any, name string) error {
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

func instagramPathValue(input map[string]any, name string) (string, error) {
	if err := instagramRequireField(input, name); err != nil {
		return "", err
	}
	return strings.ReplaceAll(url.QueryEscape(providers.ProviderStringValue(input[name])), "+", "%20"), nil
}

func instagramStatusError(status int, message string) error {
	if status == http.StatusTooManyRequests {
		return &contract.RuntimeError{Code: "rate_limited", Status: status, Message: message}
	}
	if status == http.StatusBadRequest || status == http.StatusNotFound || status == http.StatusConflict || status == http.StatusUnprocessableEntity {
		return contract.Errorf(contract.ErrInvalidInput, "%s", message)
	}
	return providers.ProviderStatusError(status, message)
}

func instagramCustomBody(action string, input map[string]any) (any, error) {
	if action == "instagram.publish_media" && strings.TrimSpace(providers.ProviderStringValue(input["containerId"])) != "" {
		return nil, nil
	}
	switch action {
	case "instagram.send_message":
		recipient := providers.ProviderStringValue(input["recipientId"])
		text := strings.TrimSpace(providers.ProviderStringValue(input["text"]))
		if recipient == "" || text == "" {
			return nil, contract.Errorf(contract.ErrInvalidInput, "recipientId and text are required.")
		}
		return map[string]any{"recipient": map[string]any{"id": recipient}, "message": map[string]any{"text": text}}, nil
	case "instagram.publish_media":
		payload := providers.ProviderCompactMap(map[string]any{
			"caption":    input["caption"],
			"image_url":  input["imageUrl"],
			"video_url":  input["videoUrl"],
			"media_type": input["mediaType"],
			"alt_text":   input["altText"],
			"children":   input["children"],
		})
		if kind := providers.ProviderStringValue(input["kind"]); kind != "" && payload["media_type"] == nil {
			if kind == "reel" {
				payload["media_type"] = "REELS"
			} else if kind != "container" && kind != "carousel" {
				payload["media_type"] = strings.ToUpper(kind)
			}
		}
		if len(payload) == 0 {
			return nil, contract.Errorf(contract.ErrInvalidInput, "publish_media requires media fields or containerId.")
		}
		return payload, nil
	default:
		return providers.ProviderPickMap(input, "message"), nil
	}
}
