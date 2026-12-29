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

const typeformAPIBaseURL = "https://api.typeform.com"

type TypeformRoute struct {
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

var typeformRequiredFields = map[string][]string{
	"typeform.get_current_user":    nil,
	"typeform.get_form":            nil,
	"typeform.get_workspace":       nil,
	"typeform.list_form_responses": []string{"formId"},
	"typeform.list_forms":          nil,
	"typeform.list_workspaces":     nil,
}

var typeformRoutes = map[string]TypeformRoute{
	"typeform.get_current_user": {
		Method: "GET",
		Path:   "/me",
	},
	"typeform.get_form": {
		Method: "GET",
		Path:   "/forms/{formId}",
		PathMap: map[string]string{
			"{formId}": "formId",
		},
		ExtraRequired: []string{"formId"},
	},
	"typeform.get_workspace": {
		Method: "GET",
		Path:   "/workspaces/{workspaceId}",
		PathMap: map[string]string{
			"{workspaceId}": "workspaceId",
		},
		ExtraRequired: []string{"workspaceId"},
	},
	"typeform.list_form_responses": {
		Method: "GET",
		Path:   "/forms/{formId}/responses",
		PathMap: map[string]string{
			"{formId}": "formId",
		},
		QueryMap: map[string]string{
			"after":                 "after",
			"answered_fields":       "answeredFields",
			"before":                "before",
			"excluded_response_ids": "excludedResponseIds",
			"fields":                "fields",
			"included_response_ids": "includedResponseIds",
			"page_size":             "pageSize",
			"query":                 "query",
			"response_type":         "responseType",
			"since":                 "since",
			"sort":                  "sort",
			"until":                 "until",
		},
		ExtraRequired: []string{"formId"},
		QueryCSV:      []string{"fields", "responseType", "answeredFields", "includedResponseIds", "excludedResponseIds"},
	},
	"typeform.list_forms": {
		Method: "GET",
		Path:   "/forms",
		QueryMap: map[string]string{
			"order_by":     "orderBy",
			"page":         "page",
			"page_size":    "pageSize",
			"search":       "search",
			"sort_by":      "sortBy",
			"workspace_id": "workspaceId",
		},
	},
	"typeform.list_workspaces": {
		Method: "GET",
		Path:   "/workspaces",
		QueryMap: map[string]string{
			"page":      "page",
			"page_size": "pageSize",
			"search":    "search",
		},
	},
}

type TypeformExecutor struct {
	client   *http.Client
	baseURL  string
	tokenURL string
}

func NewTypeformExecutor() *TypeformExecutor {
	return &TypeformExecutor{client: http.DefaultClient, baseURL: typeformAPIBaseURL, tokenURL: "https://api.typeform.com/oauth/token"}
}

func (e *TypeformExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	route, ok := typeformRoutes[req.ActionID]
	if !ok {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	credential, err := providers.ReadOAuth2Credential(req.Credentials, "Typeform")
	if err != nil {
		return nil, err
	}
	secrets := credential.Secrets()
	tokenEndpoint := "https://api.typeform.com/oauth/token"
	if credential.TokenURL != "" {
		tokenEndpoint = credential.TokenURL
	}
	token, err := providers.OAuth2AccessToken(ctx, e.client, "Typeform", providers.OAuth2TokenExchange{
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
	for _, field := range typeformRequiredFields[req.ActionID] {
		if err := typeformRequireField(input, field); err != nil {
			return nil, err
		}
	}
	for _, field := range route.ExtraRequired {
		if err := typeformRequireField(input, field); err != nil {
			return nil, err
		}
	}

	path := route.Path

	for _, key := range route.PathKeys {
		value, err := typeformPathValue(input, key)
		if err != nil {
			return nil, err
		}
		path = strings.ReplaceAll(path, "{"+key+"}", value)
	}
	for segment, key := range route.PathMap {
		value, err := typeformPathValue(input, key)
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

	body, err := typeformBuildBody(input, route)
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
		return nil, providers.ProviderRedactAll(providers.ProviderUpstreamError(raw, status, "", "Typeform"), secrets...)
	}
	if parseErr != nil {
		if len(strings.TrimSpace(string(raw))) == 0 {
			return map[string]any{}, nil
		}
		return nil, providers.ProviderRedactAll(contract.Errorf(contract.ErrProviderRequest, "Typeform"+" returned invalid JSON."), secrets...)
	}
	if route.OutputKey != "" {
		record, ok := payload.(map[string]any)
		if !ok {
			return nil, providers.ProviderRedactAll(providers.ProviderStatusError(http.StatusBadGateway, "Typeform"+" returned invalid JSON."), secrets...)
		}
		payload = record[route.OutputKey]
	}

	return payload, nil
}

func typeformBuildBody(input map[string]any, route TypeformRoute) (any, error) {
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

func typeformRequireField(input map[string]any, name string) error {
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

func typeformPathValue(input map[string]any, name string) (string, error) {
	if err := typeformRequireField(input, name); err != nil {
		return "", err
	}
	return strings.ReplaceAll(url.QueryEscape(providers.ProviderStringValue(input[name])), "+", "%20"), nil
}
