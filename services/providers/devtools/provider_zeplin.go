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

const zeplinAPIBaseURL = "https://api.zeplin.dev/v1"

type ZeplinRoute struct {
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

var zeplinRequiredFields = map[string][]string{
	"zeplin.get_current_user":         nil,
	"zeplin.get_project":              []string{"projectId"},
	"zeplin.list_personal_projects":   nil,
	"zeplin.list_project_colors":      []string{"projectId"},
	"zeplin.list_project_text_styles": []string{"projectId"},
	"zeplin.list_screen_versions":     []string{"projectId", "screenId"},
}

var zeplinRoutes = map[string]ZeplinRoute{
	"zeplin.get_current_user": {
		Method: "GET",
		Path:   "/users/me",
	},
	"zeplin.get_project": {
		Method: "GET",
		Path:   "/projects/{projectId}",
		PathMap: map[string]string{
			"{projectId}": "projectId",
		},
		ExtraRequired: []string{"projectId"},
	},
	"zeplin.list_personal_projects": {
		Method: "GET",
		Path:   "/users/me/projects",
		Query:  []string{"limit", "offset"},
	},
	"zeplin.list_project_colors": {
		Method: "GET",
		Path:   "/projects/{projectId}/colors",
		PathMap: map[string]string{
			"{projectId}": "projectId",
		},
		Query:         []string{"limit", "offset"},
		ExtraRequired: []string{"projectId"},
	},
	"zeplin.list_project_text_styles": {
		Method: "GET",
		Path:   "/projects/{projectId}/text_styles",
		PathMap: map[string]string{
			"{projectId}": "projectId",
		},
		Query:         []string{"limit", "offset"},
		ExtraRequired: []string{"projectId"},
	},
	"zeplin.list_screen_versions": {
		Method: "GET",
		Path:   "/projects/{projectId}/screens/{screenId}/versions",
		PathMap: map[string]string{
			"{projectId}": "projectId",
			"{screenId}":  "screenId",
		},
		Query:         []string{"limit", "offset"},
		ExtraRequired: []string{"projectId", "screenId"},
	},
}

type ZeplinExecutor struct {
	client   *http.Client
	baseURL  string
	tokenURL string
}

func NewZeplinExecutor() *ZeplinExecutor {
	return &ZeplinExecutor{client: http.DefaultClient, baseURL: zeplinAPIBaseURL, tokenURL: "https://api.zeplin.dev/v1/oauth/token"}
}

func (e *ZeplinExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	route, ok := zeplinRoutes[req.ActionID]
	if !ok {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	credential, err := providers.ReadOAuth2Credential(req.Credentials, "Zeplin")
	if err != nil {
		return nil, err
	}
	secrets := credential.Secrets()
	tokenEndpoint := "https://api.zeplin.dev/v1/oauth/token"
	if credential.TokenURL != "" {
		tokenEndpoint = credential.TokenURL
	}
	token, err := providers.OAuth2AccessToken(ctx, e.client, "Zeplin", providers.OAuth2TokenExchange{
		URL:        tokenEndpoint,
		AuthMethod: "form",
		GrantType:  "client_credentials",
	}, credential)
	if err != nil {
		return nil, err
	}

	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	for _, field := range zeplinRequiredFields[req.ActionID] {
		if err := zeplinRequireField(input, field); err != nil {
			return nil, err
		}
	}
	for _, field := range route.ExtraRequired {
		if err := zeplinRequireField(input, field); err != nil {
			return nil, err
		}
	}

	path := route.Path

	for _, key := range route.PathKeys {
		value, err := zeplinPathValue(input, key)
		if err != nil {
			return nil, err
		}
		path = strings.ReplaceAll(path, "{"+key+"}", value)
	}
	for segment, key := range route.PathMap {
		value, err := zeplinPathValue(input, key)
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

	body, err := zeplinBuildBody(input, route)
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
		return nil, providers.ProviderRedactAll(providers.ProviderUpstreamError(raw, status, "", "Zeplin"), secrets...)
	}
	if parseErr != nil {
		if len(strings.TrimSpace(string(raw))) == 0 {
			return map[string]any{}, nil
		}
		return nil, providers.ProviderRedactAll(contract.Errorf(contract.ErrProviderRequest, "Zeplin"+" returned invalid JSON."), secrets...)
	}
	if route.OutputKey != "" {
		record, ok := payload.(map[string]any)
		if !ok {
			return nil, providers.ProviderRedactAll(providers.ProviderStatusError(http.StatusBadGateway, "Zeplin"+" returned invalid JSON."), secrets...)
		}
		payload = record[route.OutputKey]
	}

	return payload, nil
}

func zeplinBuildBody(input map[string]any, route ZeplinRoute) (any, error) {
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

func zeplinRequireField(input map[string]any, name string) error {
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

func zeplinPathValue(input map[string]any, name string) (string, error) {
	if err := zeplinRequireField(input, name); err != nil {
		return "", err
	}
	return strings.ReplaceAll(url.QueryEscape(providers.ProviderStringValue(input[name])), "+", "%20"), nil
}
