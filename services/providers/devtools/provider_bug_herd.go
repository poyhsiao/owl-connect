package devtools

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const bugHerdBaseURL = "https://www.bugherd.com"

type bugHerdExecutor struct {
	client              *http.Client
	baseURL             string
	AllowPrivateNetwork bool
}

func NewBugHerdExecutor() *bugHerdExecutor {
	return &bugHerdExecutor{client: http.DefaultClient, baseURL: bugHerdBaseURL, AllowPrivateNetwork: providers.AllowPrivateNetwork()}
}

func (e *bugHerdExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	switch req.ActionID {
	case "bug_herd.show_organization", "bug_herd.list_projects", "bug_herd.list_active_projects",
		"bug_herd.get_project", "bug_herd.create_project", "bug_herd.update_project",
		"bug_herd.list_project_tasks", "bug_herd.get_task", "bug_herd.create_task", "bug_herd.update_task",
		"bug_herd.list_comments", "bug_herd.create_comment", "bug_herd.list_attachments",
		"bug_herd.create_attachment_from_url":
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	auth, err := providers.ResolveAPIKey(req.Credentials, "BugHerd", providers.APIKeyBasic(":x"))
	if err != nil {
		return nil, err
	}
	input := req.Input

	switch req.ActionID {
	case "bug_herd.show_organization":
		return e.request(ctx, auth, http.MethodGet, "/api_v2/organization.json", nil, nil, false)
	case "bug_herd.list_projects", "bug_herd.list_active_projects":
		path := "/api_v2/projects.json"
		if req.ActionID == "bug_herd.list_active_projects" {
			path = "/api_v2/projects/active.json"
		}
		query, err := bugHerdPageQuery(input)
		if err != nil {
			return nil, err
		}
		return e.request(ctx, auth, http.MethodGet, path, query, nil, false)
	case "bug_herd.get_project":
		projectID, err := bugHerdRequiredPositiveInt(input, "project_id")
		if err != nil {
			return nil, err
		}
		return e.request(ctx, auth, http.MethodGet, "/api_v2/projects/"+strconv.Itoa(projectID)+".json", nil, nil, true)
	case "bug_herd.create_project":
		body, err := bugHerdProjectBody(input, true)
		if err != nil {
			return nil, err
		}
		return e.request(ctx, auth, http.MethodPost, "/api_v2/projects.json", nil, map[string]any{"project": body}, false)
	case "bug_herd.update_project":
		projectID, err := bugHerdRequiredPositiveInt(input, "project_id")
		if err != nil {
			return nil, err
		}
		body, err := bugHerdProjectBody(input, false)
		if err != nil {
			return nil, err
		}
		return e.request(ctx, auth, http.MethodPut, "/api_v2/projects/"+strconv.Itoa(projectID)+".json", nil, map[string]any{"project": body}, true)
	case "bug_herd.list_project_tasks":
		projectID, err := bugHerdRequiredPositiveInt(input, "project_id")
		if err != nil {
			return nil, err
		}
		query := url.Values{}
		for _, name := range []string{"updated_since", "created_since", "status", "priority", "tag", "external_id"} {
			if value := bugHerdOptionalString(input, name); value != "" {
				query.Set(name, value)
			}
		}
		for _, name := range []string{"assigned_to_id", "page"} {
			if value, ok, err := bugHerdOptionalPositiveInt(input, name); err != nil {
				return nil, err
			} else if ok {
				query.Set(name, strconv.Itoa(value))
			}
		}
		return e.request(ctx, auth, http.MethodGet, "/api_v2/projects/"+strconv.Itoa(projectID)+"/tasks.json", query, nil, true)
	case "bug_herd.get_task":
		projectID, taskID, err := bugHerdTaskIDs(input)
		if err != nil {
			return nil, err
		}
		return e.request(ctx, auth, http.MethodGet, bugHerdTaskPath(projectID, taskID, ".json"), nil, nil, true)
	case "bug_herd.create_task":
		projectID, err := bugHerdRequiredPositiveInt(input, "project_id")
		if err != nil {
			return nil, err
		}
		body, err := bugHerdTaskBody(input, true)
		if err != nil {
			return nil, err
		}
		return e.request(ctx, auth, http.MethodPost, "/api_v2/projects/"+strconv.Itoa(projectID)+"/tasks.json", nil, map[string]any{"task": body}, true)
	case "bug_herd.update_task":
		projectID, taskID, err := bugHerdTaskIDs(input)
		if err != nil {
			return nil, err
		}
		body, err := bugHerdTaskBody(input, false)
		if err != nil {
			return nil, err
		}
		return e.request(ctx, auth, http.MethodPut, bugHerdTaskPath(projectID, taskID, ".json"), nil, map[string]any{"task": body}, true)
	case "bug_herd.list_comments":
		projectID, taskID, err := bugHerdTaskIDs(input)
		if err != nil {
			return nil, err
		}
		return e.request(ctx, auth, http.MethodGet, bugHerdTaskPath(projectID, taskID, "/comments.json"), nil, nil, true)
	case "bug_herd.create_comment":
		projectID, taskID, err := bugHerdTaskIDs(input)
		if err != nil {
			return nil, err
		}
		text, err := bugHerdRequiredString(input, "text")
		if err != nil {
			return nil, err
		}
		body := map[string]any{"text": text}
		if value, ok, err := bugHerdOptionalPositiveInt(input, "user_id"); err != nil {
			return nil, err
		} else if ok {
			body["user_id"] = value
		}
		if value := bugHerdOptionalString(input, "email"); value != "" {
			body["email"] = value
		}
		if value, ok := input["is_private"].(bool); ok {
			body["is_private"] = value
		}
		return e.request(ctx, auth, http.MethodPost, bugHerdTaskPath(projectID, taskID, "/comments.json"), nil, map[string]any{"comment": body}, true)
	case "bug_herd.list_attachments":
		projectID, taskID, err := bugHerdTaskIDs(input)
		if err != nil {
			return nil, err
		}
		return e.request(ctx, auth, http.MethodGet, bugHerdTaskPath(projectID, taskID, "/attachments.json"), nil, nil, true)
	default:
		projectID, taskID, err := bugHerdTaskIDs(input)
		if err != nil {
			return nil, err
		}
		fileName, err := bugHerdRequiredString(input, "file_name")
		if err != nil {
			return nil, err
		}
		target, err := bugHerdRequiredString(input, "url")
		if err != nil {
			return nil, err
		}
		target, err = e.publicURL(target)
		if err != nil {
			return nil, err
		}
		return e.request(ctx, auth, http.MethodPost, bugHerdTaskPath(projectID, taskID, "/attachments.json"), nil,
			map[string]any{"attachment": map[string]any{"file_name": fileName, "url": target}}, true)
	}
}

func (e *bugHerdExecutor) request(ctx context.Context, auth providers.APIKeyAuth, method, path string, query url.Values, body any, notFoundAsInvalidInput bool) (any, error) {
	target := e.baseURL + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	headers := map[string]string{
		"Accept":        "application/json",
		auth.HeaderName: auth.HeaderValue,
		"User-Agent":    providers.ProviderUserAgent,
	}
	call := providers.ProviderCall{Method: method, URL: target, Headers: headers}
	if body != nil {
		call.Body = body
		headers["Content-Type"] = "application/json"
	}

	raw, status, err := providers.DoProviderCall(ctx, e.client, call)
	if err != nil {
		return nil, providers.ProviderRedactError(err, auth.HeaderValue)
	}
	if status < 200 || status >= 300 {
		return nil, providers.ProviderRedactError(bugHerdError(status, raw, notFoundAsInvalidInput), auth.HeaderValue)
	}
	if strings.TrimSpace(string(raw)) == "" {
		return nil, contract.Errorf(contract.ErrProviderRequest, "BugHerd returned an invalid payload")
	}
	var payload any
	if err := json.Unmarshal(raw, &payload); err != nil {
		return nil, contract.Errorf(contract.ErrProviderRequest, "BugHerd returned invalid JSON")
	}
	record, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "BugHerd returned an invalid payload")
	}

	return record, nil
}

