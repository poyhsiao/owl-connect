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

const hubPlannerBaseURL = "https://api.hubplanner.com/v1"

// hubPlannerExecutor implements Resource Flow (Hub Planner) project and resource actions.
type hubPlannerExecutor struct {
	client  *http.Client
	baseURL string
}

func NewHubPlannerExecutor() *hubPlannerExecutor {
	return &hubPlannerExecutor{client: http.DefaultClient, baseURL: hubPlannerBaseURL}
}

func (e *hubPlannerExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	switch req.ActionID {
	case "hub_planner.list_projects", "hub_planner.get_project", "hub_planner.create_project",
		"hub_planner.list_resources", "hub_planner.get_resource", "hub_planner.create_resource":
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Hub Planner", providers.APIKeyHeader("authorization", ""))
	if err != nil {
		return nil, err
	}
	input := req.Input
	var method, path, outputKey string
	var body any
	expectArray := false
	query := url.Values{}

	switch req.ActionID {
	case "hub_planner.list_projects", "hub_planner.list_resources":
		method, expectArray = http.MethodGet, true
		if req.ActionID == "hub_planner.list_projects" {
			path, outputKey = "/project", "projects"
		} else {
			path, outputKey = "/resource", "resources"
		}
		if err := hubPlannerListQuery(input, query); err != nil {
			return nil, err
		}
	case "hub_planner.get_project", "hub_planner.get_resource":
		method = http.MethodGet
		field := "projectId"
		if req.ActionID == "hub_planner.get_project" {
			path, outputKey = "/project", "project"
		} else {
			path, outputKey, field = "/resource", "resource", "resourceId"
		}
		id, err := providers.ProviderInputString(input, field)
		if err != nil {
			return nil, err
		}
		path += "/" + providers.JSEncode(id)
	case "hub_planner.create_project":
		method, path, outputKey = http.MethodPost, "/project", "project"
		body, err = hubPlannerProjectBody(input)
		if err != nil {
			return nil, err
		}
	case "hub_planner.create_resource":
		method, path, outputKey = http.MethodPost, "/resource", "resource"
		body, err = hubPlannerResourceBody(input)
		if err != nil {
			return nil, err
		}
	}

	target := e.baseURL + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  method,
		URL:     target,
		Body:    body,
		Headers: map[string]string{"authorization": auth.HeaderValue},
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	payload := hubPlannerPayload(raw, status >= 400)
	if status < 200 || status >= 300 {
		return nil, providers.ProviderRedactError(providers.ProviderStatusError(status, hubPlannerMessage(payload)), secret)
	}
	if expectArray {
		if _, ok := payload.([]any); !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Hub Planner response body must be an array.")
		}
	} else if _, ok := payload.(map[string]any); !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Hub Planner response body must be an object.")
	}
	return map[string]any{outputKey: payload}, nil
}

func hubPlannerListQuery(input map[string]any, query url.Values) error {
	if page, ok, err := providers.ProviderOptionalInt(input, "page"); err != nil {
		return err
	} else if ok {
		if page < 0 {
			return contract.Errorf(contract.ErrInvalidInput, "page must be at least 0.")
		}
		query.Set("page", strconv.Itoa(page))
	}
	if limit, ok, err := providers.ProviderOptionalInt(input, "limit"); err != nil {
		return err
	} else if ok {
		if limit < 1 || limit > 1000 {
			return contract.Errorf(contract.ErrInvalidInput, "limit must be from 1 to 1000.")
		}
		query.Set("limit", strconv.Itoa(limit))
	}
	if raw, ok := input["sort"]; ok && raw != nil {
		items, ok := raw.([]any)
		if !ok || len(items) == 0 {
			return contract.Errorf(contract.ErrInvalidInput, "sort must be a non-empty array of strings.")
		}
		for _, item := range items {
			text, ok := item.(string)
			if !ok || strings.TrimSpace(text) == "" {
				return contract.Errorf(contract.ErrInvalidInput, "sort must contain non-empty strings.")
			}
			query.Add("sort", text)
		}
	}
	return nil
}

func hubPlannerStringArray(input map[string]any, name string) ([]string, bool, error) {
	raw, ok := input[name]
	if !ok || raw == nil {
		return nil, false, nil
	}
	items, ok := raw.([]any)
	if !ok {
		return nil, false, contract.Errorf(contract.ErrInvalidInput, "%s must be an array.", name)
	}
	values := make([]string, 0, len(items))
	for _, item := range items {
		text, ok := item.(string)
		if !ok || strings.TrimSpace(text) == "" {
			return nil, false, contract.Errorf(contract.ErrInvalidInput, "%s must contain non-empty strings.", name)
		}
		values = append(values, text)
	}
	return values, true, nil
}

