package ai

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const search1apiAPIBaseURL = "https://api.search1api.com"

type Search1APIRoute struct {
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

var search1apiRequiredFields = map[string][]string{
	"search1api.ask":           []string{"query"},
	"search1api.crawl":         []string{"url"},
	"search1api.crawl_batch":   []string{"requests"},
	"search1api.deepcrawl":     []string{"url"},
	"search1api.extract":       []string{"url"},
	"search1api.feedback":      []string{"message"},
	"search1api.get_deepcrawl": []string{"taskId"},
	"search1api.health":        nil,
	"search1api.news":          []string{"query"},
	"search1api.news_batch":    []string{"requests"},
	"search1api.screenshot":    []string{"url"},
	"search1api.search":        []string{"query"},
	"search1api.search_batch":  []string{"requests"},
	"search1api.sitemap":       []string{"url"},
	"search1api.trending":      []string{"search_service"},
	"search1api.usage":         nil,
}

var search1apiRoutes = map[string]Search1APIRoute{
	"search1api.ask": {
		Method: "POST",
		Path:   "/ask",
	},
	"search1api.crawl": {
		Method: "POST",
		Path:   "/crawl",
	},
	"search1api.crawl_batch": {
		Method:     "POST",
		Path:       "/crawl",
		BodyObject: "requests",
	},
	"search1api.deepcrawl": {
		Method: "POST",
		Path:   "/deepcrawl",
	},
	"search1api.extract": {
		Method: "POST",
		Path:   "/extract",
	},
	"search1api.feedback": {
		Method: "POST",
		Path:   "/feedback",
	},
	"search1api.get_deepcrawl": {
		Method: "GET",
		Path:   "/deepcrawl/status/{taskId}",
		PathMap: map[string]string{
			"{taskId}": "taskId",
		},
		Query: []string{"taskId"},
	},
	"search1api.health": {
		Method: "GET",
		Path:   "/health",
	},
	"search1api.news": {
		Method: "POST",
		Path:   "/news",
	},
	"search1api.news_batch": {
		Method:     "POST",
		Path:       "/news",
		BodyObject: "requests",
	},
	"search1api.screenshot": {
		Method: "POST",
		Path:   "/screenshot",
	},
	"search1api.search": {
		Method: "POST",
		Path:   "/search",
	},
	"search1api.search_batch": {
		Method:     "POST",
		Path:       "/search",
		BodyObject: "requests",
	},
	"search1api.sitemap": {
		Method: "POST",
		Path:   "/sitemap",
	},
	"search1api.trending": {
		Method: "POST",
		Path:   "/trending",
	},
	"search1api.usage": {
		Method: "GET",
		Path:   "/usage",
		Query:  []string{"period"},
	},
}

type Search1APIExecutor struct {
	client  *http.Client
	baseURL string
}

func NewSearch1APIExecutor() *Search1APIExecutor {
	return &Search1APIExecutor{client: http.DefaultClient, baseURL: search1apiAPIBaseURL}
}

func (e *Search1APIExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	route, ok := search1apiRoutes[req.ActionID]
	if !ok {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	credential, err := providers.ReadOAuth2Credential(req.Credentials, "Search1API")
	if err != nil {
		return nil, err
	}
	secrets := credential.Secrets()
	tokenEndpoint := ""
	if credential.TokenURL != "" {
		tokenEndpoint = credential.TokenURL
	}
	token, err := providers.OAuth2AccessToken(ctx, e.client, "Search1API", providers.OAuth2TokenExchange{
		URL: tokenEndpoint,
	}, credential)
	if err != nil {
		return nil, err
	}

	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	for _, field := range search1apiRequiredFields[req.ActionID] {
		if err := search1apiRequireField(input, field); err != nil {
			return nil, err
		}
	}
	for _, field := range route.ExtraRequired {
		if err := search1apiRequireField(input, field); err != nil {
			return nil, err
		}
	}

	path := route.Path

	for _, key := range route.PathKeys {
		value, err := search1apiPathValue(input, key)
		if err != nil {
			return nil, err
		}
		path = strings.ReplaceAll(path, "{"+key+"}", value)
	}
	for segment, key := range route.PathMap {
		value, err := search1apiPathValue(input, key)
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

	body, err := search1apiBuildBody(input, route)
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
		return nil, providers.ProviderRedactAll(providers.ProviderUpstreamError(raw, status, "", "Search1API"), secrets...)
	}
	if parseErr != nil {
		if len(strings.TrimSpace(string(raw))) == 0 {
			return map[string]any{}, nil
		}
		return nil, providers.ProviderRedactAll(contract.Errorf(contract.ErrProviderRequest, "Search1API"+" returned invalid JSON."), secrets...)
	}
	if route.OutputKey != "" {
		record, ok := payload.(map[string]any)
		if !ok {
			return nil, providers.ProviderRedactAll(providers.ProviderStatusError(http.StatusBadGateway, "Search1API"+" returned invalid JSON."), secrets...)
		}
		payload = record[route.OutputKey]
	}

	return payload, nil
}

func search1apiBuildBody(input map[string]any, route Search1APIRoute) (any, error) {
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

func search1apiRequireField(input map[string]any, name string) error {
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

func search1apiPathValue(input map[string]any, name string) (string, error) {
	if err := search1apiRequireField(input, name); err != nil {
		return "", err
	}
	return strings.ReplaceAll(url.QueryEscape(providers.ProviderStringValue(input[name])), "+", "%20"), nil
}
