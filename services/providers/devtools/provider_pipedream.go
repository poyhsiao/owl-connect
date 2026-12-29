package devtools

import (
	"context"
	"net/http"
	"net/url"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const pipedreamDefaultBaseURL = "https://api.pipedream.com/v1"

type pipedreamExecutor struct {
	client  *http.Client
	baseURL string
}

func NewPipedreamExecutor() *pipedreamExecutor {
	return &pipedreamExecutor{client: http.DefaultClient, baseURL: pipedreamDefaultBaseURL}
}

func (e *pipedreamExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	secret, err := providers.ProviderAPIKey(req.Credentials, "Pipedream", true)
	if err != nil {
		return nil, err
	}
	if secret == "" {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The Pipedream Connection credential needs an apiKey.")
	}
	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	var path string
	query := url.Values{}
	switch req.ActionID {
	case "pipedream.get_current_user":
		path = "/users/me"
	case "pipedream.list_apps":
		path = "/apps"
		pipedreamSetQuery(query, input, "q", "q")
		pipedreamSetQuery(query, input, "after", "after")
		pipedreamSetQuery(query, input, "before", "before")
		for name, field := range map[string]string{"hasComponents": "has_components", "hasActions": "has_actions", "hasTriggers": "has_triggers"} {
			if flag, ok, err := providers.ProviderOptionalBool(input, name); err != nil {
				return nil, err
			} else if ok && flag {
				query.Set(field, "1")
			}
		}
		pipedreamSetQuery(query, input, "limit", "limit")
	case "pipedream.get_app":
		appID, err := providers.ProviderInputString(input, "appId")
		if err != nil {
			return nil, err
		}
		path = "/apps/" + url.PathEscape(appID)
	case "pipedream.get_workflow":
		workflowID, err := providers.ProviderInputString(input, "workflowId")
		if err != nil {
			return nil, err
		}
		path = "/workflows/" + url.PathEscape(workflowID)
		pipedreamSetQuery(query, input, "orgId", "org_id")
	case "pipedream.get_workflow_emits":
		workflowID, err := providers.ProviderInputString(input, "workflowId")
		if err != nil {
			return nil, err
		}
		path = "/workflows/" + url.PathEscape(workflowID) + "/event_summaries"
		if expand, ok, err := providers.ProviderOptionalBool(input, "expandEvent"); err != nil {
			return nil, err
		} else if ok && expand {
			query.Set("expand", "event")
		}
		pipedreamSetQuery(query, input, "limit", "limit")
		pipedreamSetQuery(query, input, "after", "after")
		pipedreamSetQuery(query, input, "before", "before")
	case "pipedream.get_workspace":
		workspaceID, err := providers.ProviderInputString(input, "workspaceId")
		if err != nil {
			return nil, err
		}
		path = "/workspaces/" + url.PathEscape(workspaceID)
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  http.MethodGet,
		URL:     providers.ProviderURL(strings.TrimRight(e.baseURL, "/"), path, query),
		Headers: map[string]string{"accept": "application/json", "authorization": "Bearer " + secret},
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	if status < 200 || status >= 300 {
		message := providers.ProviderExtractErrorMessage(raw)
		if message == "" {
			message = "Pipedream request failed"
		}
		return nil, providers.ProviderRedactError(providers.ProviderStatusError(status, message), secret)
	}
	payload, err := providers.ProviderJSONValue(raw)
	if err != nil {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Pipedream returned invalid JSON.")
	}
	record, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Pipedream response must be a JSON object.")
	}
	data := record
	if inner, ok := record["data"]; ok {
		if object, ok := inner.(map[string]any); ok {
			data = object
		}
	}
	switch req.ActionID {
	case "pipedream.get_current_user":
		return map[string]any{"user": pipedreamNormalizeUser(data)}, nil
	case "pipedream.list_apps":
		items, ok := record["data"].([]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Pipedream apps page is invalid.")
		}
		apps := make([]any, 0, len(items))
		for _, item := range items {
			app, ok := item.(map[string]any)
			if !ok {
				return nil, contract.Errorf(contract.ErrProviderRequest, "Pipedream app is invalid.")
			}
			apps = append(apps, pipedreamNormalizeApp(app))
		}
		return map[string]any{"apps": apps, "pageInfo": pipedreamNormalizePageInfo(record["page_info"])}, nil
	case "pipedream.get_app":
		return map[string]any{"app": pipedreamNormalizeApp(data)}, nil
	case "pipedream.get_workflow":
		id := providers.ProviderOptionalString(input, "workflowId")
		return map[string]any{"workflow": pipedreamNormalizeWorkflow(data, id)}, nil
	case "pipedream.get_workflow_emits":
		items, ok := record["data"].([]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Pipedream emits page is invalid.")
		}
		emits := make([]any, 0, len(items))
		for _, item := range items {
			emit, ok := item.(map[string]any)
			if !ok {
				return nil, contract.Errorf(contract.ErrProviderRequest, "Pipedream workflow emit is invalid.")
			}
			emits = append(emits, map[string]any{
				"id":          emit["id"],
				"indexedAtMs": providers.ProviderNullableNumber(emit["indexed_at_ms"]),
				"event":       providers.ProviderNullableObject(emit["event"]),
				"metadata":    pipedreamObjectOrEmpty(emit["metadata"]),
				"raw":         emit,
			})
		}
		return map[string]any{"emits": emits, "pageInfo": pipedreamNormalizePageInfo(record["page_info"])}, nil
	default:
		return map[string]any{"workspace": pipedreamNormalizeWorkspace(data)}, nil
	}
}

func pipedreamSetQuery(query url.Values, input map[string]any, field, name string) {
	switch typed := input[field].(type) {
	case string:
		if typed != "" {
			query.Set(name, typed)
		}
	case float64:
		query.Set(name, providers.ProviderStringValue(typed))
	}
}

func pipedreamObjectOrEmpty(value any) map[string]any {
	if object, ok := value.(map[string]any); ok {
		return object
	}
	return map[string]any{}
}

func pipedreamNormalizeUser(record map[string]any) map[string]any {
	orgs, _ := record["orgs"].([]any)
	workspaces := make([]any, 0, len(orgs))
	for _, item := range orgs {
		if object, ok := item.(map[string]any); ok {
			workspaces = append(workspaces, pipedreamNormalizeWorkspace(object))
		}
	}
	return map[string]any{
		"id":         providers.ProviderStringValue(record["id"]),
		"username":   providers.ProviderNullableString(record["username"]),
		"email":      providers.ProviderNullableString(record["email"]),
		"workspaces": workspaces,
		"raw":        record,
	}
}

func pipedreamNormalizeWorkspace(record map[string]any) map[string]any {
	return map[string]any{
		"id":                providers.ProviderStringValue(record["id"]),
		"name":              providers.ProviderNullableString(record["name"]),
		"orgname":           providers.ProviderNullableString(record["orgname"]),
		"email":             providers.ProviderNullableString(record["email"]),
		"dailyCreditsQuota": providers.ProviderNullableNumber(record["daily_credits_quota"]),
		"dailyCreditsUsed":  providers.ProviderNullableNumber(record["daily_credits_used"]),
		"raw":               record,
	}
}

func pipedreamNormalizeApp(record map[string]any) map[string]any {
	categories := make([]any, 0)
	if items, ok := record["categories"].([]any); ok {
		for _, item := range items {
			if text, ok := item.(string); ok {
				categories = append(categories, text)
			}
		}
	}
	return map[string]any{
		"id":          providers.ProviderStringValue(record["id"]),
		"nameSlug":    providers.ProviderNullableString(record["name_slug"]),
		"name":        providers.ProviderNullableString(record["name"]),
		"authType":    providers.ProviderNullableString(record["auth_type"]),
		"description": providers.ProviderNullableString(record["description"]),
		"imageUrl":    providers.ProviderNullableString(record["img_src"]),
		"categories":  categories,
		"raw":         record,
	}
}

func pipedreamNormalizeWorkflow(record map[string]any, fallbackID string) map[string]any {
	id := providers.ProviderOptionalString(record, "id")
	if id == "" {
		id = fallbackID
	}
	return map[string]any{
		"id":     id,
		"name":   providers.ProviderNullableString(record["name"]),
		"active": providers.ProviderNullableBool(record["active"]),
		"raw":    record,
	}
}

func pipedreamNormalizePageInfo(value any) map[string]any {
	record := pipedreamObjectOrEmpty(value)
	return map[string]any{
		"totalCount":  providers.ProviderNullableNumber(record["total_count"]),
		"count":       providers.ProviderNullableNumber(record["count"]),
		"startCursor": providers.ProviderNullableString(record["start_cursor"]),
		"endCursor":   providers.ProviderNullableString(record["end_cursor"]),
		"raw":         record,
	}
}