func hubPlannerProjectBody(input map[string]any) (map[string]any, error) {
	name, err := providers.ProviderInputString(input, "name")
	if err != nil {
		return nil, err
	}
	body := map[string]any{"name": name}
	usesDuration, _ := input["useProjectDuration"].(bool)
	_, hasStart := input["start"]
	_, hasEnd := input["end"]
	if usesDuration && (!hasStart || !hasEnd) {
		return nil, contract.Errorf(contract.ErrInvalidInput, "start and end are required when useProjectDuration is true.")
	}
	if (hasStart || hasEnd) && !usesDuration {
		return nil, contract.Errorf(contract.ErrInvalidInput, "useProjectDuration must be true when start or end is provided.")
	}
	for _, name := range []string{
		"note", "status", "projectCode", "metadata", "backgroundColor", "start", "end", "budgetCurrency",
	} {
		if text := providers.ProviderOptionalString(input, name); text != "" {
			body[name] = text
		}
	}
	if status := providers.ProviderOptionalString(input, "status"); status != "" {
		switch status {
		case "STATUS_ACTIVE", "STATUS_ARCHIVED", "STATUS_PENDING", "STATUS_PLANNED", "STATUS_FLOATING":
		default:
			return nil, contract.Errorf(contract.ErrInvalidInput, "status is not a valid Hub Planner project status.")
		}
	}
	if metadata := providers.ProviderOptionalString(input, "metadata"); len(metadata) > 255 {
		return nil, contract.Errorf(contract.ErrInvalidInput, "metadata must be at most 255 characters.")
	}
	for _, name := range []string{"budgetHours", "budgetCashAmount"} {
		if value, ok, err := providers.ProviderOptionalNumber(input, name); err != nil {
			return nil, err
		} else if ok {
			if value < 0 {
				return nil, contract.Errorf(contract.ErrInvalidInput, "%s must be at least 0.", name)
			}
			body[name] = value
		}
	}
	for _, name := range []string{
		"useStatusColor", "useProjectDuration", "timeEntryEnabled", "timeEntryLocked",
		"timeEntryApproval", "timeEntryNoteRequired",
	} {
		if value, ok := input[name].(bool); ok {
			body[name] = value
		}
	}
	for _, name := range []string{"resources", "projectManagers"} {
		if values, ok, err := hubPlannerStringArray(input, name); err != nil {
			return nil, err
		} else if ok {
			body[name] = values
		}
	}
	return body, nil
}

func hubPlannerResourceBody(input map[string]any) (map[string]any, error) {
	firstName, err := providers.ProviderInputString(input, "firstName")
	if err != nil {
		return nil, err
	}
	body := map[string]any{"firstName": firstName}
	for _, name := range []string{"lastName", "email", "note", "role", "status", "metadata"} {
		if text := providers.ProviderOptionalString(input, name); text != "" {
			body[name] = text
		}
	}
	if status := providers.ProviderOptionalString(input, "status"); status != "" {
		switch status {
		case "STATUS_ACTIVE", "STATUS_ARCHIVED", "STATUS_NON_BOOKABLE", "STATUS_PARKED":
		default:
			return nil, contract.Errorf(contract.ErrInvalidInput, "status is not a valid Hub Planner resource status.")
		}
	}
	if metadata := providers.ProviderOptionalString(input, "metadata"); len(metadata) > 255 {
		return nil, contract.Errorf(contract.ErrInvalidInput, "metadata must be at most 255 characters.")
	}
	sendInvite, _ := input["sendInviteEmail"].(bool)
	if sendInvite {
		if _, ok := body["email"]; !ok {
			return nil, contract.Errorf(contract.ErrInvalidInput, "email is required when sendInviteEmail is true.")
		}
	}
	for _, name := range []string{"sendInviteEmail", "useCustomAvailability"} {
		if value, ok := input[name].(bool); ok {
			body[name] = value
		}
	}
	if values, ok, err := hubPlannerStringArray(input, "calendarIds"); err != nil {
		return nil, err
	} else if ok {
		body["calendarIds"] = values
	}
	return body, nil
}

func hubPlannerPayload(raw []byte, allowText bool) any {
	if strings.TrimSpace(string(raw)) == "" {
		return nil
	}
	payload, err := providers.ProviderJSONValue(raw)
	if err != nil {
		if allowText {
			return strings.TrimSpace(string(raw))
		}
		return nil
	}
	return payload
}

func hubPlannerMessage(payload any) string {
	switch value := payload.(type) {
	case string:
		return value
	case map[string]any:
		if text, ok := value["message"].(string); ok && strings.TrimSpace(text) != "" {
			return text
		}
		if text, ok := value["error"].(string); ok && strings.TrimSpace(text) != "" {
			return text
		}
		if nested, ok := value["error"].(map[string]any); ok {
			if text, ok := nested["message"].(string); ok && strings.TrimSpace(text) != "" {
				return text
			}
		}
	}
	return ""
}
