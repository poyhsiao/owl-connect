package productivity

import (
	"context"
	"net/http"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const nozbeTeamsDefaultBaseURL = "https://api4.nozbe.com/v1/api"

type nozbeTeamsExecutor struct {
	client  *http.Client
	baseURL string
}

func NewNozbeTeamsExecutor() *nozbeTeamsExecutor {
	return &nozbeTeamsExecutor{client: http.DefaultClient}
}

var nozbeTeamsCollections = map[string]string{
	"projects": "project",
	"tasks":    "task",
	"comments": "comment",
}

var nozbeTeamsListActions = map[string]string{
	"nozbe_teams.list_teams":    "teams",
	"nozbe_teams.list_projects": "projects",
	"nozbe_teams.list_tasks":    "tasks",
	"nozbe_teams.list_comments": "comments",
}

var nozbeTeamsResourceActions = map[string]struct {
	method     string
	collection string
	kind       string
}{
	"nozbe_teams.get_project":    {http.MethodGet, "projects", "object"},
	"nozbe_teams.create_project": {http.MethodPost, "projects", "object"},
	"nozbe_teams.update_project": {http.MethodPut, "projects", "object"},
	"nozbe_teams.delete_project": {http.MethodDelete, "projects", "deleted"},
	"nozbe_teams.get_task":       {http.MethodGet, "tasks", "object"},
	"nozbe_teams.create_task":    {http.MethodPost, "tasks", "object"},
	"nozbe_teams.update_task":    {http.MethodPut, "tasks", "object"},
	"nozbe_teams.delete_task":    {http.MethodDelete, "tasks", "deleted"},
	"nozbe_teams.get_comment":    {http.MethodGet, "comments", "object"},
	"nozbe_teams.create_comment": {http.MethodPost, "comments", "object"},
	"nozbe_teams.update_comment": {http.MethodPut, "comments", "object"},
	"nozbe_teams.delete_comment": {http.MethodDelete, "comments", "object"},
}

var nozbeTeamsQueryFields = []string{"limit", "offset", "sortBy", "team_id", "project_id", "task_id", "is_single_actions"}

func (e *nozbeTeamsExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Nozbe", providers.APIKeyHeader("authorization", "apikey "))
	if err != nil {
		return nil, err
	}
	baseURL := e.baseURL
	if baseURL == "" {
		baseURL = nozbeTeamsDefaultBaseURL
	}

	if collection, ok := nozbeTeamsListActions[req.ActionID]; ok {
		if err := nozbeTeamsValidateListInput(req.Input); err != nil {
			return nil, err
		}
		return nozbeTeamsRequest(ctx, e.client, baseURL, auth.HeaderName, auth.HeaderValue, secret,
			http.MethodGet, "/"+collection, nozbeTeamsQuery(req.Input), nil, "array")
	}
	action, ok := nozbeTeamsResourceActions[req.ActionID]
	if !ok {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	path := "/" + action.collection
	var body map[string]any
	switch action.method {
	case http.MethodPost:
		if err := nozbeTeamsValidateCreateInput(action.collection, req.Input); err != nil {
			return nil, err
		}
		body = req.Input
	case http.MethodPut, http.MethodDelete, http.MethodGet:
		id, err := providers.ProviderInputString(req.Input, "id")
		if err != nil {
			return nil, err
		}
		path += "/" + providers.JSEncode(id)
		if action.method == http.MethodPut {
			body = make(map[string]any, len(req.Input))
			for key, value := range req.Input {
				if key != "id" {
					body[key] = value
				}
			}
			if len(body) == 0 {
				return nil, contract.Errorf(contract.ErrInvalidInput, "at least one %s field is required.", nozbeTeamsCollections[action.collection])
			}
		}
	}

	result, err := nozbeTeamsRequest(ctx, e.client, baseURL, auth.HeaderName, auth.HeaderValue, secret,
		action.method, path, "", body, action.kind)
	if err != nil {
		return nil, err
	}
	if action.kind == "deleted" {
		id, _ := req.Input["id"].(string)
		return map[string]any{"id": id, "deleted": true}, nil
	}

	return result, nil
}

func nozbeTeamsValidateListInput(input map[string]any) error {
	if limit, ok, err := providers.ProviderOptionalInt(input, "limit"); err != nil || ok && (limit < 1 || limit > 10000) {
		return contract.Errorf(contract.ErrInvalidInput, "limit must be between 1 and 10000.")
	}
	if offset, ok, err := providers.ProviderOptionalInt(input, "offset"); err != nil || ok && offset < 0 {
		return contract.Errorf(contract.ErrInvalidInput, "offset must be non-negative.")
	}
	return nil
}

func nozbeTeamsValidateCreateInput(collection string, input map[string]any) error {
	switch collection {
	case "comments":
		if _, err := providers.ProviderInputString(input, "body"); err != nil {
			return err
		}
		_, err := providers.ProviderInputString(input, "task_id")
		return err
	case "projects":
		if _, err := providers.ProviderInputString(input, "name"); err != nil {
			return err
		}
		if _, err := providers.ProviderInputString(input, "team_id"); err != nil {
			return err
		}
		if _, ok := input["is_open"].(bool); !ok {
			return contract.Errorf(contract.ErrInvalidInput, "is_open must be a boolean.")
		}
	case "tasks":
		_, err := providers.ProviderInputString(input, "name")
		return err
	}
	return nil
}

func nozbeTeamsQuery(input map[string]any) string {
	values := make([]string, 0, len(nozbeTeamsQueryFields))
	for _, key := range nozbeTeamsQueryFields {
		value, ok := input[key]
		if !ok || value == nil {
			continue
		}
		switch typed := value.(type) {
		case string:
			if typed != "" {
				values = append(values, key+"="+providers.JSEncode(typed))
			}
		case bool:
			values = append(values, key+"="+strconv.FormatBool(typed))
		case float64:
			values = append(values, key+"="+strconv.FormatFloat(typed, 'f', -1, 64))
		case int:
			values = append(values, key+"="+strconv.Itoa(typed))
		}
	}
	return strings.Join(values, "&")
}

func nozbeTeamsRequest(ctx context.Context, client *http.Client, baseURL, headerName, headerValue, secret,
	method, path, query string, body any, want string) (any, error) {
	url := strings.TrimRight(baseURL, "/") + path
	if query != "" {
		url += "?" + query
	}
	var payload any
	if body != nil {
		payload = body
	}
	raw, status, err := providers.DoProviderCall(ctx, client, providers.ProviderCall{
		Method:  method,
		URL:     url,
		Body:    payload,
		Headers: map[string]string{headerName: headerValue},
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	if status < http.StatusOK || status >= http.StatusMultipleChoices {
		message := providers.ProviderErrorDetail(raw, status)
		if status == http.StatusBadRequest || status == http.StatusNotFound || status == http.StatusConflict || status == http.StatusUnprocessableEntity {
			return nil, providers.ProviderRedactError(contract.Errorf(contract.ErrInvalidInput, "%s", message), secret)
		}
		return nil, providers.ProviderRedactError(providers.ProviderStatusError(status, message), secret)
	}
	value, err := providers.ProviderJSONValue(raw)
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	switch want {
	case "array":
		if _, ok := value.([]any); !ok {
			return nil, providers.ProviderRedactError(contract.Errorf(contract.ErrProviderRequest, "Nozbe returned an unexpected non-array response."), secret)
		}
	case "object":
		if _, ok := value.(map[string]any); !ok {
			return nil, providers.ProviderRedactError(contract.Errorf(contract.ErrProviderRequest, "Nozbe returned an unexpected non-object response."), secret)
		}
	}
	return value, nil
}
