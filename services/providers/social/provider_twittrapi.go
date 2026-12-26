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

const twittrapiAPIBaseURL = "https://api.twittrapi.com"

type TwittrapiRoute struct {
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

var twittrapiRequiredFields = map[string][]string{
	"twittrapi.get_community_tweets":        []string{"communityId"},
	"twittrapi.get_list_tweets":             []string{"listId"},
	"twittrapi.get_trends":                  nil,
	"twittrapi.get_tweet":                   []string{"tweetId"},
	"twittrapi.get_tweet_conversation":      []string{"tweetId"},
	"twittrapi.get_tweet_quotes":            []string{"tweetId"},
	"twittrapi.get_tweet_retweeters":        []string{"tweetId"},
	"twittrapi.get_user":                    nil,
	"twittrapi.get_user_followers":          nil,
	"twittrapi.get_user_following":          nil,
	"twittrapi.get_user_tweets":             nil,
	"twittrapi.get_user_tweets_and_replies": nil,
	"twittrapi.get_users_by_ids":            []string{"userIds"},
	"twittrapi.search_tweets":               []string{"query"},
	"twittrapi.search_users":                []string{"query"},
}

var twittrapiRoutes = map[string]TwittrapiRoute{
	"twittrapi.get_community_tweets": {
		Method:   "GET",
		Path:     "/communities/{communityId}/tweets",
		PathKeys: []string{"communityId"},
		QueryMap: map[string]string{
			"count":  "count",
			"cursor": "cursor",
		},
		FixedQuery: map[string]string{
			"format": "simple",
		},
	},
	"twittrapi.get_list_tweets": {
		Method: "GET",
		Path:   "/lists/tweets",
		QueryMap: map[string]string{
			"count":  "count",
			"cursor": "cursor",
			"listId": "listId",
		},
		FixedQuery: map[string]string{
			"format": "simple",
		},
	},
	"twittrapi.get_trends": {
		Method:   "GET",
		Path:     "/trends/{woeid}",
		PathKeys: []string{"woeid"},
		FixedQuery: map[string]string{
			"format": "simple",
		},
	},
	"twittrapi.get_tweet": {
		Method:   "GET",
		Path:     "/simpletweet/{tweetId}",
		PathKeys: []string{"tweetId"},
	},
	"twittrapi.get_tweet_conversation": {
		Method:   "GET",
		Path:     "/tweet/{tweetId}",
		PathKeys: []string{"tweetId"},
		QueryMap: map[string]string{
			"cursor":      "cursor",
			"rankingMode": "rankingMode",
		},
		FixedQuery: map[string]string{
			"format": "simple",
		},
	},
	"twittrapi.get_tweet_quotes": {
		Method:   "GET",
		Path:     "/tweet/{tweetId}/quotes",
		PathKeys: []string{"tweetId"},
		QueryMap: map[string]string{
			"count":  "count",
			"cursor": "cursor",
		},
		FixedQuery: map[string]string{
			"format": "simple",
		},
	},
	"twittrapi.get_tweet_retweeters": {
		Method:   "GET",
		Path:     "/tweet/{tweetId}/retweets",
		PathKeys: []string{"tweetId"},
		QueryMap: map[string]string{
			"count":  "count",
			"cursor": "cursor",
		},
		FixedQuery: map[string]string{
			"format": "simple",
		},
	},
	"twittrapi.get_user": {
		Method: "GET",
		Path:   "/user/${dynamic}",
	},
	"twittrapi.get_user_followers": {
		Method: "GET",
		Path:   "/user/${dynamic}",
		QueryMap: map[string]string{
			"count":    "count",
			"cursor":   "cursor",
			"username": "username",
		},
		FixedQuery: map[string]string{
			"format": "simple",
		},
	},
	"twittrapi.get_user_following": {
		Method: "GET",
		Path:   "/user/${dynamic}",
		QueryMap: map[string]string{
			"count":    "count",
			"cursor":   "cursor",
			"username": "username",
		},
		FixedQuery: map[string]string{
			"format": "simple",
		},
	},
	"twittrapi.get_user_tweets": {
		Method: "GET",
		Path:   "/user/${dynamic}",
		QueryMap: map[string]string{
			"count":    "count",
			"cursor":   "cursor",
			"username": "username",
		},
		FixedQuery: map[string]string{
			"format": "simple",
		},
	},
	"twittrapi.get_user_tweets_and_replies": {
		Method: "GET",
		Path:   "/user/${dynamic}",
		QueryMap: map[string]string{
			"count":    "count",
			"cursor":   "cursor",
			"username": "username",
		},
		FixedQuery: map[string]string{
			"format": "simple",
		},
	},
	"twittrapi.get_users_by_ids": {
		Method: "GET",
		Path:   "/user/users/by/ids",
		QueryMap: map[string]string{
			"ids": "userIds",
		},
		FixedQuery: map[string]string{
			"format": "simple",
		},
		QueryCSV: []string{"ids"},
	},
	"twittrapi.search_tweets": {
		Method: "GET",
		Path:   "/search",
		QueryMap: map[string]string{
			"category":   "category",
			"count":      "count",
			"cursor":     "cursor",
			"searchItem": "query",
		},
		FixedQuery: map[string]string{
			"format": "simple",
		},
	},
	"twittrapi.search_users": {
		Method: "GET",
		Path:   "/search",
		QueryMap: map[string]string{
			"count":      "count",
			"cursor":     "cursor",
			"searchItem": "query",
		},
		FixedQuery: map[string]string{
			"category": "People",
			"format":   "simple",
		},
	},
}

type TwittrapiExecutor struct {
	client  *http.Client
	baseURL string
}

func NewTwittrapiExecutor() *TwittrapiExecutor {
	return &TwittrapiExecutor{client: http.DefaultClient, baseURL: twittrapiAPIBaseURL}
}

func (e *TwittrapiExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	route, ok := twittrapiRoutes[req.ActionID]
	if !ok {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	secret, err := providers.ProviderAPIKey(req.Credentials, "twittrapi", true)
	if err != nil {
		return nil, err
	}

	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	for _, field := range twittrapiRequiredFields[req.ActionID] {
		if err := twittrapiRequireField(input, field); err != nil {
			return nil, err
		}
	}
	for _, field := range route.ExtraRequired {
		if err := twittrapiRequireField(input, field); err != nil {
			return nil, err
		}
	}

	if twittrapiNeedsIdentity(req.ActionID) && providers.ProviderOptionalString(input, "userId") == "" && providers.ProviderOptionalString(input, "username") == "" {
		return nil, contract.Errorf(contract.ErrInvalidInput, "userId or username is required.")
	}

	path := route.Path

	if req.ActionID == "twittrapi.get_user" {
		userID := providers.ProviderOptionalString(input, "userId")
		username := providers.ProviderOptionalString(input, "username")
		if userID != "" {
			path = "/user/" + strings.ReplaceAll(url.QueryEscape(userID), "+", "%20")
		} else {
			path = "/user/by/username/" + strings.ReplaceAll(url.QueryEscape(strings.TrimPrefix(username, "@")), "+", "%20")
		}
	}
	if collection := twittrapiCollection(req.ActionID); collection != "" {
		userID := providers.ProviderOptionalString(input, "userId")
		if userID == "" {
			userID = "-1"
		}
		path = "/user/" + strings.ReplaceAll(url.QueryEscape(userID), "+", "%20") + "/" + collection
	}
	if req.ActionID == "twittrapi.get_trends" && providers.ProviderOptionalString(input, "woeid") == "" {
		path = "/trends/1"
	}

	for _, key := range route.PathKeys {
		value, err := twittrapiPathValue(input, key)
		if err != nil {
			return nil, err
		}
		path = strings.ReplaceAll(path, "{"+key+"}", value)
	}
	for segment, key := range route.PathMap {
		value, err := twittrapiPathValue(input, key)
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

	if twittrapiCollection(req.ActionID) != "" || req.ActionID == "twittrapi.get_user" {
		if providers.ProviderOptionalString(input, "userId") != "" {
			query.Del("username")
		} else if username := providers.ProviderOptionalString(input, "username"); strings.HasPrefix(username, "@") {
			query.Set("username", strings.TrimPrefix(username, "@"))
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
	headers := map[string]string{"accept": "application/json", "x-api-key": "" + secret}

	body, err := twittrapiBuildBody(input, route, secret)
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
		return nil, providers.ProviderRedactError(twittrapiStatusError(status, providers.ProviderJSONErrorMessage(raw, "message", "error", "detail", "error_description", "title")), secret)
	}
	if parseErr != nil {
		if len(strings.TrimSpace(string(raw))) == 0 {
			return map[string]any{}, nil
		}
		return nil, providers.ProviderRedactError(contract.Errorf(contract.ErrProviderRequest, "twittrapi"+" returned invalid JSON."), secret)
	}
	if route.OutputKey != "" {
		record, ok := payload.(map[string]any)
		if !ok {
			return nil, providers.ProviderRedactError(providers.ProviderStatusError(http.StatusBadGateway, "twittrapi"+" returned invalid JSON."), secret)
		}
		payload = record[route.OutputKey]
	}

	return payload, nil
}

func twittrapiBuildBody(input map[string]any, route TwittrapiRoute, secret string) (any, error) {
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

func twittrapiRequireField(input map[string]any, name string) error {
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

func twittrapiPathValue(input map[string]any, name string) (string, error) {
	if err := twittrapiRequireField(input, name); err != nil {
		return "", err
	}
	return strings.ReplaceAll(url.QueryEscape(providers.ProviderStringValue(input[name])), "+", "%20"), nil
}

func twittrapiStatusError(status int, message string) error {
	if status == http.StatusTooManyRequests {
		return &contract.RuntimeError{Code: "rate_limited", Status: status, Message: message}
	}
	if status == http.StatusBadRequest || status == http.StatusNotFound || status == http.StatusConflict || status == http.StatusUnprocessableEntity {
		return contract.Errorf(contract.ErrInvalidInput, "%s", message)
	}
	return providers.ProviderStatusError(status, message)
}

func twittrapiCollection(action string) string {
	switch action {
	case "twittrapi.get_user_tweets":
		return "tweets"
	case "twittrapi.get_user_tweets_and_replies":
		return "tweetsAndReplies"
	case "twittrapi.get_user_followers":
		return "followers"
	case "twittrapi.get_user_following":
		return "followings"
	default:
		return ""
	}
}

func twittrapiNeedsIdentity(action string) bool {
	return action == "twittrapi.get_user" || twittrapiCollection(action) != ""
}
