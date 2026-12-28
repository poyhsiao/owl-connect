package productivity

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const esaAPIBaseURL = "https://api.esa.io"

type EsaRoute struct {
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

var esaRequiredFields = map[string][]string{
	"esa.append_post":              []string{"teamName", "postNumber", "content"},
	"esa.archive_post":             []string{"teamName", "postNumber"},
	"esa.create_comment":           []string{"teamName", "postNumber", "bodyMd"},
	"esa.create_post":              []string{"teamName", "name"},
	"esa.delete_comment":           nil,
	"esa.duplicate_post":           []string{"teamName", "postNumber"},
	"esa.get_all_category_paths":   []string{"teamName"},
	"esa.get_attachment":           []string{"teamName", "url"},
	"esa.get_categories":           []string{"teamName", "select"},
	"esa.get_comment":              []string{"teamName", "commentId"},
	"esa.get_markdown_syntax_help": nil,
	"esa.get_post":                 []string{"teamName", "postNumber"},
	"esa.get_post_backlinks":       []string{"teamName", "postNumber"},
	"esa.get_post_comments":        []string{"teamName", "postNumber"},
	"esa.get_post_summary_prompt":  nil,
	"esa.get_search_options_help":  nil,
	"esa.get_team_comments":        []string{"teamName"},
	"esa.get_team_members":         []string{"teamName"},
	"esa.get_team_stats":           nil,
	"esa.get_team_tags":            []string{"teamName"},
	"esa.get_teams":                nil,
	"esa.get_top_categories":       nil,
	"esa.list_recent_posts":        []string{"teamName"},
	"esa.prepend_post":             []string{"teamName", "postNumber", "content"},
	"esa.rollback_post_revision":   []string{"teamName", "postNumber", "revisionNumber"},
	"esa.search_help":              []string{"query"},
	"esa.search_posts":             []string{"teamName", "query"},
	"esa.ship_post":                nil,
	"esa.update_comment":           []string{"teamName", "commentId", "bodyMd"},
	"esa.update_post":              []string{"teamName", "postNumber"},
}

var esaRoutes = map[string]EsaRoute{
	"esa.append_post": {
		Method: "POST",
		Path:   "/v1/teams/{teamName}/posts/{postNumber}/append",
		PathMap: map[string]string{
			"{postNumber}": "postNumber",
			"{teamName}":   "teamName",
		},
		Body:          []string{"content", "wip", "message"},
		ExtraRequired: []string{"teamName"},
	},
	"esa.archive_post": {
		Method: "POST",
		Path:   "/v1/teams/{teamName}/posts/{postNumber}/archive",
		PathMap: map[string]string{
			"{postNumber}": "postNumber",
			"{teamName}":   "teamName",
		},
		Body:          []string{"message"},
		ExtraRequired: []string{"teamName"},
	},
	"esa.create_comment": {
		Method: "POST",
		Path:   "/v1/teams/{teamName}/posts/{postNumber}/comments",
		PathMap: map[string]string{
			"{postNumber}": "postNumber",
			"{teamName}":   "teamName",
		},
		Body:          []string{"bodyMd", "user"},
		ExtraRequired: []string{"teamName"},
	},
	"esa.create_post": {
		Method: "POST",
		Path:   "/v1/teams/{teamName}/posts",
		PathMap: map[string]string{
			"{teamName}": "teamName",
		},
		Body:          []string{"name", "bodyMd", "tags", "category", "wip", "message"},
		ExtraRequired: []string{"teamName"},
	},
	"esa.delete_comment": {
		Method: "DELETE",
		Path:   "/v1/teams/{teamName}/comments/{commentId}",
		PathMap: map[string]string{
			"{commentId}": "commentId",
			"{teamName}":  "teamName",
		},
		ExtraRequired: []string{"commentId", "teamName"},
	},
	"esa.duplicate_post": {
		Method: "POST",
		Path:   "/v1/teams/{teamName}/posts/{postNumber}/duplicate",
		PathMap: map[string]string{
			"{postNumber}": "postNumber",
			"{teamName}":   "teamName",
		},
		Body:          []string{"targetTeamName"},
		ExtraRequired: []string{"teamName"},
	},
	"esa.get_all_category_paths": {
		Method: "GET",
		Path:   "/v1/teams/{teamName}/categories/paths",
		PathMap: map[string]string{
			"{teamName}": "teamName",
		},
		Query: []string{"prefix", "suffix", "match", "exactMatch", "page", "perPage"},
		QueryMap: map[string]string{
			"per_page": "perPage",
		},
		ExtraRequired: []string{"teamName"},
	},
	"esa.get_attachment": {
		Method: "GET",
		Path:   "/v1/teams/{teamName}/attachments",
		PathMap: map[string]string{
			"{teamName}": "teamName",
		},
		Query:         []string{"url", "forceSignedUrl"},
		ExtraRequired: []string{"url", "teamName"},
	},
	"esa.get_categories": {
		Method: "GET",
		Path:   "/v1/teams/{teamName}/categories",
		PathMap: map[string]string{
			"{teamName}": "teamName",
		},
		Query: []string{"select", "include", "descendantPosts", "page", "perPage"},
		QueryMap: map[string]string{
			"per_page": "perPage",
		},
		ExtraRequired: []string{"teamName"},
	},
	"esa.get_comment": {
		Method: "GET",
		Path:   "/v1/teams/{teamName}/comments/{commentId}",
		PathMap: map[string]string{
			"{commentId}": "commentId",
			"{teamName}":  "teamName",
		},
		Query:         []string{"include"},
		ExtraRequired: []string{"teamName"},
	},
	"esa.get_markdown_syntax_help": {
		Method: "GET",
		Path:   "/v1/syntax",
	},
	"esa.get_post": {
		Method: "GET",
		Path:   "/v1/teams/{teamName}/posts/{postNumber}",
		PathMap: map[string]string{
			"{postNumber}": "postNumber",
			"{teamName}":   "teamName",
		},
		Query:         []string{"truncate"},
		ExtraRequired: []string{"teamName"},
	},
	"esa.get_post_backlinks": {
		Method: "GET",
		Path:   "/v1/teams/{teamName}/posts/{postNumber}/backlinks",
		PathMap: map[string]string{
			"{postNumber}": "postNumber",
			"{teamName}":   "teamName",
		},
		Query: []string{"page", "perPage"},
		QueryMap: map[string]string{
			"per_page": "perPage",
		},
		ExtraRequired: []string{"teamName"},
	},
	"esa.get_post_comments": {
		Method: "GET",
		Path:   "/v1/teams/{teamName}/posts/{postNumber}/comments",
		PathMap: map[string]string{
			"{postNumber}": "postNumber",
			"{teamName}":   "teamName",
		},
		Query: []string{"page", "perPage"},
		QueryMap: map[string]string{
			"per_page": "perPage",
		},
		ExtraRequired: []string{"teamName"},
	},
	"esa.get_post_summary_prompt": {
		Method: "GET",
		Path:   "/v1/teams/{teamName}/posts/{postNumber}/summary_prompt",
		PathMap: map[string]string{
			"{postNumber}": "postNumber",
			"{teamName}":   "teamName",
		},
		ExtraRequired: []string{"postNumber", "teamName"},
	},
	"esa.get_search_options_help": {
		Method: "GET",
		Path:   "/v1/search/options",
	},
	"esa.get_team_comments": {
		Method: "GET",
		Path:   "/v1/teams/{teamName}/comments",
		PathMap: map[string]string{
			"{teamName}": "teamName",
		},
		Query: []string{"page", "perPage"},
		QueryMap: map[string]string{
			"per_page": "perPage",
		},
		ExtraRequired: []string{"teamName"},
	},
	"esa.get_team_members": {
		Method: "GET",
		Path:   "/v1/teams/{teamName}/members",
		PathMap: map[string]string{
			"{teamName}": "teamName",
		},
		Query: []string{"sort", "order", "page", "perPage"},
		QueryMap: map[string]string{
			"per_page": "perPage",
		},
		ExtraRequired: []string{"teamName"},
	},
	"esa.get_team_stats": {
		Method: "GET",
		Path:   "/v1/teams/{teamName}/stats",
		PathMap: map[string]string{
			"{teamName}": "teamName",
		},
		ExtraRequired: []string{"teamName"},
	},
	"esa.get_team_tags": {
		Method: "GET",
		Path:   "/v1/teams/{teamName}/tags",
		PathMap: map[string]string{
			"{teamName}": "teamName",
		},
		Query: []string{"page", "perPage"},
		QueryMap: map[string]string{
			"per_page": "perPage",
		},
		ExtraRequired: []string{"teamName"},
	},
	"esa.get_teams": {
		Method: "GET",
		Path:   "/v1/teams",
		Query:  []string{"role", "page", "perPage"},
		QueryMap: map[string]string{
			"per_page": "perPage",
		},
	},
	"esa.get_top_categories": {
		Method: "GET",
		Path:   "/v1/teams/{teamName}/categories/top",
		PathMap: map[string]string{
			"{teamName}": "teamName",
		},
		ExtraRequired: []string{"teamName"},
	},
	"esa.list_recent_posts": {
		Method: "GET",
		Path:   "/v1/teams/{teamName}/posts",
		PathMap: map[string]string{
			"{teamName}": "teamName",
		},
		Query: []string{"page", "perPage"},
		QueryMap: map[string]string{
			"per_page": "perPage",
		},
		ExtraRequired: []string{"teamName"},
	},
	"esa.prepend_post": {
		Method: "POST",
		Path:   "/v1/teams/{teamName}/posts/{postNumber}/prepend",
		PathMap: map[string]string{
			"{postNumber}": "postNumber",
			"{teamName}":   "teamName",
		},
		Body:          []string{"content", "wip", "message"},
		ExtraRequired: []string{"teamName"},
	},
	"esa.rollback_post_revision": {
		Method: "POST",
		Path:   "/v1/teams/{teamName}/posts/{postNumber}/revisions/{revisionNumber}/rollback",
		PathMap: map[string]string{
			"{postNumber}":     "postNumber",
			"{revisionNumber}": "revisionNumber",
			"{teamName}":       "teamName",
		},
		Body:          []string{"wip", "message"},
		ExtraRequired: []string{"teamName"},
	},
	"esa.search_help": {
		Method: "GET",
		Path:   "/v1/teams/search",
		Query:  []string{"query", "page", "perPage"},
		QueryMap: map[string]string{
			"per_page": "perPage",
		},
	},
	"esa.search_posts": {
		Method: "GET",
		Path:   "/v1/teams/{teamName}/posts",
		PathMap: map[string]string{
			"{teamName}": "teamName",
		},
		Query: []string{"query", "sort", "order", "page", "perPage"},
		QueryMap: map[string]string{
			"per_page": "perPage",
		},
		ExtraRequired: []string{"teamName"},
	},
	"esa.ship_post": {
		Method: "POST",
		Path:   "/v1/teams/{teamName}/posts/{postNumber}/ship",
		PathMap: map[string]string{
			"{postNumber}": "postNumber",
			"{teamName}":   "teamName",
		},
		ExtraRequired: []string{"postNumber", "teamName"},
	},
	"esa.update_comment": {
		Method: "PATCH",
		Path:   "/v1/teams/{teamName}/comments/{commentId}",
		PathMap: map[string]string{
			"{commentId}": "commentId",
			"{teamName}":  "teamName",
		},
		Body:          []string{"bodyMd", "user"},
		ExtraRequired: []string{"teamName"},
	},
	"esa.update_post": {
		Method: "PATCH",
		Path:   "/v1/teams/{teamName}/posts/{postNumber}",
		PathMap: map[string]string{
			"{postNumber}": "postNumber",
			"{teamName}":   "teamName",
		},
		Body:          []string{"name", "bodyMd", "tags", "category", "wip", "message", "originalRevision"},
		ExtraRequired: []string{"teamName"},
	},
}

type EsaExecutor struct {
	client  *http.Client
	baseURL string
}

func NewEsaExecutor() *EsaExecutor {
	return &EsaExecutor{client: http.DefaultClient, baseURL: esaAPIBaseURL}
}

func (e *EsaExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	route, ok := esaRoutes[req.ActionID]
	if !ok {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	secret, tokenType, _, err := providers.ProviderOAuthCredential(req.Credentials, "esa")
	if err != nil {
		return nil, err
	}

	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	for _, field := range esaRequiredFields[req.ActionID] {
		if err := esaRequireField(input, field); err != nil {
			return nil, err
		}
	}
	for _, field := range route.ExtraRequired {
		if err := esaRequireField(input, field); err != nil {
			return nil, err
		}
	}

	path := route.Path

	for _, key := range route.PathKeys {
		value, err := esaPathValue(input, key)
		if err != nil {
			return nil, err
		}
		path = strings.ReplaceAll(path, "{"+key+"}", value)
	}
	for segment, key := range route.PathMap {
		value, err := esaPathValue(input, key)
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

	body, err := esaBuildBody(input, route, secret)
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
		return nil, providers.ProviderRedactError(esaStatusError(status, providers.ProviderJSONErrorMessage(raw, "message", "error", "detail", "error_description", "title")), secret)
	}
	if parseErr != nil {
		if len(strings.TrimSpace(string(raw))) == 0 {
			return map[string]any{}, nil
		}
		return nil, providers.ProviderRedactError(contract.Errorf(contract.ErrProviderRequest, "esa"+" returned invalid JSON."), secret)
	}
	if route.OutputKey != "" {
		record, ok := payload.(map[string]any)
		if !ok {
			return nil, providers.ProviderRedactError(providers.ProviderStatusError(http.StatusBadGateway, "esa"+" returned invalid JSON."), secret)
		}
		payload = record[route.OutputKey]
	}

	return payload, nil
}

func esaBuildBody(input map[string]any, route EsaRoute, secret string) (any, error) {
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

func esaRequireField(input map[string]any, name string) error {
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

func esaPathValue(input map[string]any, name string) (string, error) {
	if err := esaRequireField(input, name); err != nil {
		return "", err
	}
	return strings.ReplaceAll(url.QueryEscape(providers.ProviderStringValue(input[name])), "+", "%20"), nil
}

func esaStatusError(status int, message string) error {
	if status == http.StatusTooManyRequests {
		return &contract.RuntimeError{Code: "rate_limited", Status: status, Message: message}
	}
	if status == http.StatusBadRequest || status == http.StatusNotFound || status == http.StatusConflict || status == http.StatusUnprocessableEntity {
		return contract.Errorf(contract.ErrInvalidInput, "%s", message)
	}
	return providers.ProviderStatusError(status, message)
}
