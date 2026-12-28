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

const convexAPIBaseURL = "https://api.convex.dev"

type ConvexRoute struct {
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

var convexRequiredFields = map[string][]string{
	"convex.create_deploy_key":       []string{"deployment_name", "name"},
	"convex.create_deployment":       []string{"project_id", "type"},
	"convex.create_project":          []string{"team_id", "projectName"},
	"convex.delete_custom_domain":    []string{"deployment_name", "domain"},
	"convex.delete_deploy_key":       []string{"deployment_name", "id"},
	"convex.delete_deployment":       []string{"deployment_name"},
	"convex.delete_project":          []string{"project_id"},
	"convex.execute_query_batch":     []string{"queries"},
	"convex.get_deployment":          []string{"deployment_name"},
	"convex.get_project_by_id":       []string{"project_id"},
	"convex.get_project_by_slug":     []string{"team_id_or_slug", "project_slug"},
	"convex.get_token_details":       nil,
	"convex.list_custom_domains":     []string{"deployment_name"},
	"convex.list_deploy_keys":        []string{"deployment_name"},
	"convex.list_deployment_classes": []string{"team_id"},
	"convex.list_deployment_regions": []string{"team_id"},
	"convex.list_deployments":        []string{"project_id"},
	"convex.list_projects":           []string{"team_id"},
	"convex.run_action":              []string{"path"},
	"convex.run_function":            []string{"functionIdentifier"},
	"convex.run_mutation":            []string{"path"},
	"convex.run_query":               []string{"path"},
	"convex.update_deployment":       []string{"deployment_name"},
}

var convexRoutes = map[string]ConvexRoute{
	"convex.create_deploy_key": {
		Method: "POST",
		Path:   "/deployments/{deployment_name}/create_deploy_key",
		PathMap: map[string]string{
			"{deployment_name}": "deployment_name",
		},
		Body: []string{"name"},
	},
	"convex.create_deployment": {
		Method: "POST",
		Path:   "/projects/{project_id}/create_deployment",
		PathMap: map[string]string{
			"{project_id}": "project_id",
		},
		Body: []string{"type", "class", "region", "reference", "isDefault", "expiresAt"},
	},
	"convex.create_project": {
		Method: "POST",
		Path:   "/teams/{team_id}/create_project",
		PathMap: map[string]string{
			"{team_id}": "team_id",
		},
		BodyMap: map[string]string{
			"deploymentClass":  "deploymentClass",
			"deploymentRegion": "deploymentRegion",
			"deploymentType":   "deploymentType",
			"projectName":      "projectName",
		},
	},
	"convex.delete_custom_domain": {
		Method: "POST",
		Path:   "/deployments/{deployment_name}/delete_custom_domain",
		PathMap: map[string]string{
			"{deployment_name}": "deployment_name",
		},
		Body: []string{"domain"},
	},
	"convex.delete_deploy_key": {
		Method: "POST",
		Path:   "/deployments/{deployment_name}/delete_deploy_key",
		PathMap: map[string]string{
			"{deployment_name}": "deployment_name",
		},
		Body: []string{"id"},
	},
	"convex.delete_deployment": {
		Method: "POST",
		Path:   "/deployments/{deployment_name}/delete",
		PathMap: map[string]string{
			"{deployment_name}": "deployment_name",
		},
	},
	"convex.delete_project": {
		Method: "POST",
		Path:   "/projects/{project_id}/delete",
		PathMap: map[string]string{
			"{project_id}": "project_id",
		},
	},
	"convex.execute_query_batch": {
		Method: "POST",
		Path:   "/api/query_batch",
		Body:   []string{"queries", "format"},
	},
	"convex.get_deployment": {
		Method: "GET",
		Path:   "/deployments/{deployment_name}",
		PathMap: map[string]string{
			"{deployment_name}": "deployment_name",
		},
	},
	"convex.get_project_by_id": {
		Method: "GET",
		Path:   "/projects/{project_id}",
		PathMap: map[string]string{
			"{project_id}": "project_id",
		},
	},
	"convex.get_project_by_slug": {
		Method: "GET",
		Path:   "/teams/{team_id_or_slug}/projects/{project_slug}",
		PathMap: map[string]string{
			"{project_slug}":    "project_slug",
			"{team_id_or_slug}": "team_id_or_slug",
		},
	},
	"convex.get_token_details": {
		Method: "GET",
		Path:   "/token_details",
	},
	"convex.list_custom_domains": {
		Method: "GET",
		Path:   "/deployments/{deployment_name}/custom_domains",
		PathMap: map[string]string{
			"{deployment_name}": "deployment_name",
		},
	},
	"convex.list_deploy_keys": {
		Method: "GET",
		Path:   "/deployments/{deployment_name}/list_deploy_keys",
		PathMap: map[string]string{
			"{deployment_name}": "deployment_name",
		},
	},
	"convex.list_deployment_classes": {
		Method: "GET",
		Path:   "/teams/{team_id}/list_deployment_classes",
		PathMap: map[string]string{
			"{team_id}": "team_id",
		},
	},
	"convex.list_deployment_regions": {
		Method: "GET",
		Path:   "/teams/{team_id}/list_deployment_regions",
		PathMap: map[string]string{
			"{team_id}": "team_id",
		},
	},
	"convex.list_deployments": {
		Method: "GET",
		Path:   "/projects/{project_id}/list_deployments",
		PathMap: map[string]string{
			"{project_id}": "project_id",
		},
		QueryMap: map[string]string{
			"deploymentType": "deploymentType",
			"includeLocal":   "includeLocal",
			"isDefault":      "isDefault",
		},
	},
	"convex.list_projects": {
		Method: "GET",
		Path:   "/teams/{team_id}/list_projects",
		PathMap: map[string]string{
			"{team_id}": "team_id",
		},
	},
	"convex.run_action": {
		Method: "POST",
		Path:   "/api/action",
		Body:   []string{"path", "args", "format"},
	},
	"convex.run_function": {
		Method: "POST",
		Path:   "/api/run",
		Body:   []string{"functionIdentifier", "args", "format"},
	},
	"convex.run_mutation": {
		Method: "POST",
		Path:   "/api/mutation",
		Body:   []string{"path", "args", "format"},
	},
	"convex.run_query": {
		Method: "POST",
		Path:   "/api/query",
		Body:   []string{"path", "args", "format"},
	},
	"convex.update_deployment": {
		Method: "PATCH",
		Path:   "/deployments/{deployment_name}",
		PathMap: map[string]string{
			"{deployment_name}": "deployment_name",
		},
		Body: []string{"reference", "dashboard_edit_confirmation", "expiresAt"},
	},
}

type ConvexExecutor struct {
	client  *http.Client
	baseURL string
}

func NewConvexExecutor() *ConvexExecutor {
	return &ConvexExecutor{client: http.DefaultClient, baseURL: convexAPIBaseURL}
}

func (e *ConvexExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	route, ok := convexRoutes[req.ActionID]
	if !ok {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	secret, tokenType, _, err := providers.ProviderOAuthCredential(req.Credentials, "Convex")
	if err != nil {
		return nil, err
	}

	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	for _, field := range convexRequiredFields[req.ActionID] {
		if err := convexRequireField(input, field); err != nil {
			return nil, err
		}
	}
	for _, field := range route.ExtraRequired {
		if err := convexRequireField(input, field); err != nil {
			return nil, err
		}
	}

	path := route.Path

	for _, key := range route.PathKeys {
		value, err := convexPathValue(input, key)
		if err != nil {
			return nil, err
		}
		path = strings.ReplaceAll(path, "{"+key+"}", value)
	}
	for segment, key := range route.PathMap {
		value, err := convexPathValue(input, key)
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

	target := strings.TrimRight(convexTargetBase(input, e.baseURL, path), "/") + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	method := route.Method
	if method == "" {
		method = http.MethodGet
	}
	headers := map[string]string{"accept": "application/json", "authorization": tokenType + " " + secret}

	body, err := convexBuildBody(input, route, secret)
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
		return nil, providers.ProviderRedactError(convexStatusError(status, providers.ProviderJSONErrorMessage(raw, "message", "error", "detail", "error_description", "title")), secret)
	}
	if parseErr != nil {
		if len(strings.TrimSpace(string(raw))) == 0 {
			return map[string]any{}, nil
		}
		return nil, providers.ProviderRedactError(contract.Errorf(contract.ErrProviderRequest, "Convex"+" returned invalid JSON."), secret)
	}
	if route.OutputKey != "" {
		record, ok := payload.(map[string]any)
		if !ok {
			return nil, providers.ProviderRedactError(providers.ProviderStatusError(http.StatusBadGateway, "Convex"+" returned invalid JSON."), secret)
		}
		payload = record[route.OutputKey]
	}

	return payload, nil
}

func convexBuildBody(input map[string]any, route ConvexRoute, secret string) (any, error) {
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

func convexRequireField(input map[string]any, name string) error {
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

func convexPathValue(input map[string]any, name string) (string, error) {
	if err := convexRequireField(input, name); err != nil {
		return "", err
	}
	return strings.ReplaceAll(url.QueryEscape(providers.ProviderStringValue(input[name])), "+", "%20"), nil
}

func convexStatusError(status int, message string) error {
	if status == http.StatusTooManyRequests {
		return &contract.RuntimeError{Code: "rate_limited", Status: status, Message: message}
	}
	if status == http.StatusBadRequest || status == http.StatusNotFound || status == http.StatusConflict || status == http.StatusUnprocessableEntity {
		return contract.Errorf(contract.ErrInvalidInput, "%s", message)
	}
	return providers.ProviderStatusError(status, message)
}

func convexTargetBase(input map[string]any, fallback, path string) string {
	if strings.HasPrefix(path, "/api/") {
		if base := strings.TrimSpace(providers.ProviderOptionalString(input, "deployment_url")); base != "" {
			return base
		}
	}
	return fallback
}
