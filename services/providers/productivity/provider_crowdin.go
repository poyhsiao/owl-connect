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

const crowdinAPIBaseURL = "https://api.crowdin.com/api/v2"

type CrowdinRoute struct {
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

var crowdinRequiredFields = map[string][]string{
	"crowdin.create_branch":    []string{"projectId", "name"},
	"crowdin.create_directory": []string{"projectId", "name"},
	"crowdin.list_branches":    []string{"projectId"},
	"crowdin.list_directories": []string{"projectId"},
	"crowdin.list_files":       []string{"projectId"},
	"crowdin.list_projects":    nil,
	"crowdin.upload_file":      []string{"projectId", "name", "contentBase64"},
}

var crowdinRoutes = map[string]CrowdinRoute{
	"crowdin.create_branch": {
		Method: "POST",
		Path:   "/projects/{projectId}/branches",
		PathMap: map[string]string{
			"{projectId}": "projectId",
		},
		Body: []string{"name", "title", "exportPattern", "priority"},
	},
	"crowdin.create_directory": {
		Method: "POST",
		Path:   "/projects/{projectId}/directories",
		PathMap: map[string]string{
			"{projectId}": "projectId",
		},
		Body: []string{"name", "title", "exportPattern", "priority", "branchId", "directoryId"},
	},
	"crowdin.list_branches": {
		Method: "GET",
		Path:   "/projects/{projectId}/branches",
		PathMap: map[string]string{
			"{projectId}": "projectId",
		},
		Query: []string{"limit", "offset", "name"},
	},
	"crowdin.list_directories": {
		Method: "GET",
		Path:   "/projects/{projectId}/directories",
		PathMap: map[string]string{
			"{projectId}": "projectId",
		},
		Query: []string{"filter", "recursion", "limit", "offset"},
		QueryMap: map[string]string{
			"branchId":    "branchId",
			"directoryId": "directoryId",
		},
	},
	"crowdin.list_files": {
		Method: "GET",
		Path:   "/projects/{projectId}/files",
		PathMap: map[string]string{
			"{projectId}": "projectId",
		},
		Query: []string{"filter", "recursion", "limit", "offset"},
		QueryMap: map[string]string{
			"branchId":    "branchId",
			"directoryId": "directoryId",
		},
	},
	"crowdin.list_projects": {
		Method: "GET",
		Path:   "/projects",
		Query:  []string{"limit", "offset"},
	},
	"crowdin.upload_file": {
		Method: "POST",
		Path:   "/projects/{projectId}/files",
		PathMap: map[string]string{
			"{projectId}": "projectId",
		},
		Body: []string{"name", "contentBase64", "contentType", "title", "context", "type", "parserVersion", "importOptions", "exportOptions", "branchId", "directoryId"},
	},
}

type CrowdinExecutor struct {
	client  *http.Client
	baseURL string
}

func NewCrowdinExecutor() *CrowdinExecutor {
	return &CrowdinExecutor{client: http.DefaultClient, baseURL: crowdinAPIBaseURL}
}

func (e *CrowdinExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	route, ok := crowdinRoutes[req.ActionID]
	if !ok {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	secret, tokenType, _, err := providers.ProviderOAuthCredential(req.Credentials, "Crowdin")
	if err != nil {
		return nil, err
	}

	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	for _, field := range crowdinRequiredFields[req.ActionID] {
		if err := crowdinRequireField(input, field); err != nil {
			return nil, err
		}
	}
	for _, field := range route.ExtraRequired {
		if err := crowdinRequireField(input, field); err != nil {
			return nil, err
		}
	}

	path := route.Path

	for _, key := range route.PathKeys {
		value, err := crowdinPathValue(input, key)
		if err != nil {
			return nil, err
		}
		path = strings.ReplaceAll(path, "{"+key+"}", value)
	}
	for segment, key := range route.PathMap {
		value, err := crowdinPathValue(input, key)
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

	body, err := crowdinBuildBody(input, route, secret)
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
		return nil, providers.ProviderRedactError(crowdinStatusError(status, providers.ProviderJSONErrorMessage(raw, "message", "error", "detail", "error_description", "title")), secret)
	}
	if parseErr != nil {
		if len(strings.TrimSpace(string(raw))) == 0 {
			return map[string]any{}, nil
		}
		return nil, providers.ProviderRedactError(contract.Errorf(contract.ErrProviderRequest, "Crowdin"+" returned invalid JSON."), secret)
	}
	if route.OutputKey != "" {
		record, ok := payload.(map[string]any)
		if !ok {
			return nil, providers.ProviderRedactError(providers.ProviderStatusError(http.StatusBadGateway, "Crowdin"+" returned invalid JSON."), secret)
		}
		payload = record[route.OutputKey]
	}

	return payload, nil
}

func crowdinBuildBody(input map[string]any, route CrowdinRoute, secret string) (any, error) {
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

func crowdinRequireField(input map[string]any, name string) error {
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

func crowdinPathValue(input map[string]any, name string) (string, error) {
	if err := crowdinRequireField(input, name); err != nil {
		return "", err
	}
	return strings.ReplaceAll(url.QueryEscape(providers.ProviderStringValue(input[name])), "+", "%20"), nil
}

func crowdinStatusError(status int, message string) error {
	if status == http.StatusTooManyRequests {
		return &contract.RuntimeError{Code: "rate_limited", Status: status, Message: message}
	}
	if status == http.StatusBadRequest || status == http.StatusNotFound || status == http.StatusConflict || status == http.StatusUnprocessableEntity {
		return contract.Errorf(contract.ErrInvalidInput, "%s", message)
	}
	return providers.ProviderStatusError(status, message)
}
