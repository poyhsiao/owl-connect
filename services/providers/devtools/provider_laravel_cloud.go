package devtools

import (
	"context"
	"net/http"
	"net/url"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const laravelCloudAPIBaseURL = "https://cloud.laravel.com/api"

// laravelCloudExecutor implements the Laravel Cloud organization, application,
// environment and deployment actions.
type laravelCloudExecutor struct {
	client  *http.Client
	baseURL string
}

func NewLaravelCloudExecutor() *laravelCloudExecutor {
	return &laravelCloudExecutor{client: http.DefaultClient, baseURL: laravelCloudAPIBaseURL}
}

func (e *laravelCloudExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Laravel Cloud", providers.APIKeyHeader("Authorization", "Bearer "))
	if err != nil {
		return nil, err
	}
	input := req.Input

	var path, pathSuffix, resultKey string
	arrayData := false
	query := url.Values{}
	var requiredID string

	switch req.ActionID {
	case "laravel_cloud.get_organization":
		path, resultKey = "/meta/organization", "organization"
	case "laravel_cloud.list_regions":
		path, resultKey, arrayData = "/meta/regions", "regions", true
	case "laravel_cloud.list_applications":
		path, resultKey, arrayData = "/applications", "applications", true
		laravelCloudFilters(query, input, map[string]string{
			"name": "filter[name]", "region": "filter[region]", "slug": "filter[slug]",
		})
		laravelCloudInclude(query, input)
	case "laravel_cloud.get_application":
		requiredID, path, resultKey = "applicationId", "/applications/", "application"
		laravelCloudInclude(query, input)
	case "laravel_cloud.list_environments":
		requiredID, path, pathSuffix, resultKey, arrayData = "applicationId", "/applications/", "/environments", "environments", true
		laravelCloudFilters(query, input, map[string]string{
			"name": "filter[name]", "status": "filter[status]", "slug": "filter[slug]",
		})
		laravelCloudInclude(query, input)
	case "laravel_cloud.get_environment":
		requiredID, path, resultKey = "environmentId", "/environments/", "environment"
		laravelCloudInclude(query, input)
	case "laravel_cloud.list_deployments":
		requiredID, path, pathSuffix, resultKey, arrayData = "environmentId", "/environments/", "/deployments", "deployments", true
		laravelCloudFilters(query, input, map[string]string{
			"status": "filter[status]", "branchName": "filter[branch_name]", "commitHash": "filter[commit_hash]",
		})
		laravelCloudInclude(query, input)
	case "laravel_cloud.get_deployment":
		requiredID, path, resultKey = "deploymentId", "/deployments/", "deployment"
		laravelCloudInclude(query, input)
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	if requiredID != "" {
		var id string
		id, err = providers.ProviderInputString(input, requiredID)
		path += providers.JSEncode(id) + pathSuffix
	}
	if err != nil {
		return nil, err
	}

	target := strings.TrimRight(e.baseURL, "/") + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: http.MethodGet, URL: target, Headers: map[string]string{auth.HeaderName: auth.HeaderValue},
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	if status < 200 || status >= 300 {
		return nil, providers.ProviderUpstreamError(raw, status, secret, "Laravel Cloud")
	}
	payload, err := providers.ProviderJSONObject(raw, "Laravel Cloud response")
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	if arrayData {
		items, ok := payload["data"].([]any)
		if !ok {
			return nil, providers.ProviderRedactError(contract.Errorf(contract.ErrProviderRequest, "Laravel Cloud response data must be an array."), secret)
		}
		return laravelCloudResult(payload, resultKey, items), nil
	}
	data, ok := payload["data"].(map[string]any)
	if !ok {
		return nil, providers.ProviderRedactError(contract.Errorf(contract.ErrProviderRequest, "Laravel Cloud response data must be an object."), secret)
	}
	return laravelCloudResult(payload, resultKey, data), nil
}

func laravelCloudResult(payload map[string]any, key string, data any) map[string]any {
	out := map[string]any{key: data}
	for _, field := range []string{"links", "meta", "included"} {
		if _, ok := payload[field]; ok {
			out[field] = payload[field]
		}
	}
	return out
}

func laravelCloudFilters(query url.Values, input map[string]any, mapping map[string]string) {
	for inputKey, queryKey := range mapping {
		if value := providers.ProviderOptionalString(input, inputKey); value != "" {
			query.Set(queryKey, value)
		}
	}
}

func laravelCloudInclude(query url.Values, input map[string]any) {
	switch value := input["include"].(type) {
	case string:
		if strings.TrimSpace(value) != "" {
			query.Set("include", value)
		}
	case []any:
		parts := make([]string, 0, len(value))
		for _, item := range value {
			if text := providers.ProviderStringValue(item); text != "" {
				parts = append(parts, text)
			}
		}
		if len(parts) > 0 {
			query.Set("include", strings.Join(parts, ","))
		}
	}
}
