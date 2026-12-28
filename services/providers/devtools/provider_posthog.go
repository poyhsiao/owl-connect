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

const posthogAPIBaseURL = "https://us.posthog.com"

type PostHogRoute struct {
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

var posthogRequiredFields = map[string][]string{
	"posthog.add_dashboard_collaborator":              nil,
	"posthog.add_persons_to_static_cohort":            nil,
	"posthog.bulk_update_event_definition_tags":       nil,
	"posthog.bulk_update_property_definition_tags":    nil,
	"posthog.cancel_query":                            nil,
	"posthog.copy_dashboard_tile":                     nil,
	"posthog.create_annotation":                       []string{"project_id"},
	"posthog.create_cohort":                           []string{"project_id", "name"},
	"posthog.create_dashboard":                        []string{"project_id"},
	"posthog.create_event_definition":                 []string{"project_id", "name"},
	"posthog.create_feature_flag":                     []string{"project_id", "key", "name"},
	"posthog.create_insight":                          []string{"project_id"},
	"posthog.delete_annotation":                       nil,
	"posthog.delete_cohort":                           nil,
	"posthog.delete_dashboard":                        nil,
	"posthog.delete_event_definition":                 nil,
	"posthog.delete_feature_flag":                     nil,
	"posthog.delete_insight":                          nil,
	"posthog.delete_property_definition":              nil,
	"posthog.get_annotation":                          nil,
	"posthog.get_async_query_status":                  nil,
	"posthog.get_cohort":                              nil,
	"posthog.get_cohort_calculation_history":          nil,
	"posthog.get_cohort_persons":                      []string{"project_id", "id"},
	"posthog.get_current_user":                        nil,
	"posthog.get_dashboard":                           []string{"project_id", "id"},
	"posthog.get_event_definition":                    nil,
	"posthog.get_event_definition_by_name":            nil,
	"posthog.get_event_definition_primary_properties": []string{"project_id"},
	"posthog.get_feature_flag":                        nil,
	"posthog.get_feature_flag_dependent_flags":        nil,
	"posthog.get_feature_flag_status":                 nil,
	"posthog.get_feature_flags_local_evaluation":      []string{"project_id"},
	"posthog.get_insight":                             []string{"project_id", "id"},
	"posthog.get_project":                             []string{"id"},
	"posthog.get_property_definition":                 nil,
	"posthog.list_annotations":                        []string{"project_id"},
	"posthog.list_cohorts":                            []string{"project_id"},
	"posthog.list_dashboard_collaborators":            nil,
	"posthog.list_dashboards":                         []string{"project_id"},
	"posthog.list_event_definitions":                  []string{"project_id"},
	"posthog.list_feature_flags":                      []string{"project_id"},
	"posthog.list_insights":                           []string{"project_id"},
	"posthog.list_projects":                           nil,
	"posthog.list_property_definitions":               []string{"project_id"},
	"posthog.move_dashboard_tile":                     nil,
	"posthog.remove_dashboard_collaborator":           nil,
	"posthog.reorder_dashboard_tiles":                 nil,
	"posthog.run_dashboard_insights":                  []string{"project_id", "id"},
	"posthog.run_query":                               []string{"project_id", "query"},
	"posthog.update_annotation":                       []string{"project_id", "id"},
	"posthog.update_cohort":                           []string{"project_id", "id"},
	"posthog.update_dashboard":                        []string{"project_id", "id"},
	"posthog.update_event_definition":                 []string{"project_id", "id"},
	"posthog.update_feature_flag":                     []string{"project_id", "id"},
	"posthog.update_insight":                          []string{"project_id", "id"},
	"posthog.update_property_definition":              []string{"project_id", "id"},
}

var posthogRoutes = map[string]PostHogRoute{
	"posthog.add_dashboard_collaborator": {
		Method: "GET",
		Path:   "/api/environments/{projectId}/dashboards/{dashboardId}/collaborators/",
		PathMap: map[string]string{
			"{dashboardId}": "dashboard_id",
			"{projectId}":   "project_id",
		},
	},
	"posthog.add_persons_to_static_cohort": {
		Method: "GET",
		Path:   "/api/projects/{projectId}/cohorts/{id}/add_persons_to_static_cohort/",
		PathMap: map[string]string{
			"{id}":        "id",
			"{projectId}": "project_id",
		},
	},
	"posthog.bulk_update_event_definition_tags": {
		Method: "GET",
		Path:   "/api/projects/{projectId}/event_definitions/bulk_update_tags/",
		PathMap: map[string]string{
			"{projectId}": "project_id",
		},
	},
	"posthog.bulk_update_property_definition_tags": {
		Method: "GET",
		Path:   "/api/projects/{projectId}/property_definitions/bulk_update_tags/",
		PathMap: map[string]string{
			"{projectId}": "project_id",
		},
	},
	"posthog.cancel_query": {
		Method: "GET",
		Path:   "/api/projects/{projectId}/query/{queryId}/",
		PathMap: map[string]string{
			"{projectId}": "project_id",
			"{queryId}":   "query_id",
		},
	},
	"posthog.copy_dashboard_tile": {
		Method: "GET",
		Path:   "/api/environments/{projectId}/dashboards/{id}/copy_tile/",
		PathMap: map[string]string{
			"{id}":        "id",
			"{projectId}": "project_id",
		},
	},
	"posthog.create_annotation": {
		Method: "GET",
		Path:   "/api/projects/{projectId}/annotations/",
		PathMap: map[string]string{
			"{projectId}": "project_id",
		},
	},
	"posthog.create_cohort": {
		Method: "GET",
		Path:   "/api/projects/{projectId}/cohorts/",
		PathMap: map[string]string{
			"{projectId}": "project_id",
		},
		Query: []string{"name"},
	},
	"posthog.create_dashboard": {
		Method: "GET",
		Path:   "/api/environments/{projectId}/dashboards/",
		PathMap: map[string]string{
			"{projectId}": "project_id",
		},
	},
	"posthog.create_event_definition": {
		Method: "GET",
		Path:   "/api/projects/{projectId}/event_definitions/",
		PathMap: map[string]string{
			"{projectId}": "project_id",
		},
		Query: []string{"name"},
	},
	"posthog.create_feature_flag": {
		Method: "GET",
		Path:   "/api/projects/{projectId}/feature_flags/",
		PathMap: map[string]string{
			"{projectId}": "project_id",
		},
		Query: []string{"key", "name"},
	},
	"posthog.create_insight": {
		Method: "GET",
		Path:   "/api/projects/{projectId}/insights/",
		PathMap: map[string]string{
			"{projectId}": "project_id",
		},
	},
	"posthog.delete_annotation": {
		Method: "GET",
		Path:   "/api/projects/{projectId}/annotations/{id}/",
		PathMap: map[string]string{
			"{id}":        "id",
			"{projectId}": "project_id",
		},
	},
	"posthog.delete_cohort": {
		Method: "GET",
		Path:   "/api/projects/{projectId}/cohorts/{id}/",
		PathMap: map[string]string{
			"{id}":        "id",
			"{projectId}": "project_id",
		},
	},
	"posthog.delete_dashboard": {
		Method: "GET",
		Path:   "/api/environments/{projectId}/dashboards/{id}/",
		PathMap: map[string]string{
			"{id}":        "id",
			"{projectId}": "project_id",
		},
	},
	"posthog.delete_event_definition": {
		Method: "GET",
		Path:   "/api/projects/{projectId}/event_definitions/{id}/",
		PathMap: map[string]string{
			"{id}":        "id",
			"{projectId}": "project_id",
		},
	},
	"posthog.delete_feature_flag": {
		Method: "GET",
		Path:   "/api/projects/{projectId}/feature_flags/{id}/",
		PathMap: map[string]string{
			"{id}":        "id",
			"{projectId}": "project_id",
		},
	},
	"posthog.delete_insight": {
		Method: "GET",
		Path:   "/api/projects/{projectId}/insights/{id}/",
		PathMap: map[string]string{
			"{id}":        "id",
			"{projectId}": "project_id",
		},
	},
	"posthog.delete_property_definition": {
		Method: "GET",
		Path:   "/api/projects/{projectId}/property_definitions/{id}/",
		PathMap: map[string]string{
			"{id}":        "id",
			"{projectId}": "project_id",
		},
	},
	"posthog.get_annotation": {
		Method: "GET",
		Path:   "/api/projects/{projectId}/annotations/{id}/",
		PathMap: map[string]string{
			"{id}":        "id",
			"{projectId}": "project_id",
		},
	},
	"posthog.get_async_query_status": {
		Method: "GET",
		Path:   "/api/projects/{projectId}/query/{queryId}/",
		PathMap: map[string]string{
			"{projectId}": "project_id",
			"{queryId}":   "query_id",
		},
	},
	"posthog.get_cohort": {
		Method: "GET",
		Path:   "/api/projects/{projectId}/cohorts/{id}/",
		PathMap: map[string]string{
			"{id}":        "id",
			"{projectId}": "project_id",
		},
	},
	"posthog.get_cohort_calculation_history": {
		Method: "GET",
		Path:   "/api/projects/{projectId}/cohorts/{id}/calculation_history/",
		PathMap: map[string]string{
			"{id}":        "id",
			"{projectId}": "project_id",
		},
	},
	"posthog.get_cohort_persons": {
		Method: "GET",
		Path:   "/api/projects/{projectId}/cohorts/{id}/persons/",
		PathMap: map[string]string{
			"{id}":        "id",
			"{projectId}": "project_id",
		},
		Query: []string{"limit", "offset"},
	},
	"posthog.get_current_user": {
		Method: "GET",
		Path:   "/api/users/@me/",
	},
	"posthog.get_dashboard": {
		Method: "GET",
		Path:   "/api/environments/{projectId}/dashboards/{id}/",
		PathMap: map[string]string{
			"{id}":        "id",
			"{projectId}": "project_id",
		},
	},
	"posthog.get_event_definition": {
		Method: "GET",
		Path:   "/api/projects/{projectId}/event_definitions/{id}/",
		PathMap: map[string]string{
			"{id}":        "id",
			"{projectId}": "project_id",
		},
	},
	"posthog.get_event_definition_by_name": {
		Method: "GET",
		Path:   "/api/projects/{projectId}/event_definitions/by_name/",
		PathMap: map[string]string{
			"{projectId}": "project_id",
		},
	},
	"posthog.get_event_definition_primary_properties": {
		Method: "GET",
		Path:   "/api/projects/{projectId}/event_definitions/primary_properties/",
		PathMap: map[string]string{
			"{projectId}": "project_id",
		},
	},
	"posthog.get_feature_flag": {
		Method: "GET",
		Path:   "/api/projects/{projectId}/feature_flags/{id}/",
		PathMap: map[string]string{
			"{id}":        "id",
			"{projectId}": "project_id",
		},
	},
	"posthog.get_feature_flag_dependent_flags": {
		Method: "GET",
		Path:   "/api/projects/{projectId}/feature_flags/{id}/dependent_flags/",
		PathMap: map[string]string{
			"{id}":        "id",
			"{projectId}": "project_id",
		},
	},
	"posthog.get_feature_flag_status": {
		Method: "GET",
		Path:   "/api/projects/{projectId}/feature_flags/{id}/status/",
		PathMap: map[string]string{
			"{id}":        "id",
			"{projectId}": "project_id",
		},
	},
	"posthog.get_feature_flags_local_evaluation": {
		Method: "GET",
		Path:   "/api/projects/{projectId}/feature_flags/local_evaluation/",
		PathMap: map[string]string{
			"{projectId}": "project_id",
		},
	},
	"posthog.get_insight": {
		Method: "GET",
		Path:   "/api/projects/{projectId}/insights/{id}/",
		PathMap: map[string]string{
			"{id}":        "id",
			"{projectId}": "project_id",
		},
	},
	"posthog.get_project": {
		Method: "GET",
		Path:   "/api/organizations/{organizationId}/projects/{id}/",
		PathMap: map[string]string{
			"{id}":             "id",
			"{organizationId}": "organization_id",
		},
	},
	"posthog.get_property_definition": {
		Method: "GET",
		Path:   "/api/projects/{projectId}/property_definitions/{id}/",
		PathMap: map[string]string{
			"{id}":        "id",
			"{projectId}": "project_id",
		},
	},
	"posthog.list_annotations": {
		Method: "GET",
		Path:   "/api/projects/{projectId}/annotations/",
		PathMap: map[string]string{
			"{projectId}": "project_id",
		},
		Query: []string{"limit", "offset", "search"},
	},
	"posthog.list_cohorts": {
		Method: "GET",
		Path:   "/api/projects/{projectId}/cohorts/",
		PathMap: map[string]string{
			"{projectId}": "project_id",
		},
		Query: []string{"limit", "offset"},
	},
	"posthog.list_dashboard_collaborators": {
		Method: "GET",
		Path:   "/api/environments/{projectId}/dashboards/{dashboardId}/collaborators/",
		PathMap: map[string]string{
			"{dashboardId}": "dashboard_id",
			"{projectId}":   "project_id",
		},
	},
	"posthog.list_dashboards": {
		Method: "GET",
		Path:   "/api/environments/{projectId}/dashboards/",
		PathMap: map[string]string{
			"{projectId}": "project_id",
		},
		Query: []string{"limit", "offset", "search"},
	},
	"posthog.list_event_definitions": {
		Method: "GET",
		Path:   "/api/projects/{projectId}/event_definitions/",
		PathMap: map[string]string{
			"{projectId}": "project_id",
		},
		Query: []string{"limit", "offset"},
	},
	"posthog.list_feature_flags": {
		Method: "GET",
		Path:   "/api/projects/{projectId}/feature_flags/",
		PathMap: map[string]string{
			"{projectId}": "project_id",
		},
		Query: []string{"limit", "offset", "search"},
	},
	"posthog.list_insights": {
		Method: "GET",
		Path:   "/api/projects/{projectId}/insights/",
		PathMap: map[string]string{
			"{projectId}": "project_id",
		},
		Query: []string{"limit", "offset"},
	},
	"posthog.list_projects": {
		Method: "GET",
		Path:   "/api/organizations/{organizationId}/projects/",
		PathMap: map[string]string{
			"{organizationId}": "organization_id",
		},
		Query: []string{"limit", "offset", "search"},
	},
	"posthog.list_property_definitions": {
		Method: "GET",
		Path:   "/api/projects/{projectId}/property_definitions/",
		PathMap: map[string]string{
			"{projectId}": "project_id",
		},
		Query: []string{"limit", "offset", "search"},
	},
	"posthog.move_dashboard_tile": {
		Method: "GET",
		Path:   "/api/environments/{projectId}/dashboards/{id}/move_tile/",
		PathMap: map[string]string{
			"{id}":        "id",
			"{projectId}": "project_id",
		},
	},
	"posthog.remove_dashboard_collaborator": {
		Method: "GET",
		Path:   "/api/environments/{projectId}/dashboards/{dashboardId}/collaborators/{userUuid}/",
		PathMap: map[string]string{
			"{dashboardId}": "dashboard_id",
			"{projectId}":   "project_id",
			"{userUuid}":    "user_uuid",
		},
	},
	"posthog.reorder_dashboard_tiles": {
		Method: "GET",
		Path:   "/api/environments/{projectId}/dashboards/{id}/reorder_tiles/",
		PathMap: map[string]string{
			"{id}":        "id",
			"{projectId}": "project_id",
		},
	},
	"posthog.run_dashboard_insights": {
		Method: "GET",
		Path:   "/api/environments/{projectId}/dashboards/{id}/run_insights/",
		PathMap: map[string]string{
			"{id}":        "id",
			"{projectId}": "project_id",
		},
	},
	"posthog.run_query": {
		Method: "POST",
		Path:   "/api/projects/{projectId}/query/",
		PathMap: map[string]string{
			"{projectId}": "project_id",
		},
		Body: []string{"project_id", "query", "async", "client_query_id", "filters_override", "limit_context", "name", "refresh", "variables_override"},
	},
	"posthog.update_annotation": {
		Method: "GET",
		Path:   "/api/projects/{projectId}/annotations/{id}/",
		PathMap: map[string]string{
			"{id}":        "id",
			"{projectId}": "project_id",
		},
	},
	"posthog.update_cohort": {
		Method: "GET",
		Path:   "/api/projects/{projectId}/cohorts/{id}/",
		PathMap: map[string]string{
			"{id}":        "id",
			"{projectId}": "project_id",
		},
	},
	"posthog.update_dashboard": {
		Method: "GET",
		Path:   "/api/environments/{projectId}/dashboards/{id}/",
		PathMap: map[string]string{
			"{id}":        "id",
			"{projectId}": "project_id",
		},
	},
	"posthog.update_event_definition": {
		Method: "GET",
		Path:   "/api/projects/{projectId}/event_definitions/{id}/",
		PathMap: map[string]string{
			"{id}":        "id",
			"{projectId}": "project_id",
		},
	},
	"posthog.update_feature_flag": {
		Method: "GET",
		Path:   "/api/projects/{projectId}/feature_flags/{id}/",
		PathMap: map[string]string{
			"{id}":        "id",
			"{projectId}": "project_id",
		},
	},
	"posthog.update_insight": {
		Method: "GET",
		Path:   "/api/projects/{projectId}/insights/{id}/",
		PathMap: map[string]string{
			"{id}":        "id",
			"{projectId}": "project_id",
		},
	},
	"posthog.update_property_definition": {
		Method: "GET",
		Path:   "/api/projects/{projectId}/property_definitions/{id}/",
		PathMap: map[string]string{
			"{id}":        "id",
			"{projectId}": "project_id",
		},
	},
}

type PostHogExecutor struct {
	client   *http.Client
	baseURL  string
	tokenURL string
}

func NewPostHogExecutor() *PostHogExecutor {
	return &PostHogExecutor{client: http.DefaultClient, baseURL: posthogAPIBaseURL, tokenURL: "https://oauth.posthog.com/oauth/token/"}
}

func (e *PostHogExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	route, ok := posthogRoutes[req.ActionID]
	if !ok {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	credential, err := providers.ReadOAuth2Credential(req.Credentials, "PostHog")
	if err != nil {
		return nil, err
	}
	secrets := credential.Secrets()
	tokenEndpoint := "https://oauth.posthog.com/oauth/token/"
	if credential.TokenURL != "" {
		tokenEndpoint = credential.TokenURL
	}
	token, err := providers.OAuth2AccessToken(ctx, e.client, "PostHog", providers.OAuth2TokenExchange{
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
	for _, field := range posthogRequiredFields[req.ActionID] {
		if err := posthogRequireField(input, field); err != nil {
			return nil, err
		}
	}
	for _, field := range route.ExtraRequired {
		if err := posthogRequireField(input, field); err != nil {
			return nil, err
		}
	}

	path := route.Path

	for _, key := range route.PathKeys {
		value, err := posthogPathValue(input, key)
		if err != nil {
			return nil, err
		}
		path = strings.ReplaceAll(path, "{"+key+"}", value)
	}
	for segment, key := range route.PathMap {
		value, err := posthogPathValue(input, key)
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

	body, err := posthogBuildBody(input, route)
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
		return nil, providers.ProviderRedactAll(providers.ProviderUpstreamError(raw, status, "", "PostHog"), secrets...)
	}
	if parseErr != nil {
		if len(strings.TrimSpace(string(raw))) == 0 {
			return map[string]any{}, nil
		}
		return nil, providers.ProviderRedactAll(contract.Errorf(contract.ErrProviderRequest, "PostHog"+" returned invalid JSON."), secrets...)
	}
	if route.OutputKey != "" {
		record, ok := payload.(map[string]any)
		if !ok {
			return nil, providers.ProviderRedactAll(providers.ProviderStatusError(http.StatusBadGateway, "PostHog"+" returned invalid JSON."), secrets...)
		}
		payload = record[route.OutputKey]
	}

	return payload, nil
}

func posthogBuildBody(input map[string]any, route PostHogRoute) (any, error) {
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

func posthogRequireField(input map[string]any, name string) error {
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

func posthogPathValue(input map[string]any, name string) (string, error) {
	if err := posthogRequireField(input, name); err != nil {
		return "", err
	}
	return strings.ReplaceAll(url.QueryEscape(providers.ProviderStringValue(input[name])), "+", "%20"), nil
}
