package ai

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

// labelStudioExecutor implements the Label Studio project and task actions.
type labelStudioExecutor struct {
	client              *http.Client
	AllowPrivateNetwork bool
}

func NewLabelStudioExecutor() *labelStudioExecutor {
	return &labelStudioExecutor{client: http.DefaultClient, AllowPrivateNetwork: providers.AllowPrivateNetwork()}
}

func (e *labelStudioExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Label Studio", providers.APIKeyHeader("Authorization", "Token "))
	if err != nil {
		return nil, err
	}
	var credential struct {
		BaseURL string `json:"baseUrl"`
	}
	if err := json.Unmarshal([]byte(req.Credentials), &credential); err != nil {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The Label Studio Connection credential must be JSON with baseUrl.")
	}
	baseURL, err := labelStudioBaseURL(credential.BaseURL, e.AllowPrivateNetwork)
	if err != nil {
		return nil, err
	}

	var method, path string
	query := url.Values{}
	var body any
	var key string
	switch req.ActionID {
	case "label_studio.get_current_user":
		path, key = "/api/current-user/whoami", "user"
	case "label_studio.list_projects":
		path, key = "/api/projects/", "projects"
		labelStudioQuery(query, req.Input, [][2]string{
			{"page", "page"}, {"pageSize", "page_size"}, {"archived", "archived"},
			{"filter", "filter"}, {"ids", "ids"}, {"include", "include"},
			{"membersLimit", "members_limit"}, {"ordering", "ordering"}, {"search", "search"},
			{"state", "state"}, {"title", "title"}, {"workspace", "workspaces"},
		})
	case "label_studio.get_project":
		id, ok, idErr := providers.ProviderOptionalInt(req.Input, "projectId")
		if idErr != nil {
			err = idErr
		} else if !ok || id <= 0 {
			err = contract.Errorf(contract.ErrInvalidInput, "projectId must be a positive integer.")
		} else {
			path, key = fmt.Sprintf("/api/projects/%d/", id), "project"
			labelStudioQuery(query, req.Input, [][2]string{{"membersLimit", "members_limit"}})
		}
	case "label_studio.create_project":
		method, path, key = http.MethodPost, "/api/projects/", "project"
		title, titleErr := providers.ProviderInputString(req.Input, "title")
		if titleErr != nil {
			err = titleErr
		}
		project := map[string]any{"title": title}
		if value := strings.TrimSpace(providers.ProviderOptionalString(req.Input, "labelConfig")); value != "" {
			project["label_config"] = value
		}
		for _, field := range []string{"description", "workspace", "color"} {
			if value, ok := req.Input[field]; ok {
				project[field] = value
			}
		}
		body = project
	case "label_studio.list_tasks":
		path, key = "/api/tasks/", "tasks"
		labelStudioQuery(query, req.Input, [][2]string{
			{"page", "page"}, {"pageSize", "page_size"}, {"fields", "fields"},
			{"include", "include"}, {"onlyAnnotated", "only_annotated"}, {"project", "project"},
			{"query", "query"}, {"resolveUri", "resolve_uri"}, {"review", "review"},
			{"selectedItems", "selectedItems"}, {"view", "view"},
		})
	case "label_studio.create_task":
		method, path, key = http.MethodPost, "/api/tasks/", "task"
		data, ok := req.Input["data"].(map[string]any)
		if !ok {
			err = contract.Errorf(contract.ErrInvalidInput, "data must be a JSON object.")
		}
		task := map[string]any{"data": data}
		if value, ok := req.Input["project"]; ok {
			task["project"] = value
		}
		if value, ok := req.Input["meta"]; ok {
			task["meta"] = value
		}
		body = task
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	if err != nil {
		return nil, err
	}

	target := baseURL + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	if method == "" {
		method = http.MethodGet
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: method, URL: target, Headers: map[string]string{auth.HeaderName: auth.HeaderValue}, Body: body,
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	if status < 200 || status >= 300 {
		return nil, providers.ProviderUpstreamError(raw, status, secret, "Label Studio")
	}
	payload, err := providers.ProviderJSONObject(raw, "Label Studio")
	if err != nil {
		return nil, err
	}
	if key == "projects" || key == "tasks" {
		results, _ := payload["results"].([]any)
		if results == nil {
			results = []any{}
		}
		return map[string]any{key: results, "count": payload["count"], "next": payload["next"], "previous": payload["previous"], "raw": payload}, nil
	}

	return map[string]any{key: payload}, nil
}

func labelStudioBaseURL(value string, allowPrivate bool) (string, error) {
	trimmed := strings.TrimSpace(value)
	if trimmed == "" {
		return "", contract.Errorf(contract.ErrCredentialInvalid, "The Label Studio Connection credential needs baseUrl.")
	}
	parsed, err := url.Parse(trimmed)
	if err != nil || parsed.Scheme == "" || parsed.Host == "" || (parsed.Scheme != "http" && parsed.Scheme != "https") {
		return "", contract.Errorf(contract.ErrCredentialInvalid, "The Label Studio Connection baseUrl must be an absolute http or https URL.")
	}
	if parsed.User != nil || parsed.RawQuery != "" || parsed.Fragment != "" || (parsed.Path != "" && parsed.Path != "/") {
		return "", contract.Errorf(contract.ErrCredentialInvalid, "The Label Studio Connection baseUrl must be an instance root URL without path, query or credentials.")
	}
	if !allowPrivate {
		if parsed.Scheme != "https" {
			return "", contract.Errorf(contract.ErrCredentialInvalid, "The Label Studio Connection baseUrl must use HTTPS.")
		}
		if err := providers.CheckPublicProviderTarget(parsed.Hostname()); err != nil {
			return "", contract.Errorf(contract.ErrCredentialInvalid, "The Label Studio Connection baseUrl must not target a private address.")
		}
	}

	return strings.TrimRight(parsed.Scheme+"://"+parsed.Host, "/"), nil
}

func labelStudioQuery(query url.Values, input map[string]any, fields [][2]string) {
	for _, field := range fields {
		switch typed := input[field[0]].(type) {
		case string:
			if strings.TrimSpace(typed) != "" {
				query.Set(field[1], typed)
			}
		case float64, int, bool:
			query.Set(field[1], fmt.Sprint(typed))
		}
	}
}
