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

const planeDefaultBaseURL = "https://api.plane.so"

type planeExecutor struct {
	client  *http.Client
	baseURL string
}

func NewPlaneExecutor() *planeExecutor {
	return &planeExecutor{client: http.DefaultClient, baseURL: planeDefaultBaseURL}
}

func (e *planeExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	secret, err := providers.ProviderAPIKey(req.Credentials, "Plane", true)
	if err != nil {
		return nil, err
	}
	if secret == "" {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The Plane Connection credential needs an apiKey.")
	}
	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	var method, path string
	var query url.Values
	var body map[string]any
	projectScoped := false
	switch req.ActionID {
	case "plane.get_current_user":
		path = "/api/v1/users/me/"
	case "plane.list_projects":
		slug, err := providers.ProviderInputString(input, "workspace_slug")
		if err != nil {
			return nil, err
		}
		path = "/api/v1/workspaces/" + url.PathEscape(slug) + "/projects/"
		query = planePagination(input)
	case "plane.get_project":
		slug, err := providers.ProviderInputString(input, "workspace_slug")
		if err != nil {
			return nil, err
		}
		projectID, err := providers.ProviderInputString(input, "project_id")
		if err != nil {
			return nil, err
		}
		path = "/api/v1/workspaces/" + url.PathEscape(slug) + "/projects/" + url.PathEscape(projectID) + "/"
	case "plane.list_work_items", "plane.create_work_item":
		path, err = planeProjectPath(input, "work-items")
		if err != nil {
			return nil, err
		}
		if req.ActionID == "plane.create_work_item" {
			method = http.MethodPost
			body = planeWorkItemBody(input)
		} else {
			query = planePagination(input)
			planeSetQuery(query, input, "external_id", "external_id")
			planeSetQuery(query, input, "external_source", "external_source")
		}
	case "plane.get_work_item", "plane.update_work_item", "plane.delete_work_item":
		projectPath, err := planeProjectPath(input, "work-items")
		if err != nil {
			return nil, err
		}
		workItemID, err := providers.ProviderInputString(input, "work_item_id")
		if err != nil {
			return nil, err
		}
		path = projectPath + url.PathEscape(workItemID) + "/"
		switch req.ActionID {
		case "plane.get_work_item":
			query = planePagination(input)
			planeSetQuery(query, input, "external_id", "external_id")
			planeSetQuery(query, input, "external_source", "external_source")
		case "plane.update_work_item":
			method = http.MethodPatch
			body = planeWorkItemBody(input)
		default:
			method = http.MethodDelete
		}
	case "plane.list_states", "plane.list_labels", "plane.list_project_members":
		resource := map[string]string{
			"plane.list_states": "states", "plane.list_labels": "labels", "plane.list_project_members": "project-members",
		}[req.ActionID]
		var err error
		path, err = planeProjectPath(input, resource)
		if err != nil {
			return nil, err
		}
		query = planePagination(input)
		projectScoped = true
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	if method == "" {
		method = http.MethodGet
	}
	var rawBody string
	headers := map[string]string{"accept": "application/json", "X-API-Key": secret}
	if body != nil {
		encoded, err := json.Marshal(body)
		if err != nil {
			return nil, contract.Errorf(contract.ErrInvalidInput, "Plane request body is invalid.")
		}
		rawBody = string(encoded)
		headers["content-type"] = "application/json"
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  method,
		URL:     providers.ProviderURL(strings.TrimRight(e.baseURL, "/"), path, query),
		Headers: headers,
		RawBody: rawBody,
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	if status < 200 || status >= 300 {
		message := providers.ProviderExtractErrorMessage(raw)
		if message == "" {
			message = "Plane API request failed"
		}
		return nil, providers.ProviderRedactError(providers.ProviderStatusError(status, message), secret)
	}
	if req.ActionID == "plane.delete_work_item" {
		return map[string]any{"deleted": true}, nil
	}
	payload, err := providers.ProviderJSONValue(raw)
	if err != nil {
		return nil, contract.Errorf(contract.ErrProviderRequest, "plane returned malformed JSON.")
	}
	switch req.ActionID {
	case "plane.get_current_user", "plane.get_project", "plane.get_work_item", "plane.create_work_item", "plane.update_work_item":
		return map[string]any{"item": payload}, nil
	case "plane.list_project_members":
		if object, ok := payload.(map[string]any); ok {
			if members, ok := object["results"].([]any); ok {
				return map[string]any{"members": members}, nil
			}
		}
		members := make([]any, 0)
		if items, ok := payload.([]any); ok {
			for _, item := range items {
				if nested, ok := item.([]any); ok {
					members = append(members, nested...)
				} else {
					members = append(members, item)
				}
			}
		}
		return map[string]any{"members": members}, nil
	default:
		_ = projectScoped
		return payload, nil
	}
}

func planeProjectPath(input map[string]any, resource string) (string, error) {
	slug, err := providers.ProviderInputString(input, "workspace_slug")
	if err != nil {
		return "", err
	}
	projectID, err := providers.ProviderInputString(input, "project_id")
	if err != nil {
		return "", err
	}
	return "/api/v1/workspaces/" + url.PathEscape(slug) + "/projects/" + url.PathEscape(projectID) + "/" + resource + "/", nil
}

func planePagination(input map[string]any) url.Values {
	query := url.Values{}
	planeSetQuery(query, input, "cursor", "cursor")
	planeSetQuery(query, input, "fields", "fields")
	planeSetQuery(query, input, "expand", "expand")
	planeSetQuery(query, input, "order_by", "order_by")
	if perPage, ok, err := providers.ProviderOptionalNumber(input, "per_page"); err == nil && ok {
		query.Set("per_page", providers.ProviderStringValue(perPage))
	}
	return query
}

func planeSetQuery(query url.Values, input map[string]any, field, name string) {
	if value := providers.ProviderOptionalString(input, field); value != "" {
		query.Set(name, value)
	}
}

func planeWorkItemBody(input map[string]any) map[string]any {
	body := map[string]any{}
	for _, field := range []string{
		"assignees", "labels", "type_id", "parent", "deleted_at", "point", "name",
		"description_html", "description_stripped", "priority", "start_date", "target_date",
		"sequence_id", "sort_order", "completed_at", "archived_at", "last_activity_at",
		"is_draft", "external_source", "external_id", "created_by", "state", "estimate_point", "type",
	} {
		if value, exists := input[field]; exists && value != nil {
			body[field] = value
		}
	}
	return body
}