func (e *bugHerdExecutor) publicURL(value string) (string, error) {
	parsed, err := url.Parse(strings.TrimSpace(value))
	if err != nil || parsed.Host == "" || (parsed.Scheme != "http" && parsed.Scheme != "https") {
		return "", contract.Errorf(contract.ErrInvalidInput, "url must be an absolute http(s) URL.")
	}
	if !e.AllowPrivateNetwork {
		if err := providers.CheckPublicProviderTarget(parsed.Hostname()); err != nil {
			return "", contract.Errorf(contract.ErrInvalidInput, "url must not target a private address.")
		}
	}

	return parsed.String(), nil
}

func bugHerdError(status int, raw []byte, notFoundAsInvalidInput bool) error {
	message := bugHerdErrorMessage(raw)
	if message == "" {
		message = "BugHerd request failed with status " + strconv.Itoa(status)
	}
	switch {
	case status == http.StatusTooManyRequests:
		return providers.ProviderStatusError(http.StatusTooManyRequests, message)
	case status == http.StatusUnauthorized || status == http.StatusForbidden:
		return providers.ProviderStatusError(http.StatusUnauthorized, message)
	case status == http.StatusNotFound && notFoundAsInvalidInput:
		return providers.ProviderStatusError(http.StatusBadRequest, message)
	case status >= 400 && status < 500:
		return providers.ProviderStatusError(http.StatusBadRequest, message)
	case status >= 500:
		return providers.ProviderStatusError(http.StatusBadGateway, message)
	default:
		return providers.ProviderStatusError(status, message)
	}
}

