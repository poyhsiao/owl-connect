package productivity

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const shortcutBaseURL = "https://api.app.shortcut.com/api/v3"

type shortcutExecutor struct {
	client  *http.Client
	baseURL string
}

func NewShortcutExecutor() *shortcutExecutor {
	return &shortcutExecutor{client: http.DefaultClient, baseURL: shortcutBaseURL}
}

func (e *shortcutExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Shortcut", providers.APIKeyHeader("Shortcut-Token", ""))
	if err != nil {
		return nil, err
	}
	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	method := http.MethodGet
	path := ""
	query := url.Values{}
	var body any
	switch req.ActionID {
	case "shortcut.list_members":
		path = "/members"
		shortcutQuery(query, input, map[string]string{"orgId": "org_public_id"})
	case "shortcut.get_member":
		id, err := providers.ProviderInputString(input, "memberId")
		if err != nil {
			return nil, err
		}
		path = "/members/" + providers.JSEncode(id)
		shortcutQuery(query, input, map[string]string{"orgId": "org_public_id"})
	case "shortcut.list_workflows":
		path = "/workflows"
	case "shortcut.get_workflow", "shortcut.get_project", "shortcut.get_epic", "shortcut.get_story":
		var field, segment string
		switch req.ActionID {
		case "shortcut.get_workflow":
			field, segment = "workflowId", "workflows"
		case "shortcut.get_project":
			field, segment = "projectId", "projects"
		case "shortcut.get_epic":
			field, segment = "epicId", "epics"
		case "shortcut.get_story":
			field, segment = "storyId", "stories"
		}
		n, ok := providers.ProviderInteger(input[field])
		if !ok || n <= 0 {
			return nil, contract.Errorf(contract.ErrInvalidInput, "%s must be a positive integer.", field)
		}
		path = "/" + segment + "/" + strconv.Itoa(n)
	case "shortcut.list_projects":
		path = "/projects"
	case "shortcut.list_epics":
		path = "/epics"
		shortcutQuery(query, input, map[string]string{"includesDescription": "includes_description"})
	case "shortcut.create_epic", "shortcut.update_epic":
		path = "/epics"
		if req.ActionID == "shortcut.update_epic" {
			n, ok := providers.ProviderInteger(input["epicId"])
			if !ok || n <= 0 {
				return nil, contract.Errorf(contract.ErrInvalidInput, "epicId must be a positive integer.")
			}
			method = http.MethodPut
			path += "/" + strconv.Itoa(n)
		} else {
			method = http.MethodPost
		}
		body = shortcutPick(input, []string{"name", "description", "ownerIds", "followerIds", "requestedById", "groupIds", "projectIds", "labels", "plannedStartDate", "deadline", "externalId", "archived"}, map[string]string{
			"ownerIds": "owner_ids", "followerIds": "follower_ids", "requestedById": "requested_by_id",
			"groupIds": "group_ids", "projectIds": "project_ids", "plannedStartDate": "planned_start_date",
			"externalId": "external_id",
		})
	case "shortcut.list_stories":
		n, ok := providers.ProviderInteger(input["projectId"])
		if !ok || n <= 0 {
			return nil, contract.Errorf(contract.ErrInvalidInput, "projectId must be a positive integer.")
		}
		path = "/projects/" + strconv.Itoa(n) + "/stories"
		shortcutQuery(query, input, map[string]string{"includesDescription": "includes_description"})
	case "shortcut.create_story", "shortcut.update_story":
		path = "/stories"
		if req.ActionID == "shortcut.update_story" {
			n, ok := providers.ProviderInteger(input["storyId"])
			if !ok || n <= 0 {
				return nil, contract.Errorf(contract.ErrInvalidInput, "storyId must be a positive integer.")
			}
			method = http.MethodPut
			path += "/" + strconv.Itoa(n)
		} else {
			method = http.MethodPost
		}
		body = shortcutPick(input, []string{"name", "description", "workflowStateId", "projectId", "storyType", "epicId", "ownerIds", "followerIds", "requestedById", "estimate", "dueDate", "externalId", "iterationId", "archived"}, map[string]string{
			"workflowStateId": "workflow_state_id", "projectId": "project_id", "storyType": "story_type",
			"epicId": "epic_id", "ownerIds": "owner_ids", "followerIds": "follower_ids",
			"requestedById": "requested_by_id", "dueDate": "due_date", "externalId": "external_id", "iterationId": "iteration_id",
		})
	case "shortcut.search_stories":
		q, err := providers.ProviderInputString(input, "query")
		if err != nil {
			return nil, err
		}
		path = "/search/stories"
		query.Set("query", q)
		shortcutQuery(query, input, map[string]string{
			"next": "next", "detail": "detail", "pageSize": "page_size", "entityTypes": "entity_types",
		})
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	target := strings.TrimRight(e.baseURL, "/") + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	headers := map[string]string{"Shortcut-Token": auth.HeaderValue, "accept": "application/json"}
	if body != nil {
		headers["content-type"] = "application/json"
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: method, URL: target, Headers: headers, Body: body,
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	payload, _ := providers.ProviderJSONValue(raw)
	if status < 200 || status >= 300 {
		return nil, providers.ProviderRedactError(shortcutStatusError(status, payload), secret)
	}
	return shortcutResult(req.ActionID, payload)
}

func shortcutQuery(query url.Values, input map[string]any, fields map[string]string) {
	for key, param := range fields {
		value, present := input[key]
		if !present || value == nil {
			continue
		}
		if text := providers.ProviderStringValue(value); text != "" {
			query.Set(param, text)
		}
	}
}

func shortcutPick(input map[string]any, keys []string, renamed map[string]string) map[string]any {
	out := map[string]any{}
	for _, key := range keys {
		value, present := input[key]
		if !present || value == nil {
			continue
		}
		name := key
		if alias, ok := renamed[key]; ok {
			name = alias
		}
		out[name] = value
	}
	return out
}

func shortcutStatusError(status int, payload any) error {
	message := providers.ProviderErrorMessage(payload)
	if status == http.StatusTooManyRequests {
		return &contract.RuntimeError{Code: "rate_limited", Status: http.StatusTooManyRequests, Message: message}
	}
	if status == http.StatusBadRequest || status == http.StatusNotFound || status == http.StatusUnprocessableEntity {
		return contract.Errorf(contract.ErrInvalidInput, "%s", message)
	}
	return providers.ProviderStatusError(status, message)
}

func shortcutResult(action string, payload any) (any, error) {
	invalid := contract.Errorf(contract.ErrProviderRequest, "Shortcut returned an invalid JSON payload.")
	switch action {
	case "shortcut.list_members":
		list, ok := payload.([]any)
		if !ok {
			return nil, invalid
		}
		return map[string]any{"members": list}, nil
	case "shortcut.list_workflows":
		list, ok := payload.([]any)
		if !ok {
			return nil, invalid
		}
		return map[string]any{"workflows": list}, nil
	case "shortcut.list_projects":
		list, ok := payload.([]any)
		if !ok {
			return nil, invalid
		}
		return map[string]any{"projects": list}, nil
	case "shortcut.list_epics":
		list, ok := payload.([]any)
		if !ok {
			return nil, invalid
		}
		return map[string]any{"epics": list}, nil
	case "shortcut.list_stories":
		list, ok := payload.([]any)
		if !ok {
			return nil, invalid
		}
		return map[string]any{"stories": list}, nil
	case "shortcut.search_stories":
		record, ok := payload.(map[string]any)
		if !ok {
			return nil, invalid
		}
		return map[string]any{"stories": record["data"], "next": record["next"], "total": record["total"]}, nil
	}
	record, ok := payload.(map[string]any)
	if !ok {
		return nil, invalid
	}
	for _, key := range []string{"member", "workflow", "project", "epic", "story"} {
		if action == "shortcut.get_"+key || action == "shortcut.create_"+key || action == "shortcut.update_"+key {
			return map[string]any{key: record}, nil
		}
	}
	return record, nil
}
