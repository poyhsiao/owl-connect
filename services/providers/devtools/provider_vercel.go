package devtools

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const vercelAPIBaseURL = "https://api.vercel.com"

type vercelSpec struct {
	method           string
	path             string
	required         []string
	expectedNoBody   bool
	includeTeamScope bool
}

var vercelActions = map[string]vercelSpec{
	"get_auth_user":                           {http.MethodGet, "/v2/user", nil, false, false},
	"list_teams":                              {http.MethodGet, "/v2/teams", nil, false, false},
	"get_team":                                {http.MethodGet, "/v2/teams/{teamId}", nil, false, false},
	"list_projects":                           {http.MethodGet, "/v10/projects", nil, false, true},
	"get_project":                             {http.MethodGet, "/v9/projects/{idOrName}", nil, false, true},
	"create_project":                          {http.MethodPost, "/v11/projects", []string{"name"}, false, true},
	"update_project":                          {http.MethodPatch, "/v9/projects/{idOrName}", nil, false, true},
	"list_deployments":                        {http.MethodGet, "/v7/deployments", nil, false, true},
	"get_deployment":                          {http.MethodGet, "/v13/deployments/{idOrUrl}", nil, false, true},
	"get_deployment_events":                   {http.MethodGet, "/v3/deployments/{idOrUrl}/events", nil, false, true},
	"get_runtime_logs":                        {http.MethodGet, "/v1/projects/{projectId}/deployments/{deploymentId}/runtime-logs", nil, false, true},
	"list_project_envs":                       {http.MethodGet, "/v10/projects/{idOrName}/env", nil, false, true},
	"create_project_env":                      {http.MethodPost, "/v10/projects/{idOrName}/env", []string{"key", "value", "type", "target"}, false, true},
	"update_project_env":                      {http.MethodPatch, "/v9/projects/{idOrName}/env/{id}", []string{"key", "value", "type", "target"}, false, true},
	"delete_project_env":                      {http.MethodDelete, "/v9/projects/{idOrName}/env/{id}", nil, true, true},
	"list_project_domains":                    {http.MethodGet, "/v9/projects/{idOrName}/domains", nil, false, true},
	"get_project_domain":                      {http.MethodGet, "/v9/projects/{idOrName}/domains/{domain}", nil, false, true},
	"add_project_domain":                      {http.MethodPost, "/v10/projects/{idOrName}/domains", []string{"name"}, false, true},
	"verify_project_domain":                   {http.MethodPost, "/v9/projects/{idOrName}/domains/{domain}/verify", nil, false, true},
	"get_domain_config":                       {http.MethodGet, "/v6/domains/{domain}/config", nil, false, true},
	"list_webhooks":                           {http.MethodGet, "/v1/webhooks", nil, false, true},
	"get_webhook":                             {http.MethodGet, "/v1/webhooks/{id}", nil, false, true},
	"create_webhook":                          {http.MethodPost, "/v1/webhooks", []string{"url", "events"}, false, true},
	"delete_webhook":                          {http.MethodDelete, "/v1/webhooks/{id}", nil, true, true},
	"create_git_deployment":                   {http.MethodPost, "/v13/deployments", []string{"name", "gitProvider"}, false, true},
	"create_file_deployment":                  {http.MethodPost, "/v13/deployments", []string{"name", "files"}, false, true},
	"redeploy_deployment":                     {http.MethodPost, "/v13/deployments", []string{"name", "deploymentId"}, false, true},
	"upload_deployment_file_from_url":         {http.MethodPost, "/v2/files", []string{"fileUrl"}, false, true},
	"list_deployment_files":                   {http.MethodGet, "/v6/deployments/{deploymentId}/files", nil, false, true},
	"get_deployment_file_contents":            {http.MethodGet, "/v8/deployments/{deploymentId}/files/{fileId}", nil, false, true},
	"list_deployment_aliases":                 {http.MethodGet, "/v2/deployments/{deploymentId}/aliases", nil, false, true},
	"assign_deployment_alias":                 {http.MethodPost, "/v2/deployments/{deploymentId}/aliases", []string{"alias"}, false, true},
	"update_deployment_integration_action":    {http.MethodPatch, "/v1/deployments/{deploymentId}/integrations/{integrationConfigurationId}/resources/{resourceId}/actions/{action}", []string{"status"}, false, true},
	"cancel_deployment":                       {http.MethodPatch, "/v12/deployments/{deploymentId}/cancel", nil, false, true},
	"delete_deployment":                       {http.MethodDelete, "/v13/deployments/{deploymentId}", nil, true, true},
	"promote_deployment":                      {http.MethodPost, "/v10/projects/{projectId}/promote/{deploymentId}", nil, false, true},
	"rollback_deployment":                     {http.MethodPost, "/v1/projects/{projectId}/rollback/{deploymentId}", nil, false, true},
	"get_latest_deployment_promotion_aliases": {http.MethodGet, "/v1/projects/{projectId}/promote/aliases", nil, false, true},
	"update_deployment_rollback_description":  {http.MethodPatch, "/v1/projects/{projectId}/rollback/{deploymentId}/update-description", []string{"description"}, false, true},
}

