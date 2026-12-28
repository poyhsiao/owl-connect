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

const supabaseAPIBaseURL = "https://api.supabase.com/v1"

type SupabaseRoute struct {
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

var supabaseRequiredFields = map[string][]string{
	"supabase.create_project_api_key":     []string{"projectRef", "name", "type"},
	"supabase.delete_project_api_key":     []string{"projectRef", "apiKeyId"},
	"supabase.delete_project_secrets":     []string{"projectRef", "names"},
	"supabase.download_storage_object":    []string{"projectRef", "bucketId", "objectPath"},
	"supabase.generate_typescript_types":  []string{"projectRef"},
	"supabase.get_edge_function":          []string{"projectRef", "functionSlug"},
	"supabase.get_organization":           []string{"organizationSlug"},
	"supabase.get_project":                []string{"projectRef"},
	"supabase.get_project_api_key":        []string{"projectRef", "apiKeyId"},
	"supabase.get_project_health":         []string{"projectRef", "services"},
	"supabase.list_available_regions":     []string{"organizationSlug"},
	"supabase.list_edge_functions":        []string{"projectRef"},
	"supabase.list_organization_members":  []string{"organizationSlug"},
	"supabase.list_organization_projects": []string{"organizationSlug"},
	"supabase.list_organizations":         nil,
	"supabase.list_project_api_keys":      []string{"projectRef"},
	"supabase.list_project_secrets":       []string{"projectRef"},
	"supabase.list_projects":              nil,
	"supabase.list_storage_buckets":       []string{"projectRef"},
	"supabase.run_read_only_query":        []string{"projectRef", "query"},
	"supabase.update_project_api_key":     []string{"projectRef", "apiKeyId"},
	"supabase.upload_storage_object":      []string{"projectRef", "bucketId", "objectPath", "file"},
	"supabase.upsert_project_secrets":     []string{"projectRef", "secrets"},
}

var supabaseRoutes = map[string]SupabaseRoute{
	"supabase.create_project_api_key": {
		Method: "POST",
		Path:   "/create-project-api-key",
		Body:   []string{"projectRef", "name", "type", "description", "reveal", "secretJwtTemplate"},
	},
	"supabase.delete_project_api_key": {
		Method: "DELETE",
		Path:   "/delete-project-api-key",
		Body:   []string{"projectRef", "apiKeyId", "reveal", "wasCompromised", "reason"},
	},
	"supabase.delete_project_secrets": {
		Method: "DELETE",
		Path:   "/delete-project-secrets",
		Body:   []string{"projectRef", "names"},
	},
	"supabase.download_storage_object": {
		Method: "GET",
		Path:   "/download-storage-object",
		Query:  []string{"projectRef", "bucketId", "objectPath"},
	},
	"supabase.generate_typescript_types": {
		Method: "GET",
		Path:   "/generate-typescript-types",
		Query:  []string{"projectRef"},
	},
	"supabase.get_edge_function": {
		Method: "GET",
		Path:   "/get-edge-function",
		Query:  []string{"projectRef", "functionSlug"},
	},
	"supabase.get_organization": {
		Method: "GET",
		Path:   "/get-organization",
		Query:  []string{"organizationSlug"},
	},
	"supabase.get_project": {
		Method: "GET",
		Path:   "/get-project",
		Query:  []string{"projectRef"},
	},
	"supabase.get_project_api_key": {
		Method: "GET",
		Path:   "/get-project-api-key",
		Query:  []string{"projectRef", "apiKeyId"},
	},
	"supabase.get_project_health": {
		Method: "GET",
		Path:   "/get-project-health",
		Query:  []string{"projectRef", "services"},
	},
	"supabase.list_available_regions": {
		Method: "GET",
		Path:   "/list-available-regions",
		Query:  []string{"organizationSlug"},
	},
	"supabase.list_edge_functions": {
		Method: "GET",
		Path:   "/list-edge-functions",
		Query:  []string{"projectRef"},
	},
	"supabase.list_organization_members": {
		Method: "GET",
		Path:   "/list-organization-members",
		Query:  []string{"organizationSlug"},
	},
	"supabase.list_organization_projects": {
		Method: "GET",
		Path:   "/list-organization-projects",
		Query:  []string{"organizationSlug", "offset", "limit", "sort"},
	},
	"supabase.list_organizations": {
		Method: "GET",
		Path:   "/list-organizations",
	},
	"supabase.list_project_api_keys": {
		Method: "GET",
		Path:   "/list-project-api-keys",
		Query:  []string{"projectRef"},
	},
	"supabase.list_project_secrets": {
		Method: "GET",
		Path:   "/list-project-secrets",
		Query:  []string{"projectRef"},
	},
	"supabase.list_projects": {
		Method: "GET",
		Path:   "/list-projects",
	},
	"supabase.list_storage_buckets": {
		Method: "GET",
		Path:   "/list-storage-buckets",
		Query:  []string{"projectRef"},
	},
	"supabase.run_read_only_query": {
		Method: "GET",
		Path:   "/run-read-only-query",
		Query:  []string{"projectRef", "query"},
	},
	"supabase.update_project_api_key": {
		Method: "PATCH",
		Path:   "/update-project-api-key",
		Body:   []string{"projectRef", "apiKeyId", "name", "description", "reveal", "secretJwtTemplate"},
	},
	"supabase.upload_storage_object": {
		Method: "POST",
		Path:   "/upload-storage-object",
		Body:   []string{"projectRef", "bucketId", "objectPath", "file", "apiKeyId", "contentType", "upsert", "cacheControl"},
	},
	"supabase.upsert_project_secrets": {
		Method: "POST",
		Path:   "/upsert-project-secrets",
		Body:   []string{"projectRef", "secrets"},
	},
}

type SupabaseExecutor struct {
	client   *http.Client
	baseURL  string
	tokenURL string
}

func NewSupabaseExecutor() *SupabaseExecutor {
	return &SupabaseExecutor{client: http.DefaultClient, baseURL: supabaseAPIBaseURL, tokenURL: "https://api.supabase.com/v1/oauth/token"}
}

func (e *SupabaseExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	route, ok := supabaseRoutes[req.ActionID]
	if !ok {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	credential, err := providers.ReadOAuth2Credential(req.Credentials, "Supabase")
	if err != nil {
		return nil, err
	}
	secrets := credential.Secrets()
	tokenEndpoint := "https://api.supabase.com/v1/oauth/token"
	if credential.TokenURL != "" {
		tokenEndpoint = credential.TokenURL
	}
	token, err := providers.OAuth2AccessToken(ctx, e.client, "Supabase", providers.OAuth2TokenExchange{
		URL: tokenEndpoint,
	}, credential)
	if err != nil {
		return nil, err
	}

	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	for _, field := range supabaseRequiredFields[req.ActionID] {
		if err := supabaseRequireField(input, field); err != nil {
			return nil, err
		}
	}
	for _, field := range route.ExtraRequired {
		if err := supabaseRequireField(input, field); err != nil {
			return nil, err
		}
	}

	path := route.Path

	for _, key := range route.PathKeys {
		value, err := supabasePathValue(input, key)
		if err != nil {
			return nil, err
		}
		path = strings.ReplaceAll(path, "{"+key+"}", value)
	}
	for segment, key := range route.PathMap {
		value, err := supabasePathValue(input, key)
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

	body, err := supabaseBuildBody(input, route)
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
		return nil, providers.ProviderRedactAll(providers.ProviderUpstreamError(raw, status, "", "Supabase"), secrets...)
	}
	if parseErr != nil {
		if len(strings.TrimSpace(string(raw))) == 0 {
			return map[string]any{}, nil
		}
		return nil, providers.ProviderRedactAll(contract.Errorf(contract.ErrProviderRequest, "Supabase"+" returned invalid JSON."), secrets...)
	}
	if route.OutputKey != "" {
		record, ok := payload.(map[string]any)
		if !ok {
			return nil, providers.ProviderRedactAll(providers.ProviderStatusError(http.StatusBadGateway, "Supabase"+" returned invalid JSON."), secrets...)
		}
		payload = record[route.OutputKey]
	}

	return payload, nil
}

func supabaseBuildBody(input map[string]any, route SupabaseRoute) (any, error) {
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

func supabaseRequireField(input map[string]any, name string) error {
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

func supabasePathValue(input map[string]any, name string) (string, error) {
	if err := supabaseRequireField(input, name); err != nil {
		return "", err
	}
	return strings.ReplaceAll(url.QueryEscape(providers.ProviderStringValue(input[name])), "+", "%20"), nil
}
