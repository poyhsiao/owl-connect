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

const figmaAPIBaseURL = "https://api.figma.com"

type FigmaRoute struct {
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

var figmaRequiredFields = map[string][]string{
	"figma.create_dev_resources":     []string{"devResources"},
	"figma.delete_comment":           []string{"fileKey", "commentId"},
	"figma.delete_comment_reaction":  []string{"fileKey", "commentId", "emoji"},
	"figma.delete_dev_resource":      []string{"fileKey", "devResourceId"},
	"figma.get_component":            []string{"key"},
	"figma.get_component_set":        []string{"key"},
	"figma.get_current_user":         nil,
	"figma.get_dev_resources":        []string{"fileKey"},
	"figma.get_file":                 []string{"fileKey"},
	"figma.get_file_metadata":        []string{"fileKey"},
	"figma.get_file_nodes":           []string{"fileKey", "nodeIds"},
	"figma.get_image_fills":          []string{"fileKey"},
	"figma.get_project_metadata":     []string{"projectId"},
	"figma.get_style":                []string{"key"},
	"figma.list_comment_reactions":   []string{"fileKey", "commentId"},
	"figma.list_comments":            []string{"fileKey"},
	"figma.list_file_component_sets": []string{"fileKey"},
	"figma.list_file_components":     []string{"fileKey"},
	"figma.list_file_styles":         []string{"fileKey"},
	"figma.list_file_versions":       []string{"fileKey"},
	"figma.list_project_files":       []string{"projectId"},
	"figma.list_team_projects":       []string{"teamId"},
	"figma.post_comment":             []string{"fileKey", "message"},
	"figma.post_comment_reaction":    []string{"fileKey", "commentId", "emoji"},
	"figma.render_images":            []string{"fileKey", "nodeIds"},
	"figma.update_dev_resources":     []string{"devResources"},
}

var figmaRoutes = map[string]FigmaRoute{
	"figma.create_dev_resources": {
		Method: "POST",
		Path:   "/v1/dev_resources",
		BodyMap: map[string]string{
			"dev_resources": "devResources",
		},
	},
	"figma.delete_comment": {
		Method: "DELETE",
		Path:   "/v1/files/{fileKey}/comments/{commentId}",
		PathMap: map[string]string{
			"{commentId}": "commentId",
			"{fileKey}":   "fileKey",
		},
	},
	"figma.delete_comment_reaction": {
		Method: "DELETE",
		Path:   "/v1/files/{fileKey}/comments/{commentId}/reactions",
		PathMap: map[string]string{
			"{commentId}": "commentId",
			"{fileKey}":   "fileKey",
		},
		Query: []string{"emoji"},
	},
	"figma.delete_dev_resource": {
		Method: "DELETE",
		Path:   "/v1/files/{fileKey}/dev_resources/{devResourceId}",
		PathMap: map[string]string{
			"{devResourceId}": "devResourceId",
			"{fileKey}":       "fileKey",
		},
	},
	"figma.get_component": {
		Method: "GET",
		Path:   "/v1/components/{key}",
		PathMap: map[string]string{
			"{key}": "key",
		},
	},
	"figma.get_component_set": {
		Method: "GET",
		Path:   "/v1/component_sets/{key}",
		PathMap: map[string]string{
			"{key}": "key",
		},
	},
	"figma.get_current_user": {
		Method: "GET",
		Path:   "/v1/me",
	},
	"figma.get_dev_resources": {
		Method: "GET",
		Path:   "/v1/files/{fileKey}/dev_resources",
		PathMap: map[string]string{
			"{fileKey}": "fileKey",
		},
		QueryMap: map[string]string{
			"node_ids": "nodeIds",
		},
		QueryCSV: []string{"nodeIds"},
	},
	"figma.get_file": {
		Method: "GET",
		Path:   "/v1/files/{fileKey}",
		PathMap: map[string]string{
			"{fileKey}": "fileKey",
		},
		Query: []string{"version", "depth", "geometry", "branch_data"},
		QueryMap: map[string]string{
			"ids":         "nodeIds",
			"plugin_data": "pluginData",
		},
		QueryCSV: []string{"nodeIds"},
	},
	"figma.get_file_metadata": {
		Method: "GET",
		Path:   "/v1/files/{fileKey}/meta",
		PathMap: map[string]string{
			"{fileKey}": "fileKey",
		},
	},
	"figma.get_file_nodes": {
		Method: "GET",
		Path:   "/v1/files/{fileKey}/nodes",
		PathMap: map[string]string{
			"{fileKey}": "fileKey",
		},
		Query: []string{"version", "depth", "geometry"},
		QueryMap: map[string]string{
			"ids":         "nodeIds",
			"plugin_data": "pluginData",
		},
		QueryCSV: []string{"nodeIds"},
	},
	"figma.get_image_fills": {
		Method: "GET",
		Path:   "/v1/files/{fileKey}/images",
		PathMap: map[string]string{
			"{fileKey}": "fileKey",
		},
	},
	"figma.get_project_metadata": {
		Method: "GET",
		Path:   "/v1/projects/{projectId}/meta",
		PathMap: map[string]string{
			"{projectId}": "projectId",
		},
	},
	"figma.get_style": {
		Method: "GET",
		Path:   "/v1/styles/{key}",
		PathMap: map[string]string{
			"{key}": "key",
		},
	},
	"figma.list_comment_reactions": {
		Method: "GET",
		Path:   "/v1/files/{fileKey}/comments/{commentId}/reactions",
		PathMap: map[string]string{
			"{commentId}": "commentId",
			"{fileKey}":   "fileKey",
		},
		Query: []string{"cursor"},
	},
	"figma.list_comments": {
		Method: "GET",
		Path:   "/v1/files/{fileKey}/comments",
		PathMap: map[string]string{
			"{fileKey}": "fileKey",
		},
	},
	"figma.list_file_component_sets": {
		Method: "GET",
		Path:   "/v1/files/{fileKey}/component_sets",
		PathMap: map[string]string{
			"{fileKey}": "fileKey",
		},
	},
	"figma.list_file_components": {
		Method: "GET",
		Path:   "/v1/files/{fileKey}/components",
		PathMap: map[string]string{
			"{fileKey}": "fileKey",
		},
	},
	"figma.list_file_styles": {
		Method: "GET",
		Path:   "/v1/files/{fileKey}/styles",
		PathMap: map[string]string{
			"{fileKey}": "fileKey",
		},
	},
	"figma.list_file_versions": {
		Method: "GET",
		Path:   "/v1/files/{fileKey}/versions",
		PathMap: map[string]string{
			"{fileKey}": "fileKey",
		},
		Query: []string{"before", "after"},
		QueryMap: map[string]string{
			"page_size": "pageSize",
		},
	},
	"figma.list_project_files": {
		Method: "GET",
		Path:   "/v1/projects/{projectId}/files",
		PathMap: map[string]string{
			"{projectId}": "projectId",
		},
		QueryMap: map[string]string{
			"branch_data": "branchData",
		},
	},
	"figma.list_team_projects": {
		Method: "GET",
		Path:   "/v1/teams/{teamId}/projects",
		PathMap: map[string]string{
			"{teamId}": "teamId",
		},
	},
	"figma.post_comment": {
		Method: "POST",
		Path:   "/v1/files/{fileKey}/comments",
		PathMap: map[string]string{
			"{fileKey}": "fileKey",
		},
		Body: []string{"message"},
		BodyMap: map[string]string{
			"client_meta": "clientMeta",
			"comment_id":  "commentId",
		},
	},
	"figma.post_comment_reaction": {
		Method: "POST",
		Path:   "/v1/files/{fileKey}/comments/{commentId}/reactions",
		PathMap: map[string]string{
			"{commentId}": "commentId",
			"{fileKey}":   "fileKey",
		},
		Body: []string{"emoji"},
	},
	"figma.render_images": {
		Method: "GET",
		Path:   "/v1/images/{fileKey}",
		PathMap: map[string]string{
			"{fileKey}": "fileKey",
		},
		Query: []string{"version", "scale", "format", "svg_include_id", "svg_simplify_stroke", "use_absolute_bounds"},
		QueryMap: map[string]string{
			"ids": "nodeIds",
		},
		QueryCSV: []string{"nodeIds"},
	},
	"figma.update_dev_resources": {
		Method: "PUT",
		Path:   "/v1/dev_resources",
		BodyMap: map[string]string{
			"dev_resources": "devResources",
		},
	},
}

type FigmaExecutor struct {
	client  *http.Client
	baseURL string
}

func NewFigmaExecutor() *FigmaExecutor {
	return &FigmaExecutor{client: http.DefaultClient, baseURL: figmaAPIBaseURL}
}

func (e *FigmaExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	route, ok := figmaRoutes[req.ActionID]
	if !ok {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	secret, tokenType, _, err := providers.ProviderOAuthCredential(req.Credentials, "Figma")
	if err != nil {
		return nil, err
	}

	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	for _, field := range figmaRequiredFields[req.ActionID] {
		if err := figmaRequireField(input, field); err != nil {
			return nil, err
		}
	}
	for _, field := range route.ExtraRequired {
		if err := figmaRequireField(input, field); err != nil {
			return nil, err
		}
	}

	path := route.Path

	for _, key := range route.PathKeys {
		value, err := figmaPathValue(input, key)
		if err != nil {
			return nil, err
		}
		path = strings.ReplaceAll(path, "{"+key+"}", value)
	}
	for segment, key := range route.PathMap {
		value, err := figmaPathValue(input, key)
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

	body, err := figmaBuildBody(input, route, secret)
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
		return nil, providers.ProviderRedactError(figmaStatusError(status, providers.ProviderJSONErrorMessage(raw, "message", "error", "detail", "error_description", "title")), secret)
	}
	if parseErr != nil {
		if len(strings.TrimSpace(string(raw))) == 0 {
			return map[string]any{}, nil
		}
		return nil, providers.ProviderRedactError(contract.Errorf(contract.ErrProviderRequest, "Figma"+" returned invalid JSON."), secret)
	}
	if route.OutputKey != "" {
		record, ok := payload.(map[string]any)
		if !ok {
			return nil, providers.ProviderRedactError(providers.ProviderStatusError(http.StatusBadGateway, "Figma"+" returned invalid JSON."), secret)
		}
		payload = record[route.OutputKey]
	}

	return payload, nil
}

func figmaBuildBody(input map[string]any, route FigmaRoute, secret string) (any, error) {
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

func figmaRequireField(input map[string]any, name string) error {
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

func figmaPathValue(input map[string]any, name string) (string, error) {
	if err := figmaRequireField(input, name); err != nil {
		return "", err
	}
	return strings.ReplaceAll(url.QueryEscape(providers.ProviderStringValue(input[name])), "+", "%20"), nil
}

func figmaStatusError(status int, message string) error {
	if status == http.StatusTooManyRequests {
		return &contract.RuntimeError{Code: "rate_limited", Status: status, Message: message}
	}
	if status == http.StatusBadRequest || status == http.StatusNotFound || status == http.StatusConflict || status == http.StatusUnprocessableEntity {
		return contract.Errorf(contract.ErrInvalidInput, "%s", message)
	}
	return providers.ProviderStatusError(status, message)
}