type vercelCredential struct {
	APIKey string         `json:"apiKey"`
	TeamID string         `json:"teamId"`
	Slug   string         `json:"slug"`
	Values map[string]any `json:"values"`
}

type vercelExecutor struct {
	client  *http.Client
	baseURL string
}

func NewVercelExecutor() *vercelExecutor {
	return &vercelExecutor{client: http.DefaultClient, baseURL: vercelAPIBaseURL}
}

func (e *vercelExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	var credential vercelCredential
	if err := json.Unmarshal([]byte(req.Credentials), &credential); err != nil {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The Vercel Connection credential must be JSON with an apiKey.")
	}
	secret := strings.TrimSpace(credential.APIKey)
	if secret == "" {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The Vercel Connection credential needs an apiKey.")
	}
	credTeamID, credSlug := credential.TeamID, credential.Slug
	if credTeamID == "" && credential.Values != nil {
		credTeamID = providers.ProviderStringOrEmpty(credential.Values["teamId"])
		credSlug = providers.ProviderStringOrEmpty(credential.Values["slug"])
	}
	if credTeamID != "" && credSlug != "" {
		return nil, contract.Errorf(contract.ErrInvalidInput, "teamId and slug cannot both be provided.")
	}

	action := strings.TrimPrefix(req.ActionID, "vercel.")
	spec, ok := vercelActions[action]
	if !ok {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	if action == "get_team" && providers.ProviderOptionalString(input, "teamId") == "" && credTeamID != "" {
		copied := make(map[string]any, len(input)+1)
		for key, value := range input {
			copied[key] = value
		}
		copied["teamId"] = credTeamID
		input = copied
	}

	teamID := providers.ProviderOptionalString(input, "teamId")
	slug := providers.ProviderOptionalString(input, "slug")
	if teamID == "" {
		teamID = credTeamID
	}
	if slug == "" {
		slug = credSlug
	}
	if teamID != "" && slug != "" {
		return nil, contract.Errorf(contract.ErrInvalidInput, "teamId and slug cannot both be provided.")
	}

	path, reserved, err := vercelRenderPath(spec.path, input)
	if err != nil {
		return nil, err
	}
	for _, key := range spec.required {
		if !vercelFieldPresent(input[key]) {
			return nil, contract.Errorf(contract.ErrInvalidInput, "%s is required.", key)
		}
	}

	query := url.Values{}
	var body map[string]any
	if spec.method == http.MethodGet || spec.method == http.MethodDelete {
		for key, value := range input {
			if reserved[key] || key == "teamId" || key == "slug" || value == nil {
				continue
			}
			vercelAddQuery(query, key, value)
		}
	} else {
		body = map[string]any{}
		for key, value := range input {
			if reserved[key] || key == "teamId" || key == "slug" || value == nil {
				continue
			}
			body[key] = value
		}
	}
	if spec.includeTeamScope {
		if teamID != "" {
			query.Set("teamId", teamID)
		} else if slug != "" {
			query.Set("slug", slug)
		}
	}

	target := providers.ProviderURL(e.baseURL, path, query)
	headers := map[string]string{"Authorization": "Bearer " + secret}
	if body != nil {
		headers["content-type"] = "application/json"
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: spec.method, URL: target, Body: body, Headers: headers,
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	if status < 200 || status >= 300 {
		message := providers.ProviderRedactKey(providers.ProviderRESTMessage(raw), secret)
		if message == "" {
			message = "Vercel request failed"
		}
		return nil, providers.ProviderRedactError(providers.ProviderStatusError(status, message), secret)
	}
	if status == http.StatusNoContent || len(strings.TrimSpace(string(raw))) == 0 {
		if spec.expectedNoBody {
			return map[string]any{"deleted": true}, nil
		}
		return map[string]any{}, nil
	}
	payload, err := providers.ProviderJSONValue(raw)
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	return payload, nil
}

func vercelRenderPath(template string, input map[string]any) (string, map[string]bool, error) {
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
			return "", nil, contract.Errorf(contract.ErrInvalidInput, "The Vercel action path is invalid.")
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

func vercelFieldPresent(value any) bool {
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

func vercelAddQuery(query url.Values, key string, value any) {
	switch typed := value.(type) {
	case []any:
		for _, item := range typed {
			vercelAddQuery(query, key, item)
		}
	case map[string]any:
		if raw, err := json.Marshal(typed); err == nil {
			query.Add(key, string(raw))
		}
	default:
		query.Add(key, providers.ProviderStringValue(value))
	}
}