func bugHerdErrorMessage(raw []byte) string {
	if text := strings.TrimSpace(string(raw)); text != "" {
		var payload any
		if json.Unmarshal(raw, &payload) == nil {
			if record, ok := payload.(map[string]any); ok {
				candidates := []any{record["error"], record["message"], record["errors"]}
				if meta, ok := record["meta"].(map[string]any); ok {
					candidates = append(candidates, meta["error"], meta["message"])
				}
				for _, candidate := range candidates {
					if text, ok := candidate.(string); ok && strings.TrimSpace(text) != "" {
						return strings.TrimSpace(text)
					}
					if items, ok := candidate.([]any); ok && len(items) > 0 {
						parts := make([]string, 0, len(items))
						for _, item := range items {
							parts = append(parts, bugHerdValueString(item))
						}
						return strings.Join(parts, ", ")
					}
				}
			}
		}
		return text
	}

	return ""
}

func bugHerdValueString(value any) string {
	switch typed := value.(type) {
	case string:
		return typed
	case float64:
		return strconv.FormatFloat(typed, 'f', -1, 64)
	case bool:
		return strconv.FormatBool(typed)
	case nil:
		return ""
	default:
		encoded, _ := json.Marshal(typed)
		return string(encoded)
	}
}

func bugHerdPageQuery(input map[string]any) (url.Values, error) {
	query := url.Values{}
	if value, ok, err := bugHerdOptionalPositiveInt(input, "page"); err != nil {
		return nil, err
	} else if ok {
		query.Set("page", strconv.Itoa(value))
	}

	return query, nil
}

func bugHerdProjectBody(input map[string]any, required bool) (map[string]any, error) {
	body := map[string]any{}
	for _, name := range []string{"name", "devurl"} {
		value := bugHerdOptionalString(input, name)
		if required && value == "" {
			return nil, contract.Errorf(contract.ErrInvalidInput, "%s is required", name)
		}
		if value != "" {
			body[name] = value
		}
	}
	for _, name := range []string{"is_active", "is_public", "has_custom_columns", "guests_see_guests"} {
		if value, ok := input[name].(bool); ok {
			body[name] = value
		}
	}

	return body, nil
}

