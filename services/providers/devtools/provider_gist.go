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

const gistAPIBaseURL = "https://api.github.com"

type GistRoute struct {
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

var gistRequiredFields = map[string][]string{
	"gist.check_gist_starred":  nil,
	"gist.create_gist":         []string{"files"},
	"gist.create_gist_comment": []string{"gistId", "body"},
	"gist.delete_gist":         nil,
	"gist.delete_gist_comment": nil,
	"gist.fork_gist":           nil,
	"gist.get_gist":            []string{"gistId"},
	"gist.get_gist_comment":    []string{"gistId", "commentId"},
	"gist.get_gist_revision":   []string{"gistId", "sha"},
	"gist.list_gist_comments":  []string{"gistId"},
	"gist.list_gist_commits":   []string{"gistId"},
	"gist.list_gist_forks":     []string{"gistId"},
	"gist.list_my_gists":       nil,
	"gist.list_public_gists":   nil,
	"gist.list_starred_gists":  nil,
	"gist.list_user_gists":     []string{"username"},
	"gist.star_gist":           nil,
	"gist.unstar_gist":         nil,
	"gist.update_gist":         []string{"gistId"},
	"gist.update_gist_comment": []string{"gistId", "commentId", "body"},
}

var gistRoutes = map[string]GistRoute{
	"gist.check_gist_starred": {
		Method: "GET",
		Path:   "/gists/{gistId}/star",
		PathMap: map[string]string{
			"{gistId}": "gistId",
		},
		ExtraRequired: []string{"gistId"},
	},
	"gist.create_gist": {
		Method: "POST",
		Path:   "/gists",
		Body:   []string{"description", "public", "files"},
	},
	"gist.create_gist_comment": {
		Method: "POST",
		Path:   "/gists/{gistId}/comments",
		PathMap: map[string]string{
			"{gistId}": "gistId",
		},
		Body: []string{"body"},
	},
	"gist.delete_gist": {
		Method: "DELETE",
		Path:   "/gists/{gistId}",
		PathMap: map[string]string{
			"{gistId}": "gistId",
		},
		ExtraRequired: []string{"gistId"},
	},
	"gist.delete_gist_comment": {
		Method: "DELETE",
		Path:   "/gists/{gistId}/comments/{commentId}",
		PathMap: map[string]string{
			"{commentId}": "commentId",
			"{gistId}":    "gistId",
		},
		ExtraRequired: []string{"gistId", "commentId"},
	},
	"gist.fork_gist": {
		Method: "POST",
		Path:   "/gists/{gistId}/forks",
		PathMap: map[string]string{
			"{gistId}": "gistId",
		},
		ExtraRequired: []string{"gistId"},
	},
	"gist.get_gist": {
		Method: "GET",
		Path:   "/gists/{gistId}",
		PathMap: map[string]string{
			"{gistId}": "gistId",
		},
	},
	"gist.get_gist_comment": {
		Method: "GET",
		Path:   "/gists/{gistId}/comments/{commentId}",
		PathMap: map[string]string{
			"{commentId}": "commentId",
			"{gistId}":    "gistId",
		},
	},
	"gist.get_gist_revision": {
		Method: "GET",
		Path:   "/gists/{gistId}/{sha}",
		PathMap: map[string]string{
			"{gistId}": "gistId",
			"{sha}":    "sha",
		},
	},
	"gist.list_gist_comments": {
		Method: "GET",
		Path:   "/gists/{gistId}/comments",
		PathMap: map[string]string{
			"{gistId}": "gistId",
		},
		Query: []string{"perPage", "page"},
		QueryMap: map[string]string{
			"per_page": "perPage",
		},
	},
	"gist.list_gist_commits": {
		Method: "GET",
		Path:   "/gists/{gistId}/commits",
		PathMap: map[string]string{
			"{gistId}": "gistId",
		},
		Query: []string{"perPage", "page"},
		QueryMap: map[string]string{
			"per_page": "perPage",
		},
	},
	"gist.list_gist_forks": {
		Method: "GET",
		Path:   "/gists/{gistId}/forks",
		PathMap: map[string]string{
			"{gistId}": "gistId",
		},
		Query: []string{"perPage", "page"},
		QueryMap: map[string]string{
			"per_page": "perPage",
		},
	},
	"gist.list_my_gists": {
		Method: "GET",
		Path:   "/gists",
		Query:  []string{"perPage", "page", "since"},
		QueryMap: map[string]string{
			"per_page": "perPage",
		},
	},
	"gist.list_public_gists": {
		Method: "GET",
		Path:   "/gists/public",
		Query:  []string{"perPage", "page", "since"},
		QueryMap: map[string]string{
			"per_page": "perPage",
		},
	},
	"gist.list_starred_gists": {
		Method: "GET",
		Path:   "/gists/starred",
		Query:  []string{"perPage", "page", "since"},
		QueryMap: map[string]string{
			"per_page": "perPage",
		},
	},
	"gist.list_user_gists": {
		Method: "GET",
		Path:   "/users/{username}/gists",
		PathMap: map[string]string{
			"{username}": "username",
		},
		Query: []string{"perPage", "page", "since"},
		QueryMap: map[string]string{
			"per_page": "perPage",
		},
	},
	"gist.star_gist": {
		Method: "PUT",
		Path:   "/gists/{gistId}/star",
		PathMap: map[string]string{
			"{gistId}": "gistId",
		},
		ExtraRequired: []string{"gistId"},
	},
	"gist.unstar_gist": {
		Method: "DELETE",
		Path:   "/gists/{gistId}/star",
		PathMap: map[string]string{
			"{gistId}": "gistId",
		},
		ExtraRequired: []string{"gistId"},
	},
	"gist.update_gist": {
		Method: "PATCH",
		Path:   "/gists/{gistId}",
		PathMap: map[string]string{
			"{gistId}": "gistId",
		},
		Body: []string{"description", "files"},
	},
	"gist.update_gist_comment": {
		Method: "PATCH",
		Path:   "/gists/{gistId}/comments/{commentId}",
		PathMap: map[string]string{
			"{commentId}": "commentId",
			"{gistId}":    "gistId",
		},
		Body: []string{"body"},
	},
}

type GistExecutor struct {
	client  *http.Client
	baseURL string
}

func NewGistExecutor() *GistExecutor {
	return &GistExecutor{client: http.DefaultClient, baseURL: gistAPIBaseURL}
}

func (e *GistExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	route, ok := gistRoutes[req.ActionID]
	if !ok {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	secret, tokenType, _, err := providers.ProviderOAuthCredential(req.Credentials, "Gist")
	if err != nil {
		return nil, err
	}

	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	for _, field := range gistRequiredFields[req.ActionID] {
		if err := gistRequireField(input, field); err != nil {
			return nil, err
		}
	}
	for _, field := range route.ExtraRequired {
		if err := gistRequireField(input, field); err != nil {
			return nil, err
		}
	}

	path := route.Path

	for _, key := range route.PathKeys {
		value, err := gistPathValue(input, key)
		if err != nil {
			return nil, err
		}
		path = strings.ReplaceAll(path, "{"+key+"}", value)
	}
	for segment, key := range route.PathMap {
		value, err := gistPathValue(input, key)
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

	body, err := gistBuildBody(input, route, secret)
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
		return nil, providers.ProviderRedactError(gistStatusError(status, providers.ProviderJSONErrorMessage(raw, "message", "error", "detail", "error_description", "title")), secret)
	}
	if parseErr != nil {
		if len(strings.TrimSpace(string(raw))) == 0 {
			return map[string]any{}, nil
		}
		return nil, providers.ProviderRedactError(contract.Errorf(contract.ErrProviderRequest, "Gist"+" returned invalid JSON."), secret)
	}
	if route.OutputKey != "" {
		record, ok := payload.(map[string]any)
		if !ok {
			return nil, providers.ProviderRedactError(providers.ProviderStatusError(http.StatusBadGateway, "Gist"+" returned invalid JSON."), secret)
		}
		payload = record[route.OutputKey]
	}

	return payload, nil
}

func gistBuildBody(input map[string]any, route GistRoute, secret string) (any, error) {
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

func gistRequireField(input map[string]any, name string) error {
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

func gistPathValue(input map[string]any, name string) (string, error) {
	if err := gistRequireField(input, name); err != nil {
		return "", err
	}
	return strings.ReplaceAll(url.QueryEscape(providers.ProviderStringValue(input[name])), "+", "%20"), nil
}

func gistStatusError(status int, message string) error {
	if status == http.StatusTooManyRequests {
		return &contract.RuntimeError{Code: "rate_limited", Status: status, Message: message}
	}
	if status == http.StatusBadRequest || status == http.StatusNotFound || status == http.StatusConflict || status == http.StatusUnprocessableEntity {
		return contract.Errorf(contract.ErrInvalidInput, "%s", message)
	}
	return providers.ProviderStatusError(status, message)
}
