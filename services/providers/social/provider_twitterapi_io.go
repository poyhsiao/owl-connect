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

const twitterapiioAPIBaseURL = "https://api.twitterapi.io"

type TwitterapiIoRoute struct {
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

var twitterapiioRequiredFields = map[string][]string{
	"twitterapi_io.add_monitored_tweet_user":    nil,
	"twitterapi_io.add_tweet_filter_rule":       nil,
	"twitterapi_io.advanced_search_tweets":      []string{"query", "queryType"},
	"twitterapi_io.batch_get_users":             nil,
	"twitterapi_io.check_follow_relationship":   nil,
	"twitterapi_io.delete_tweet_filter_rule":    nil,
	"twitterapi_io.get_account_info":            nil,
	"twitterapi_io.get_article":                 nil,
	"twitterapi_io.get_community_info":          nil,
	"twitterapi_io.get_community_members":       []string{"communityId"},
	"twitterapi_io.get_community_moderators":    []string{"communityId"},
	"twitterapi_io.get_community_tweets":        []string{"communityId"},
	"twitterapi_io.get_list_followers":          []string{"listId"},
	"twitterapi_io.get_list_members":            []string{"listId"},
	"twitterapi_io.get_list_timeline":           []string{"listId"},
	"twitterapi_io.get_list_tweets":             []string{"listId"},
	"twitterapi_io.get_space":                   nil,
	"twitterapi_io.get_trends":                  []string{"woeid"},
	"twitterapi_io.get_tweet_quotes":            []string{"tweetId"},
	"twitterapi_io.get_tweet_replies":           []string{"tweetId"},
	"twitterapi_io.get_tweet_replies_legacy":    []string{"tweetId"},
	"twitterapi_io.get_tweet_retweeters":        []string{"tweetId"},
	"twitterapi_io.get_tweet_thread_context":    []string{"tweetId"},
	"twitterapi_io.get_tweets":                  nil,
	"twitterapi_io.get_user":                    nil,
	"twitterapi_io.get_user_about":              nil,
	"twitterapi_io.get_user_follower_ids":       nil,
	"twitterapi_io.get_user_followers":          []string{"userName"},
	"twitterapi_io.get_user_followings":         []string{"userName"},
	"twitterapi_io.get_user_last_tweets":        nil,
	"twitterapi_io.get_user_mentions":           []string{"userName"},
	"twitterapi_io.get_user_timeline":           []string{"userId"},
	"twitterapi_io.get_user_verified_followers": []string{"userId"},
	"twitterapi_io.list_monitored_tweet_users":  nil,
	"twitterapi_io.list_tweet_filter_rules":     nil,
	"twitterapi_io.remove_monitored_tweet_user": nil,
	"twitterapi_io.search_all_community_tweets": []string{"query", "queryType"},
	"twitterapi_io.search_users":                []string{"query"},
	"twitterapi_io.update_tweet_filter_rule":    []string{"ruleId", "tag", "value", "intervalSeconds"},
}

var twitterapiioRoutes = map[string]TwitterapiIoRoute{
	"twitterapi_io.add_monitored_tweet_user": {
		Method: "POST",
		Path:   "/oapi/x_user_stream/add_user_to_monitor_tweet",
		BodyMap: map[string]string{
			"x_user_name": "xUserName",
		},
	},
	"twitterapi_io.add_tweet_filter_rule": {
		Method: "POST",
		Path:   "/oapi/tweet_filter/add_rule",
		BodyMap: map[string]string{
			"interval_seconds": "intervalSeconds",
			"tag":              "tag",
			"value":            "value",
		},
	},
	"twitterapi_io.advanced_search_tweets": {
		Method: "GET",
		Path:   "/twitter/tweet/advanced_search",
		QueryMap: map[string]string{
			"cursor":    "cursor",
			"query":     "query",
			"queryType": "queryType",
		},
	},
	"twitterapi_io.batch_get_users": {
		Method: "GET",
		Path:   "/twitter/user/batch_info_by_ids",
		QueryMap: map[string]string{
			"userIds": "userIds",
		},
		QueryCSV: []string{"userIds"},
	},
	"twitterapi_io.check_follow_relationship": {
		Method: "GET",
		Path:   "/twitter/user/check_follow_relationship",
		QueryMap: map[string]string{
			"source_user_name": "sourceUserName",
			"target_user_name": "targetUserName",
		},
	},
	"twitterapi_io.delete_tweet_filter_rule": {
		Method: "DELETE",
		Path:   "/oapi/tweet_filter/delete_rule",
		BodyMap: map[string]string{
			"rule_id": "ruleId",
		},
	},
	"twitterapi_io.get_account_info": {
		Method: "GET",
		Path:   "/oapi/my/info",
	},
	"twitterapi_io.get_article": {
		Method: "GET",
		Path:   "/twitter/article",
		QueryMap: map[string]string{
			"tweet_id": "tweetId",
		},
	},
	"twitterapi_io.get_community_info": {
		Method: "GET",
		Path:   "/twitter/community/info",
		QueryMap: map[string]string{
			"community_id": "communityId",
		},
	},
	"twitterapi_io.get_community_members": {
		Method: "GET",
		Path:   "/twitter/community/members",
		QueryMap: map[string]string{
			"community_id": "communityId",
			"cursor":       "cursor",
		},
	},
	"twitterapi_io.get_community_moderators": {
		Method: "GET",
		Path:   "/twitter/community/moderators",
		QueryMap: map[string]string{
			"community_id": "communityId",
			"cursor":       "cursor",
		},
	},
	"twitterapi_io.get_community_tweets": {
		Method: "GET",
		Path:   "/twitter/community/tweets",
		QueryMap: map[string]string{
			"community_id": "communityId",
			"cursor":       "cursor",
		},
	},
	"twitterapi_io.get_list_followers": {
		Method: "GET",
		Path:   "/twitter/list/followers",
		QueryMap: map[string]string{
			"cursor":  "cursor",
			"list_id": "listId",
		},
	},
	"twitterapi_io.get_list_members": {
		Method: "GET",
		Path:   "/twitter/list/members",
		QueryMap: map[string]string{
			"cursor":  "cursor",
			"list_id": "listId",
		},
	},
	"twitterapi_io.get_list_timeline": {
		Method: "GET",
		Path:   "/twitter/list/tweets_timeline",
		QueryMap: map[string]string{
			"cursor": "cursor",
			"listId": "listId",
		},
	},
	"twitterapi_io.get_list_tweets": {
		Method: "GET",
		Path:   "/twitter/list/tweets",
		QueryMap: map[string]string{
			"cursor":         "cursor",
			"includeReplies": "includeReplies",
			"listId":         "listId",
			"sinceTime":      "sinceTime",
			"untilTime":      "untilTime",
		},
	},
	"twitterapi_io.get_space": {
		Method: "GET",
		Path:   "/twitter/spaces/detail",
		QueryMap: map[string]string{
			"space_id": "spaceId",
		},
	},
	"twitterapi_io.get_trends": {
		Method: "GET",
		Path:   "/twitter/trends",
		QueryMap: map[string]string{
			"count": "count",
			"woeid": "woeid",
		},
	},
	"twitterapi_io.get_tweet_quotes": {
		Method: "GET",
		Path:   "/twitter/tweet/quotes",
		QueryMap: map[string]string{
			"cursor":         "cursor",
			"includeReplies": "includeReplies",
			"sinceTime":      "sinceTime",
			"tweetId":        "tweetId",
			"untilTime":      "untilTime",
		},
	},
	"twitterapi_io.get_tweet_replies": {
		Method: "GET",
		Path:   "/twitter/tweet/replies/v2",
		QueryMap: map[string]string{
			"cursor":    "cursor",
			"queryType": "queryType",
			"tweetId":   "tweetId",
		},
	},
	"twitterapi_io.get_tweet_replies_legacy": {
		Method: "GET",
		Path:   "/twitter/tweet/replies",
		QueryMap: map[string]string{
			"cursor":    "cursor",
			"sinceTime": "sinceTime",
			"tweetId":   "tweetId",
			"untilTime": "untilTime",
		},
	},
	"twitterapi_io.get_tweet_retweeters": {
		Method: "GET",
		Path:   "/twitter/tweet/retweeters",
		QueryMap: map[string]string{
			"cursor":  "cursor",
			"tweetId": "tweetId",
		},
	},
	"twitterapi_io.get_tweet_thread_context": {
		Method: "GET",
		Path:   "/twitter/tweet/thread_context",
		QueryMap: map[string]string{
			"cursor":  "cursor",
			"tweetId": "tweetId",
		},
	},
	"twitterapi_io.get_tweets": {
		Method: "GET",
		Path:   "/twitter/tweets",
		QueryMap: map[string]string{
			"tweet_ids": "tweetIds",
		},
		QueryCSV: []string{"tweet_ids"},
	},
	"twitterapi_io.get_user": {
		Method: "GET",
		Path:   "/twitter/user/info",
		QueryMap: map[string]string{
			"userName": "userName",
		},
	},
	"twitterapi_io.get_user_about": {
		Method: "GET",
		Path:   "/twitter/user_about",
		QueryMap: map[string]string{
			"userName": "userName",
		},
	},
	"twitterapi_io.get_user_follower_ids": {
		Method: "GET",
		Path:   "/twitter/user/followers_ids",
		QueryMap: map[string]string{
			"count":    "count",
			"cursor":   "cursor",
			"userId":   "userId",
			"userName": "userName",
		},
	},
	"twitterapi_io.get_user_followers": {
		Method: "GET",
		Path:   "/twitter/user/followers",
		QueryMap: map[string]string{
			"cursor":   "cursor",
			"pageSize": "pageSize",
			"userName": "userName",
		},
	},
	"twitterapi_io.get_user_followings": {
		Method: "GET",
		Path:   "/twitter/user/followings",
		QueryMap: map[string]string{
			"cursor":   "cursor",
			"pageSize": "pageSize",
			"userName": "userName",
		},
	},
	"twitterapi_io.get_user_last_tweets": {
		Method: "GET",
		Path:   "/twitter/user/last_tweets",
		QueryMap: map[string]string{
			"cursor":         "cursor",
			"includeReplies": "includeReplies",
			"userId":         "userId",
			"userName":       "userName",
		},
	},
	"twitterapi_io.get_user_mentions": {
		Method: "GET",
		Path:   "/twitter/user/mentions",
		QueryMap: map[string]string{
			"cursor":    "cursor",
			"sinceTime": "sinceTime",
			"untilTime": "untilTime",
			"userName":  "userName",
		},
	},
	"twitterapi_io.get_user_timeline": {
		Method: "GET",
		Path:   "/twitter/user/tweet_timeline",
		QueryMap: map[string]string{
			"cursor":             "cursor",
			"includeParentTweet": "includeParentTweet",
			"includeReplies":     "includeReplies",
			"userId":             "userId",
		},
	},
	"twitterapi_io.get_user_verified_followers": {
		Method: "GET",
		Path:   "/twitter/user/verifiedFollowers",
		QueryMap: map[string]string{
			"cursor":  "cursor",
			"user_id": "userId",
		},
	},
	"twitterapi_io.list_monitored_tweet_users": {
		Method: "GET",
		Path:   "/oapi/x_user_stream/get_user_to_monitor_tweet",
	},
	"twitterapi_io.list_tweet_filter_rules": {
		Method: "GET",
		Path:   "/oapi/tweet_filter/get_rules",
	},
	"twitterapi_io.remove_monitored_tweet_user": {
		Method: "POST",
		Path:   "/oapi/x_user_stream/remove_user_to_monitor_tweet",
		BodyMap: map[string]string{
			"id_for_user": "idForUser",
		},
	},
	"twitterapi_io.search_all_community_tweets": {
		Method: "GET",
		Path:   "/twitter/community/get_tweets_from_all_community",
		QueryMap: map[string]string{
			"cursor":    "cursor",
			"query":     "query",
			"queryType": "queryType",
		},
	},
	"twitterapi_io.search_users": {
		Method: "GET",
		Path:   "/twitter/user/search",
		QueryMap: map[string]string{
			"cursor": "cursor",
			"query":  "query",
		},
	},
	"twitterapi_io.update_tweet_filter_rule": {
		Method: "POST",
		Path:   "/oapi/tweet_filter/update_rule",
		BodyMap: map[string]string{
			"interval_seconds": "intervalSeconds",
			"is_effect":        "isEffect",
			"rule_id":          "ruleId",
			"tag":              "tag",
			"value":            "value",
		},
	},
}

type TwitterapiIoExecutor struct {
	client  *http.Client
	baseURL string
}

func NewTwitterapiIoExecutor() *TwitterapiIoExecutor {
	return &TwitterapiIoExecutor{client: http.DefaultClient, baseURL: twitterapiioAPIBaseURL}
}

func (e *TwitterapiIoExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	route, ok := twitterapiioRoutes[req.ActionID]
	if !ok {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	secret, err := providers.ProviderAPIKey(req.Credentials, "twitterapi_io", true)
	if err != nil {
		return nil, err
	}

	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	for _, field := range twitterapiioRequiredFields[req.ActionID] {
		if err := twitterapiioRequireField(input, field); err != nil {
			return nil, err
		}
	}
	for _, field := range route.ExtraRequired {
		if err := twitterapiioRequireField(input, field); err != nil {
			return nil, err
		}
	}

	path := route.Path
	for _, key := range route.PathKeys {
		value, err := twitterapiioPathValue(input, key)
		if err != nil {
			return nil, err
		}
		path = strings.ReplaceAll(path, "{"+key+"}", value)
	}
	for segment, key := range route.PathMap {
		value, err := twitterapiioPathValue(input, key)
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
	headers := map[string]string{"accept": "application/json", "x-api-key": "" + secret}

	body, err := twitterapiioBuildBody(input, route, secret)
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
		return nil, providers.ProviderRedactError(twitterapiioStatusError(status, providers.ProviderJSONErrorMessage(raw, "message", "error", "detail", "error_description", "title")), secret)
	}
	if parseErr != nil {
		if len(strings.TrimSpace(string(raw))) == 0 {
			return map[string]any{}, nil
		}
		return nil, providers.ProviderRedactError(contract.Errorf(contract.ErrProviderRequest, "twitterapi_io"+" returned invalid JSON."), secret)
	}
	if route.OutputKey != "" {
		record, ok := payload.(map[string]any)
		if !ok {
			return nil, providers.ProviderRedactError(providers.ProviderStatusError(http.StatusBadGateway, "twitterapi_io"+" returned invalid JSON."), secret)
		}
		payload = record[route.OutputKey]
	}

	return payload, nil
}

func twitterapiioBuildBody(input map[string]any, route TwitterapiIoRoute, secret string) (any, error) {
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

func twitterapiioRequireField(input map[string]any, name string) error {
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

func twitterapiioPathValue(input map[string]any, name string) (string, error) {
	if err := twitterapiioRequireField(input, name); err != nil {
		return "", err
	}
	return strings.ReplaceAll(url.QueryEscape(providers.ProviderStringValue(input[name])), "+", "%20"), nil
}

func twitterapiioStatusError(status int, message string) error {
	if status == http.StatusTooManyRequests {
		return &contract.RuntimeError{Code: "rate_limited", Status: status, Message: message}
	}
	if status == http.StatusBadRequest || status == http.StatusNotFound || status == http.StatusConflict || status == http.StatusUnprocessableEntity {
		return contract.Errorf(contract.ErrInvalidInput, "%s", message)
	}
	return providers.ProviderStatusError(status, message)
}
