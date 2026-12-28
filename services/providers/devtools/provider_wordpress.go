package devtools

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const wordpressAPIBaseURL = "https://public-api.wordpress.com/wp/v2"

type WordpressRoute struct {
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

var wordpressRequiredFields = map[string][]string{
	"wordpress.create_category":  []string{"name"},
	"wordpress.create_comment":   []string{"post", "content"},
	"wordpress.create_page":      nil,
	"wordpress.create_post":      nil,
	"wordpress.create_tag":       []string{"name"},
	"wordpress.delete_category":  []string{"id"},
	"wordpress.delete_comment":   []string{"id"},
	"wordpress.delete_media":     []string{"id"},
	"wordpress.delete_page":      []string{"id"},
	"wordpress.delete_post":      []string{"id"},
	"wordpress.delete_tag":       []string{"id"},
	"wordpress.get_category":     []string{"id"},
	"wordpress.get_comment":      []string{"id"},
	"wordpress.get_current_user": nil,
	"wordpress.get_media":        []string{"id"},
	"wordpress.get_page":         []string{"id"},
	"wordpress.get_post":         []string{"id"},
	"wordpress.get_tag":          []string{"id"},
	"wordpress.get_user":         []string{"id"},
	"wordpress.list_categories":  nil,
	"wordpress.list_comments":    nil,
	"wordpress.list_media":       nil,
	"wordpress.list_pages":       nil,
	"wordpress.list_posts":       nil,
	"wordpress.list_tags":        nil,
	"wordpress.list_users":       nil,
	"wordpress.search":           nil,
	"wordpress.update_category":  []string{"id"},
	"wordpress.update_comment":   []string{"id"},
	"wordpress.update_media":     []string{"id"},
	"wordpress.update_page":      []string{"id"},
	"wordpress.update_post":      []string{"id"},
	"wordpress.update_tag":       []string{"id"},
	"wordpress.upload_media":     []string{"fileUrl"},
}

var wordpressRoutes = map[string]WordpressRoute{
	"wordpress.create_category": {
		Method: "POST",
		Path:   "/categories",
		Body:   []string{"name", "description", "slug", "parent"},
	},
	"wordpress.create_comment": {
		Method: "POST",
		Path:   "/comments",
		Body:   []string{"post", "content", "author", "author_email", "author_name", "parent", "status"},
	},
	"wordpress.create_page": {
		Method: "POST",
		Path:   "/pages",
		Body:   []string{"date", "slug", "status", "title", "content", "excerpt", "parent", "menu_order", "meta"},
	},
	"wordpress.create_post": {
		Method: "POST",
		Path:   "/posts",
		Body:   []string{"date", "slug", "status", "title", "content", "excerpt", "author", "featured_media", "comment_status", "meta"},
	},
	"wordpress.create_tag": {
		Method: "POST",
		Path:   "/tags",
		Body:   []string{"name", "description", "slug"},
	},
	"wordpress.delete_category": {
		Method: "DELETE",
		Path:   "/categories/{id}",
		PathMap: map[string]string{
			"{id}": "id",
		},
		Query:         []string{"force"},
		ExtraRequired: []string{"id"},
	},
	"wordpress.delete_comment": {
		Method: "DELETE",
		Path:   "/comments/{id}",
		PathMap: map[string]string{
			"{id}": "id",
		},
		Query:         []string{"force"},
		ExtraRequired: []string{"id"},
	},
	"wordpress.delete_media": {
		Method: "DELETE",
		Path:   "/media/{id}",
		PathMap: map[string]string{
			"{id}": "id",
		},
		Query:         []string{"force"},
		ExtraRequired: []string{"id"},
	},
	"wordpress.delete_page": {
		Method: "DELETE",
		Path:   "/pages/{id}",
		PathMap: map[string]string{
			"{id}": "id",
		},
		Query:         []string{"force"},
		ExtraRequired: []string{"id"},
	},
	"wordpress.delete_post": {
		Method: "DELETE",
		Path:   "/posts/{id}",
		PathMap: map[string]string{
			"{id}": "id",
		},
		Query:         []string{"force"},
		ExtraRequired: []string{"id"},
	},
	"wordpress.delete_tag": {
		Method: "DELETE",
		Path:   "/tags/{id}",
		PathMap: map[string]string{
			"{id}": "id",
		},
		Query:         []string{"force"},
		ExtraRequired: []string{"id"},
	},
	"wordpress.get_category": {
		Method: "GET",
		Path:   "/categories/{id}",
		PathMap: map[string]string{
			"{id}": "id",
		},
		Query:         []string{"context", "password"},
		ExtraRequired: []string{"id"},
	},
	"wordpress.get_comment": {
		Method: "GET",
		Path:   "/comments/{id}",
		PathMap: map[string]string{
			"{id}": "id",
		},
		Query:         []string{"context", "password"},
		ExtraRequired: []string{"id"},
	},
	"wordpress.get_current_user": {
		Method: "GET",
		Path:   "/users/me",
	},
	"wordpress.get_media": {
		Method: "GET",
		Path:   "/media/{id}",
		PathMap: map[string]string{
			"{id}": "id",
		},
		Query:         []string{"context", "password"},
		ExtraRequired: []string{"id"},
	},
	"wordpress.get_page": {
		Method: "GET",
		Path:   "/pages/{id}",
		PathMap: map[string]string{
			"{id}": "id",
		},
		Query:         []string{"context", "password"},
		ExtraRequired: []string{"id"},
	},
	"wordpress.get_post": {
		Method: "GET",
		Path:   "/posts/{id}",
		PathMap: map[string]string{
			"{id}": "id",
		},
		Query:         []string{"context", "password"},
		ExtraRequired: []string{"id"},
	},
	"wordpress.get_tag": {
		Method: "GET",
		Path:   "/tags/{id}",
		PathMap: map[string]string{
			"{id}": "id",
		},
		Query:         []string{"context", "password"},
		ExtraRequired: []string{"id"},
	},
	"wordpress.get_user": {
		Method: "GET",
		Path:   "/users/{id}",
		PathMap: map[string]string{
			"{id}": "id",
		},
		Query:         []string{"context", "password"},
		ExtraRequired: []string{"id"},
	},
	"wordpress.list_categories": {
		Method: "GET",
		Path:   "/categories",
		Query:  []string{"page", "per_page", "search", "status", "context", "order", "orderby", "include", "exclude", "author", "parent", "slug"},
	},
	"wordpress.list_comments": {
		Method: "GET",
		Path:   "/comments",
		Query:  []string{"page", "per_page", "search", "status", "context", "order", "orderby", "include", "exclude", "author", "parent", "slug"},
	},
	"wordpress.list_media": {
		Method: "GET",
		Path:   "/media",
		Query:  []string{"page", "per_page", "search", "status", "context", "order", "orderby", "include", "exclude", "author", "parent", "slug"},
	},
	"wordpress.list_pages": {
		Method: "GET",
		Path:   "/pages",
		Query:  []string{"page", "per_page", "search", "status", "context", "order", "orderby", "include", "exclude", "author", "parent", "slug"},
	},
	"wordpress.list_posts": {
		Method: "GET",
		Path:   "/posts",
		Query:  []string{"page", "per_page", "search", "status", "context", "order", "orderby", "include", "exclude", "author", "parent", "slug"},
	},
	"wordpress.list_tags": {
		Method: "GET",
		Path:   "/tags",
		Query:  []string{"page", "per_page", "search", "status", "context", "order", "orderby", "include", "exclude", "author", "parent", "slug"},
	},
	"wordpress.list_users": {
		Method: "GET",
		Path:   "/users",
		Query:  []string{"page", "per_page", "search", "status", "context", "order", "orderby", "include", "exclude", "author", "parent", "slug"},
	},
	"wordpress.search": {
		Method: "GET",
		Path:   "/search",
		QueryMap: map[string]string{
			"context": "context",
			"exclude": "exclude",
			"include": "include",
			"page":    "page",
			"perPage": "per_page",
			"search":  "search",
			"subtype": "subtype",
			"type":    "type",
		},
		QueryCSV: []string{"include", "exclude"},
	},
	"wordpress.update_category": {
		Method: "POST",
		Path:   "/categories/{id}",
		PathMap: map[string]string{
			"{id}": "id",
		},
		Body:          []string{"date", "date_gmt", "slug", "status", "title", "content", "excerpt", "author", "featured_media", "comment_status", "ping_status", "password", "meta", "description", "name", "parent", "email", "roles"},
		ExtraRequired: []string{"id"},
	},
	"wordpress.update_comment": {
		Method: "POST",
		Path:   "/comments/{id}",
		PathMap: map[string]string{
			"{id}": "id",
		},
		Body:          []string{"date", "date_gmt", "slug", "status", "title", "content", "excerpt", "author", "featured_media", "comment_status", "ping_status", "password", "meta", "description", "name", "parent", "email", "roles"},
		ExtraRequired: []string{"id"},
	},
	"wordpress.update_media": {
		Method: "POST",
		Path:   "/media/{id}",
		PathMap: map[string]string{
			"{id}": "id",
		},
		Body:          []string{"date", "date_gmt", "slug", "status", "title", "content", "excerpt", "author", "featured_media", "comment_status", "ping_status", "password", "meta", "description", "name", "parent", "email", "roles"},
		ExtraRequired: []string{"id"},
	},
	"wordpress.update_page": {
		Method: "POST",
		Path:   "/pages/{id}",
		PathMap: map[string]string{
			"{id}": "id",
		},
		Body:          []string{"date", "date_gmt", "slug", "status", "title", "content", "excerpt", "author", "featured_media", "comment_status", "ping_status", "password", "meta", "description", "name", "parent", "email", "roles"},
		ExtraRequired: []string{"id"},
	},
	"wordpress.update_post": {
		Method: "POST",
		Path:   "/posts/{id}",
		PathMap: map[string]string{
			"{id}": "id",
		},
		Body:          []string{"date", "date_gmt", "slug", "status", "title", "content", "excerpt", "author", "featured_media", "comment_status", "ping_status", "password", "meta", "description", "name", "parent", "email", "roles"},
		ExtraRequired: []string{"id"},
	},
	"wordpress.update_tag": {
		Method: "POST",
		Path:   "/tags/{id}",
		PathMap: map[string]string{
			"{id}": "id",
		},
		Body:          []string{"date", "date_gmt", "slug", "status", "title", "content", "excerpt", "author", "featured_media", "comment_status", "ping_status", "password", "meta", "description", "name", "parent", "email", "roles"},
		ExtraRequired: []string{"id"},
	},
	"wordpress.upload_media": {
		Method: "POST",
		Path:   "/media",
		Body:   []string{"fileUrl", "fileName", "mimeType", "title", "alt_text", "caption", "description", "post"},
	},
}

type WordpressExecutor struct {
	client   *http.Client
	baseURL  string
	tokenURL string
}

func NewWordpressExecutor() *WordpressExecutor {
	return &WordpressExecutor{client: http.DefaultClient, baseURL: wordpressAPIBaseURL, tokenURL: "https://public-api.wordpress.com/oauth2/token"}
}

func (e *WordpressExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	route, ok := wordpressRoutes[req.ActionID]
	if !ok {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	credential, err := providers.ReadOAuth2Credential(req.Credentials, "WordPress")
	if err != nil {
		return nil, err
	}
	secrets := credential.Secrets()
	tokenEndpoint := "https://public-api.wordpress.com/oauth2/token"
	if credential.TokenURL != "" {
		tokenEndpoint = credential.TokenURL
	}
	token, err := providers.OAuth2AccessToken(ctx, e.client, "WordPress", providers.OAuth2TokenExchange{
		URL:        tokenEndpoint,
		AuthMethod: "form",
		GrantType:  "client_credentials",
	}, credential)
	if err != nil {
		return nil, err
	}

	oauthValues := map[string]string{}
	for k, v := range credential.Extra {
		if text, ok := v.(string); ok {
			oauthValues[k] = text
		}
	}
	for _, key := range []string{"values", "metadata"} {
		if nested, ok := credential.Extra[key].(map[string]any); ok {
			for k, v := range nested {
				if text, ok := v.(string); ok {
					oauthValues[k] = text
				}
			}
		}
	}
	wpBase := wordpressBaseURL(e.baseURL, oauthValues)

	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	for _, field := range wordpressRequiredFields[req.ActionID] {
		if err := wordpressRequireField(input, field); err != nil {
			return nil, err
		}
	}
	for _, field := range route.ExtraRequired {
		if err := wordpressRequireField(input, field); err != nil {
			return nil, err
		}
	}

	path := route.Path

	for _, key := range route.PathKeys {
		value, err := wordpressPathValue(input, key)
		if err != nil {
			return nil, err
		}
		path = strings.ReplaceAll(path, "{"+key+"}", value)
	}
	for segment, key := range route.PathMap {
		value, err := wordpressPathValue(input, key)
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
	target := strings.TrimRight(wpBase, "/") + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	method := route.Method
	if method == "" {
		method = http.MethodGet
	}
	headers := map[string]string{"accept": "application/json", "authorization": "Bearer " + token}

	body, err := wordpressBuildBody(input, route)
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
		return nil, providers.ProviderRedactAll(providers.ProviderUpstreamError(raw, status, "", "WordPress"), secrets...)
	}
	if parseErr != nil {
		if len(strings.TrimSpace(string(raw))) == 0 {
			return map[string]any{}, nil
		}
		return nil, providers.ProviderRedactAll(contract.Errorf(contract.ErrProviderRequest, "WordPress"+" returned invalid JSON."), secrets...)
	}
	if route.OutputKey != "" {
		record, ok := payload.(map[string]any)
		if !ok {
			return nil, providers.ProviderRedactAll(providers.ProviderStatusError(http.StatusBadGateway, "WordPress"+" returned invalid JSON."), secrets...)
		}
		payload = record[route.OutputKey]
	}

	return payload, nil
}

func wordpressBuildBody(input map[string]any, route WordpressRoute) (any, error) {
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

func wordpressRequireField(input map[string]any, name string) error {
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

func wordpressPathValue(input map[string]any, name string) (string, error) {
	if err := wordpressRequireField(input, name); err != nil {
		return "", err
	}
	return strings.ReplaceAll(url.QueryEscape(providers.ProviderStringValue(input[name])), "+", "%20"), nil
}

func wordpressBaseURL(fallback string, values map[string]string) string {
	if base := strings.TrimSpace(values["apiBaseUrl"]); base != "" {
		return strings.TrimRight(base, "/")
	}
	site := strings.TrimSpace(values["siteUrl"])
	if site == "" {
		return strings.TrimRight(fallback, "/")
	}
	site = strings.TrimRight(site, "/")
	for _, suffix := range []string{"/wp-json/wp/v2", "/wp-json"} {
		if strings.HasSuffix(strings.ToLower(site), suffix) {
			site = strings.TrimRight(site[:len(site)-len(suffix)], "/")
			break
		}
	}
	return site + "/wp-json/wp/v2"
}