func bugHerdTaskBody(input map[string]any, requireDescription bool) (map[string]any, error) {
	body := map[string]any{}
	description := bugHerdOptionalString(input, "description")
	if requireDescription && description == "" {
		return nil, contract.Errorf(contract.ErrInvalidInput, "description is required")
	}
	if description != "" {
		body["description"] = description
	}
	for _, name := range []string{
		"priority", "status", "requester_email", "assigned_to_email", "external_id", "site", "url", "updater_email",
	} {
		if value := bugHerdOptionalString(input, name); value != "" {
			body[name] = value
		}
	}
	for _, name := range []string{"requester_id", "unassign_user"} {
		if value, ok, err := bugHerdOptionalPositiveInt(input, name); err != nil {
			return nil, err
		} else if ok {
			body[name] = value
		}
	}
	if value, present := input["assigned_to_id"]; present {
		if value == nil {
			body["assigned_to_id"] = nil
		} else if number, ok, err := bugHerdPositiveInt(value, "assigned_to_id"); err != nil {
			return nil, err
		} else if ok {
			body["assigned_to_id"] = number
		}
	}
	if value, present := input["tag_names"]; present && value != nil {
		items, ok := value.([]any)
		if !ok || len(items) == 0 {
			return nil, contract.Errorf(contract.ErrInvalidInput, "tag_names must be a non-empty string array")
		}
		tags := make([]string, 0, len(items))
		for _, item := range items {
			text, ok := item.(string)
			if !ok || strings.TrimSpace(text) == "" {
				return nil, contract.Errorf(contract.ErrInvalidInput, "tag_names must be a non-empty string array")
			}
			tags = append(tags, text)
		}
		body["tag_names"] = tags
	}

	return body, nil
}

func bugHerdTaskIDs(input map[string]any) (int, int, error) {
	projectID, err := bugHerdRequiredPositiveInt(input, "project_id")
	if err != nil {
		return 0, 0, err
	}
	taskID, err := bugHerdRequiredPositiveInt(input, "task_id")
	if err != nil {
		return 0, 0, err
	}

	return projectID, taskID, nil
}

func bugHerdTaskPath(projectID, taskID int, suffix string) string {
	return "/api_v2/projects/" + strconv.Itoa(projectID) + "/tasks/" + strconv.Itoa(taskID) + suffix
}

func bugHerdRequiredString(input map[string]any, field string) (string, error) {
	value, ok := input[field].(string)
	if !ok || strings.TrimSpace(value) == "" {
		return "", contract.Errorf(contract.ErrInvalidInput, "%s is required", field)
	}

	return value, nil
}

func bugHerdOptionalString(input map[string]any, field string) string {
	value, ok := input[field].(string)
	if !ok || strings.TrimSpace(value) == "" {
		return ""
	}

	return value
}

func bugHerdRequiredPositiveInt(input map[string]any, field string) (int, error) {
	value, ok, err := bugHerdPositiveInt(input[field], field)
	if err != nil {
		return 0, err
	}
	if !ok {
		return 0, contract.Errorf(contract.ErrInvalidInput, "%s must be a positive integer", field)
	}

	return value, nil
}

func bugHerdOptionalPositiveInt(input map[string]any, field string) (int, bool, error) {
	value, present := input[field]
	if !present || value == nil || value == "" {
		return 0, false, nil
	}

	return bugHerdPositiveInt(value, field)
}

func bugHerdPositiveInt(value any, field string) (int, bool, error) {
	number := 0.0
	switch typed := value.(type) {
	case float64:
		number = typed
	case string:
		parsed, err := strconv.ParseFloat(strings.TrimSpace(typed), 64)
		if err != nil {
			return 0, false, contract.Errorf(contract.ErrInvalidInput, "%s must be a positive integer", field)
		}
		number = parsed
	default:
		return 0, false, nil
	}
	if number != float64(int(number)) || number <= 0 {
		return 0, false, contract.Errorf(contract.ErrInvalidInput, "%s must be a positive integer", field)
	}

	return int(number), true, nil
}
