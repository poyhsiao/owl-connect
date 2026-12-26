package devtools

import (
	"context"
	"net/http"
	"net/url"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const feltDefaultBaseURL = "https://felt.com/api/v2"

type feltExecutor struct {
	client  *http.Client
	baseURL string
}

func NewFeltExecutor() *feltExecutor {
	return &feltExecutor{client: http.DefaultClient, baseURL: feltDefaultBaseURL}
}

func (e *feltExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Felt", providers.APIKeyHeader("Authorization", "Bearer "))
	if err != nil {
		return nil, err
	}

	method := http.MethodGet
	path := ""
	query := url.Values{}
	var body map[string]any
	wrapper := ""
	outputArray := false
	deletedObject := ""

	switch req.ActionID {
	case "felt.get_current_user":
		path, wrapper = "/user", "user"
	case "felt.list_projects":
		path, wrapper, outputArray = "/projects", "projects", true
		if value := providers.ProviderOptionalString(req.Input, "workspace_id"); value != "" {
			query.Set("workspace_id", value)
		}
	case "felt.create_project":
		method, path, wrapper = http.MethodPost, "/projects", "project"
		body = feltFields(req.Input, []string{"name", "visibility", "max_inherited_permission"})
	case "felt.get_project":
		id, err := providers.ProviderInputString(req.Input, "project_id")
		if err != nil {
			return nil, err
		}
		path, wrapper = "/projects/"+providers.JSEncode(id), "project"
	case "felt.update_project":
		id, err := providers.ProviderInputString(req.Input, "project_id")
		if err != nil {
			return nil, err
		}
		method, path, wrapper = http.MethodPost, "/projects/"+providers.JSEncode(id)+"/update", "project"
		body = feltFields(req.Input, []string{"name", "visibility", "max_inherited_permission"})
	case "felt.delete_project":
		id, err := providers.ProviderInputString(req.Input, "project_id")
		if err != nil {
			return nil, err
		}
		method, path, deletedObject = http.MethodDelete, "/projects/"+providers.JSEncode(id), "project"
	case "felt.create_map":
		method, path, wrapper = http.MethodPost, "/maps", "map"
		body, err = feltCreateMapBody(req.Input)
		if err != nil {
			return nil, err
		}
	case "felt.get_map":
		id, err := providers.ProviderInputString(req.Input, "map_id")
		if err != nil {
			return nil, err
		}
		path, wrapper = "/maps/"+providers.JSEncode(id), "map"
	case "felt.update_map":
		id, err := providers.ProviderInputString(req.Input, "map_id")
		if err != nil {
			return nil, err
		}
		method, path, wrapper = http.MethodPost, "/maps/"+providers.JSEncode(id)+"/update", "map"
		body = feltFields(req.Input, []string{"title", "description", "public_access", "basemap", "table_settings", "viewer_permissions"})
	case "felt.duplicate_map":
		id, err := providers.ProviderInputString(req.Input, "map_id")
		if err != nil {
			return nil, err
		}
		method, path, wrapper = http.MethodPost, "/maps/"+providers.JSEncode(id)+"/duplicate", "map"
		body = feltFields(req.Input, []string{"title", "destination"})
	case "felt.move_map":
		id, err := providers.ProviderInputString(req.Input, "map_id")
		if err != nil {
			return nil, err
		}
		method, path, wrapper = http.MethodPost, "/maps/"+providers.JSEncode(id)+"/move", "map"
		body = feltFields(req.Input, []string{"project_id", "folder_id"})
	case "felt.delete_map":
		id, err := providers.ProviderInputString(req.Input, "map_id")
		if err != nil {
			return nil, err
		}
		method, path, deletedObject = http.MethodDelete, "/maps/"+providers.JSEncode(id), "map"
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	target := strings.TrimRight(e.baseURL, "/") + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	call := providers.ProviderCall{
		Method:  method,
		URL:     target,
		Headers: map[string]string{"Authorization": auth.HeaderValue},
	}
	if body != nil {
		call.Body = body
	}

	raw, status, err := providers.DoProviderCall(ctx, e.client, call)
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	value, err := providers.ProviderJSONValue(raw)
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	if status < 200 || status >= 300 {
		return nil, providers.ProviderStatusError(status, providers.ProviderRedactKey(feltErrorMessage(value), secret))
	}
	if deletedObject != "" {
		id := ""
		if req.ActionID == "felt.delete_map" {
			id = providers.ProviderOptionalString(req.Input, "map_id")
		} else {
			id = providers.ProviderOptionalString(req.Input, "project_id")
		}
		return map[string]any{"id": id, "object": deletedObject, "deleted": true}, nil
	}
	if outputArray {
		items, ok := value.([]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Felt returned an invalid project list payload.")
		}
		return map[string]any{wrapper: items}, nil
	}
	record, ok := value.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Felt returned a non-object JSON response.")
	}
	if wrapper == "" {
		return record, nil
	}

	return map[string]any{wrapper: record}, nil
}

func feltFields(input map[string]any, fields []string) map[string]any {
	out := map[string]any{}
	for _, key := range fields {
		if value, ok := input[key]; ok && value != nil {
			out[key] = value
		}
	}

	return out
}

func feltCreateMapBody(input map[string]any) (map[string]any, error) {
	body := feltFields(input, []string{"title", "description", "public_access", "basemap", "workspace_id", "layer_urls"})
	for _, key := range []string{"lat", "lon", "zoom"} {
		value, ok, err := providers.ProviderOptionalNumber(input, key)
		if err != nil {
			return nil, err
		}
		if ok {
			body[key] = value
		}
	}

	return body, nil
}

func feltErrorMessage(value any) string {
	record, ok := value.(map[string]any)
	if !ok {
		return ""
	}
	if errors, ok := record["errors"].([]any); ok && len(errors) > 0 {
		if first, ok := errors[0].(map[string]any); ok {
			for _, key := range []string{"detail", "title"} {
				if message, ok := first[key].(string); ok && message != "" {
					return message
				}
			}
		}
	}
	if message, ok := record["message"].(string); ok {
		return message
	}

	return ""
}
