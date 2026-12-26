package ai

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const v0APIBaseURL = "https://api.v0.dev"

type v0ActionSpec struct {
	method     string
	path       string
	required   []string
	output     string // "single:<key>" or "list:<key>"
	pagination bool
}

var v0Actions = map[string]v0ActionSpec{
	"get_user":               {http.MethodGet, "/v1/user", nil, "single:user", false},
	"find_rate_limit":        {http.MethodGet, "/v1/rate-limits", nil, "single:rateLimit", false},
	"get_billing":            {http.MethodGet, "/v1/user/billing", nil, "single:billing", false},
	"get_plan":               {http.MethodGet, "/v1/user/plan", nil, "single:plan", false},
	"get_user_scopes":        {http.MethodGet, "/v1/user/scopes", nil, "list:scopes", false},
	"get_usage_report":       {http.MethodGet, "/v1/reports/usage", nil, "list:usageEvents", true},
	"find_projects":          {http.MethodGet, "/v1/projects", nil, "list:projects", true},
	"create_project":         {http.MethodPost, "/v1/projects", []string{"name"}, "single:project", false},
	"get_project":            {http.MethodGet, "/v1/projects/{projectId}", nil, "single:project", false},
	"update_project":         {http.MethodPatch, "/v1/projects/{projectId}", nil, "single:project", false},
	"get_project_by_chat":    {http.MethodGet, "/v1/chats/{chatId}/project", nil, "single:project", false},
	"assign_project_to_chat": {http.MethodPost, "/v1/projects/{projectId}/assign", []string{"chatId"}, "single:assignment", false},
	"delete_project":         {http.MethodDelete, "/v1/projects/{projectId}", nil, "single:deletedProject", false},
	"find_env_vars":          {http.MethodGet, "/v1/projects/{projectId}/env-vars", nil, "list:envVars", false},
	"get_env_var":            {http.MethodGet, "/v1/projects/{projectId}/env-vars/{environmentVariableId}", nil, "single:envVar", false},
	"create_env_vars":        {http.MethodPost, "/v1/projects/{projectId}/env-vars", []string{"environmentVariables"}, "list:envVars", false},
	"update_env_vars":        {http.MethodPatch, "/v1/projects/{projectId}/env-vars", []string{"environmentVariables"}, "list:envVars", false},
	"delete_env_vars":        {http.MethodPost, "/v1/projects/{projectId}/env-vars/delete", []string{"environmentVariableIds"}, "list:deletedEnvVars", false},
	"find_hooks":             {http.MethodGet, "/v1/hooks", nil, "list:hooks", false},
	"create_hook":            {http.MethodPost, "/v1/hooks", []string{"name", "url", "events"}, "single:hook", false},
	"get_hook":               {http.MethodGet, "/v1/hooks/{hookId}", nil, "single:hook", false},
	"update_hook":            {http.MethodPatch, "/v1/hooks/{hookId}", nil, "single:hook", false},
	"delete_hook":            {http.MethodDelete, "/v1/hooks/{hookId}", nil, "single:deletedHook", false},
	"create_vercel_project":  {http.MethodPost, "/v1/integrations/vercel/projects", []string{"projectId", "name"}, "single:vercelProject", false},
	"find_vercel_projects":   {http.MethodGet, "/v1/integrations/vercel/projects", nil, "list:vercelProjects", false},
	"create_chat":            {http.MethodPost, "/v1/chats", []string{"message"}, "single:chat", false},
	"init_chat":              {http.MethodPost, "/v1/chats/init", []string{"type"}, "single:chat", false},
	"send_message":           {http.MethodPost, "/v1/chats/{chatId}/messages", []string{"message"}, "single:chat", false},
	"find_chats":             {http.MethodGet, "/v1/chats", nil, "list:chats", true},
	"get_chat":               {http.MethodGet, "/v1/chats/{chatId}", nil, "single:chat", false},
	"update_chat":            {http.MethodPatch, "/v1/chats/{chatId}", nil, "single:chat", false},
	"favorite_chat":          {http.MethodPut, "/v1/chats/{chatId}/favorite", nil, "single:favorite", false},
	"fork_chat":              {http.MethodPost, "/v1/chats/{chatId}/fork", nil, "single:chat", false},
	"delete_chat":            {http.MethodDelete, "/v1/chats/{chatId}", nil, "single:deletedChat", false},
	"find_messages":          {http.MethodGet, "/v1/chats/{chatId}/messages", nil, "list:messages", true},
	"get_message":            {http.MethodGet, "/v1/chats/{chatId}/messages/{messageId}", nil, "single:message", false},
	"resume_message":         {http.MethodPost, "/v1/chats/{chatId}/messages/{messageId}/resume", nil, "single:message", false},
	"find_versions":          {http.MethodGet, "/v1/chats/{chatId}/versions", nil, "list:versions", true},
	"get_version":            {http.MethodGet, "/v1/chats/{chatId}/versions/{versionId}", nil, "single:version", false},
	"update_version":         {http.MethodPatch, "/v1/chats/{chatId}/versions/{versionId}", nil, "single:version", false},
	"create_deployment":      {http.MethodPost, "/v1/deployments", []string{"projectId", "chatId", "versionId"}, "single:deployment", false},
	"find_deployments":       {http.MethodGet, "/v1/deployments", []string{"projectId", "chatId", "versionId"}, "list:deployments", false},
	"get_deployment":         {http.MethodGet, "/v1/deployments/{deploymentId}", nil, "single:deployment", false},
	"find_deployment_logs":   {http.MethodGet, "/v1/deployments/{deploymentId}/logs", nil, "list:logs", false},
	"find_deployment_errors": {http.MethodGet, "/v1/deployments/{deploymentId}/errors", nil, "list:errors", false},
}

