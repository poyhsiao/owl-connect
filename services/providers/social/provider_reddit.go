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

const redditAPIBaseURL = "https://oauth.reddit.com"

type RedditRoute struct {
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

var redditRequiredFields = map[string][]string{
	"reddit.create_comment":    nil,
	"reddit.create_post":       []string{"subreddit", "title", "kind"},
	"reddit.delete_content":    nil,
	"reddit.edit_content":      nil,
	"reddit.get_me":            nil,
	"reddit.get_post_comments": []string{"postId"},
	"reddit.list_posts":        []string{"subreddit"},
	"reddit.search_posts":      []string{"query"},
}

var redditRoutes = map[string]RedditRoute{
	"reddit.create_comment": {
		Method: "POST",
		Path:   "/api/comment",
		Body:   []string{"api_type", "thing_id", "text"},
	},
	"reddit.create_post": {
		Method: "POST",
		Path:   "/api/submit",
		Body:   []string{"sr", "title", "kind", "text", "url", "flair_id", "flair_text", "nsfw", "spoiler", "sendreplies"},
	},
	"reddit.delete_content": {
		Method: "POST",
		Path:   "/api/del",
		Body:   []string{"id"},
	},
	"reddit.edit_content": {
		Method: "POST",
		Path:   "/api/editusertext",
		Body:   []string{"api_type", "thing_id", "text"},
	},
	"reddit.get_me": {
		Method: "GET",
		Path:   "/api/v1/me",
	},
	"reddit.get_post_comments": {
		Method: "GET",
		Path:   "/comments/{postId}",
		PathMap: map[string]string{
			"{postId}": "postId",
		},
		Query: []string{"sort", "limit", "depth", "raw_json"},
	},
	"reddit.list_posts": {
		Method: "GET",
		Path:   "/r/{subreddit}/hot",
		PathMap: map[string]string{
			"{subreddit}": "subreddit",
		},
		Query: []string{"sort", "t", "limit", "after", "before", "count"},
	},
	"reddit.search_posts": {
		Method: "GET",
		Path:   "/search",
		Query:  []string{"q", "subreddit", "sort", "t", "limit", "after", "before", "restrict_sr"},
	},
}

type RedditExecutor struct {
	client   *http.Client
	baseURL  string
	tokenURL string
}

func NewRedditExecutor() *RedditExecutor {
	return &RedditExecutor{client: http.DefaultClient, baseURL: redditAPIBaseURL, tokenURL: "https://www.reddit.com/api/v1/access_token"}
}

func (e *RedditExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	route, ok := redditRoutes[req.ActionID]
	if !ok {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	credential, err := providers.ReadOAuth2Credential(req.Credentials, "Reddit")
	if err != nil {
		return nil, err
	}
	secrets := credential.Secrets()
	tokenEndpoint := "https://www.reddit.com/api/v1/access_token"
	if credential.TokenURL != "" {
		tokenEndpoint = credential.TokenURL
	}
	token, err := providers.OAuth2AccessToken(ctx, e.client, "Reddit", providers.OAuth2TokenExchange{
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
	for _, field := range redditRequiredFields[req.ActionID] {
		if err := redditRequireField(input, field); err != nil {
			return nil, err
		}
	}
	for _, field := range route.ExtraRequired {
		if err := redditRequireField(input, field); err != nil {
			return nil, err
		}
	}

	path := route.Path

	for _, key := range route.PathKeys {
		value, err := redditPathValue(input, key)
		if err != nil {
			return nil, err
		}
		path = strings.ReplaceAll(path, "{"+key+"}", value)
	}
	for segment, key := range route.PathMap {
		value, err := redditPathValue(input, key)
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

	body, err := redditBuildBody(input, route)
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
		return nil, providers.ProviderRedactAll(providers.ProviderUpstreamError(raw, status, "", "Reddit"), secrets...)
	}
	if parseErr != nil {
		if len(strings.TrimSpace(string(raw))) == 0 {
			return map[string]any{}, nil
		}
		return nil, providers.ProviderRedactAll(contract.Errorf(contract.ErrProviderRequest, "Reddit"+" returned invalid JSON."), secrets...)
	}
	if route.OutputKey != "" {
		record, ok := payload.(map[string]any)
		if !ok {
			return nil, providers.ProviderRedactAll(providers.ProviderStatusError(http.StatusBadGateway, "Reddit"+" returned invalid JSON."), secrets...)
		}
		payload = record[route.OutputKey]
	}

	return payload, nil
}

func redditBuildBody(input map[string]any, route RedditRoute) (any, error) {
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

func redditRequireField(input map[string]any, name string) error {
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

func redditPathValue(input map[string]any, name string) (string, error) {
	if err := redditRequireField(input, name); err != nil {
		return "", err
	}
	return strings.ReplaceAll(url.QueryEscape(providers.ProviderStringValue(input[name])), "+", "%20"), nil
}
