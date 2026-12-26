package productivity

import (
	"context"
	"net/http"
	"net/url"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const companycamAPIBaseURL = "https://api.companycam.com/v2"

// CompanycamExecutor implements CompanyCam company, user, project and tag actions.
type CompanycamExecutor struct {
	client  *http.Client
	baseURL string
}

func NewCompanycamExecutor() *CompanycamExecutor {
	return &CompanycamExecutor{client: http.DefaultClient, baseURL: companycamAPIBaseURL}
}

func (e *CompanycamExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	var method, path, key string
	var query url.Values
	var body map[string]any
	headers := map[string]string{"accept": "application/json"}

	switch req.ActionID {
	case "companycam.get_company":
		path, key = "/company", "company"
	case "companycam.get_current_user":
		path, key = "/users/current", "user"
	case "companycam.list_projects":
		path, key = "/projects", "projects"
		query = companycamPagination(req.Input)
		if value := providers.ProviderOptionalString(req.Input, "query"); value != "" {
			query.Set("query", value)
		}
		if value := providers.ProviderOptionalString(req.Input, "modifiedSince"); value != "" {
			query.Set("modified_since", value)
		}
	case "companycam.get_project", "companycam.update_project", "companycam.archive_project", "companycam.restore_project":
		id, err := companycamSegment(req.Input, "projectId")
		if err != nil {
			return nil, err
		}
		key = "project"
		switch req.ActionID {
		case "companycam.get_project":
			path = "/projects/" + id
		case "companycam.update_project":
			method, path = http.MethodPut, "/projects/"+id
			body = companycamProjectBody(req.Input)
		case "companycam.archive_project":
			method, path = http.MethodPatch, "/projects/"+id+"/archive"
		case "companycam.restore_project":
			method, path = http.MethodPut, "/projects/"+id+"/restore"
		}
	case "companycam.create_project":
		method, path, key, body = http.MethodPost, "/projects", "project", companycamProjectBody(req.Input)
		if email := providers.ProviderOptionalString(req.Input, "currentUserEmail"); email != "" {
			headers["x-companycam-user"] = email
		}
	case "companycam.list_users":
		path, key, query = "/users", "users", companycamPagination(req.Input)
	case "companycam.get_user":
		id, err := companycamSegment(req.Input, "userId")
		if err != nil {
			return nil, err
		}
		path, key = "/users/"+id, "user"
	case "companycam.list_tags":
		path, key, query = "/tags", "tags", companycamPagination(req.Input)
	case "companycam.get_tag", "companycam.update_tag", "companycam.delete_tag":
		id, err := companycamSegment(req.Input, "tagId")
		if err != nil {
			return nil, err
		}
		switch req.ActionID {
		case "companycam.get_tag":
			path, key = "/tags/"+id, "tag"
		case "companycam.update_tag":
			method, path, key = http.MethodPut, "/tags/"+id, "tag"
			body = companycamTagBody(req.Input)
		case "companycam.delete_tag":
			method, path = http.MethodDelete, "/tags/"+id
		}
	case "companycam.create_tag":
		method, path, key, body = http.MethodPost, "/tags", "tag", companycamTagBody(req.Input)
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	if method == "" {
		method = http.MethodGet
	}

	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "CompanyCam", providers.APIKeyHeader("authorization", "Bearer "))
	if err != nil {
		return nil, err
	}
	headers[auth.HeaderName] = auth.HeaderValue
	target := strings.TrimRight(e.baseURL, "/") + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  method,
		URL:     target,
		Body:    body,
		Headers: headers,
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	payload, parseErr := providers.ProviderJSONValue(raw)
	if status >= 400 {
		message := providers.ProviderRedactKey(companycamErrorMessage(payload, status), secret)
		return nil, providers.ProviderStatusError(status, message)
	}
	if parseErr != nil {
		return nil, providers.ProviderRedactError(parseErr, secret)
	}
	if method == http.MethodDelete {
		return map[string]any{"deleted": true, "raw": providers.ProviderNullableObject(payload)}, nil
	}
	if key == "projects" || key == "users" || key == "tags" {
		items, ok := payload.([]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "CompanyCam returned an invalid %s list.", key)
		}
		return map[string]any{key: items, "raw": items}, nil
	}
	record, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "CompanyCam returned a non-object JSON response.")
	}

	return map[string]any{key: record, "raw": record}, nil
}

func companycamErrorMessage(payload any, status int) string {
	if record, ok := payload.(map[string]any); ok {
		if errors, ok := record["errors"].([]any); ok {
			for _, item := range errors {
				if text, ok := item.(string); ok && strings.TrimSpace(text) != "" {
					return strings.TrimSpace(text)
				}
			}
		}
	}

	return providers.JSONAPIErrorMessage(payload, status, "CompanyCam", []string{"error", "message", "detail"})
}

func companycamSegment(input map[string]any, name string) (string, error) {
	value, err := providers.ProviderInputString(input, name)
	if err != nil {
		return "", err
	}
	if value == "." || value == ".." {
		return "", contract.Errorf(contract.ErrInvalidInput, "%s cannot be a dot path segment.", name)
	}

	return providers.JSEncode(value), nil
}

func companycamPagination(input map[string]any) url.Values {
	query := url.Values{}
	for _, pair := range [][2]string{{"page", "page"}, {"perPage", "per_page"}} {
		if value := providers.ProviderStringValue(input[pair[0]]); value != "" {
			query.Set(pair[1], value)
		}
	}

	return query
}

func companycamProjectBody(input map[string]any) map[string]any {
	body := map[string]any{}
	if name := providers.ProviderOptionalString(input, "name"); name != "" {
		body["name"] = name
	}
	if value := companycamRenameObject(input["address"], [][2]string{
		{"streetAddress1", "street_address_1"}, {"streetAddress2", "street_address_2"},
		{"city", "city"}, {"state", "state"}, {"postalCode", "postal_code"}, {"country", "country"},
	}); value != nil {
		body["address"] = value
	}
	if value := companycamRenameObject(input["coordinates"], [][2]string{{"lat", "lat"}, {"lon", "lon"}}); value != nil {
		body["coordinates"] = value
	}
	if raw, ok := input["geofence"].([]any); ok {
		geofence := make([]any, 0, len(raw))
		for _, item := range raw {
			geofence = append(geofence, companycamRenameObject(item, [][2]string{{"lat", "lat"}, {"lon", "lon"}}))
		}
		body["geofence"] = geofence
	}
	if value := companycamRenameObject(input["primaryContact"], [][2]string{
		{"name", "name"}, {"email", "email"}, {"phoneNumber", "phone_number"},
	}); value != nil {
		body["primary_contact"] = value
	}

	return body
}

func companycamRenameObject(value any, fields [][2]string) map[string]any {
	object, ok := value.(map[string]any)
	if !ok {
		return nil
	}
	out := map[string]any{}
	for _, pair := range fields {
		if field, ok := object[pair[0]]; ok && field != nil {
			out[pair[1]] = field
		}
	}

	return out
}

func companycamTagBody(input map[string]any) map[string]any {
	return map[string]any{"tag": map[string]any{"display_value": input["displayValue"]}}
}