type v0Executor struct {
	client  *http.Client
	baseURL string
}

func NewV0Executor() *v0Executor {
	return &v0Executor{client: http.DefaultClient, baseURL: v0APIBaseURL}
}

func (e *v0Executor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "v0", providers.APIKeyHeader("Authorization", "Bearer "))
	if err != nil {
		return nil, err
	}
	spec, ok := v0Actions[strings.TrimPrefix(req.ActionID, "v0.")]
	if !ok {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	input := req.Input
	if input == nil {
		input = map[string]any{}
	}

	path, reserved, err := v0RenderPath(spec.path, input)
	if err != nil {
		return nil, err
	}
	query := url.Values{}
	var body map[string]any
	if spec.method == http.MethodGet || spec.method == http.MethodDelete {
		for key, value := range input {
			if !reserved[key] && value != nil {
				v0AddQuery(query, key, value)
			}
		}
	} else {
		for _, key := range spec.required {
			if !v0FieldPresent(input[key]) {
				return nil, contract.Errorf(contract.ErrInvalidInput, "%s is required.", key)
			}
		}
		body = map[string]any{}
		for key, value := range input {
			if !reserved[key] && value != nil {
				body[key] = value
			}
		}
	}

	payload, err := providers.DoJSONAPIRequest(ctx, e.client, auth, secret, "v0", providers.JSONAPIRequest{
		Method:  spec.method,
		BaseURL: e.baseURL,
		Path:    path,
		Query:   query,
		Body:    body,
	})
	if err != nil {
		return nil, err
	}
	return v0NormalizeResponse(payload, spec)
}

func v0RenderPath(template string, input map[string]any) (string, map[string]bool, error) {
	reserved := map[string]bool{}
	var out strings.Builder
	for {
		open := strings.IndexByte(template, '{')
		if open < 0 {
			out.WriteString(template)
			return out.String(), reserved, nil
		}
		close := strings.IndexByte(template[open:], '}')
		if close < 0 {
			return "", nil, contract.Errorf(contract.ErrInvalidInput, "The v0 action path is invalid.")
		}
		name := template[open+1 : open+close]
		out.WriteString(template[:open])
		value, err := providers.ProviderInputString(input, name)
		if err != nil {
			return "", nil, err
		}
		out.WriteString(providers.JSEncode(value))
		reserved[name] = true
		template = template[open+close+1:]
	}
}

func v0FieldPresent(value any) bool {
	switch typed := value.(type) {
	case nil:
		return false
	case string:
		return strings.TrimSpace(typed) != ""
	case []any:
		return len(typed) > 0
	case map[string]any:
		return len(typed) > 0
	default:
		return true
	}
}

func v0AddQuery(query url.Values, key string, value any) {
	switch typed := value.(type) {
	case []any:
		for _, item := range typed {
			v0AddQuery(query, key, item)
		}
	case map[string]any:
		if raw, err := json.Marshal(typed); err == nil {
			query.Add(key, string(raw))
		}
	default:
		query.Add(key, providers.ProviderStringValue(value))
	}
}

func v0NormalizeResponse(payload any, spec v0ActionSpec) (any, error) {
	record, _ := payload.(map[string]any)
	if record == nil {
		record = map[string]any{}
	}
	kind, key, _ := strings.Cut(spec.output, ":")
	out := map[string]any{}
	switch kind {
	case "single":
		data := record["data"]
		if object, ok := data.(map[string]any); ok {
			out[key] = object
		} else {
			out[key] = record
		}
	case "list":
		var items []any
		if array, ok := record["data"].([]any); ok {
			items = array
		} else if array, ok := record[key].([]any); ok {
			items = array
		} else if array, ok := payload.([]any); ok {
			items = array
		} else {
			items = []any{}
		}
		out[key] = items
	}
	if spec.pagination {
		if pagination, ok := record["pagination"].(map[string]any); ok {
			out["pagination"] = pagination
		}
	}
	return out, nil
}
