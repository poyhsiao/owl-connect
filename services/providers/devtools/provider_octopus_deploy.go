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

const octopusDeployDefaultBaseURL = "https://octopus.com"

type octopusDeployExecutor struct {
	client  *http.Client
	baseURL string
}

func NewOctopusDeployExecutor() *octopusDeployExecutor {
	return &octopusDeployExecutor{client: http.DefaultClient}
}

var octopusDeployActions = map[string]struct {
	path  string
	query []string
}{
	"octopus_deploy.get_current_user":  {"/users/me", nil},
	"octopus_deploy.list_spaces":       {"/spaces", []string{"ids", "name", "partialName", "skip", "take"}},
	"octopus_deploy.list_projects":     {"/spaces/{space}/projects", []string{"ids", "partialName", "skip", "take"}},
	"octopus_deploy.get_project":       {"/spaces/{space}/projects/{id}", nil},
	"octopus_deploy.list_environments": {"/spaces/{space}/environments", []string{"ids", "partialName", "skip", "take"}},
	"octopus_deploy.get_environment":   {"/spaces/{space}/environments/{id}", nil},
	"octopus_deploy.list_releases":     {"/spaces/{space}/releases", []string{"skip", "take"}},
	"octopus_deploy.get_release":       {"/spaces/{space}/releases/{id}", nil},
	"octopus_deploy.list_deployments":  {"/spaces/{space}/deployments", []string{"channels", "environments", "ids", "partialName", "projects", "skip", "take", "taskState", "tenants"}},
	"octopus_deploy.get_deployment":    {"/spaces/{space}/deployments/{id}", nil},
	"octopus_deploy.list_tasks": {"/spaces/{space}/tasks", []string{
		"active", "batch", "description", "environment", "fromCompletedDate", "fromQueueDate", "fromStartDate",
		"hasPendingInterruptions", "hasPendingPreconditions", "hasWarningsOrErrors", "ids", "name", "node",
		"partialName", "project", "runbook", "running", "skip", "states", "take", "tenant", "tenantTag",
		"toCompletedDate", "toQueueDate", "toStartDate",
	}},
	"octopus_deploy.get_task": {"/spaces/{space}/tasks/{id}", nil},
}

func (e *octopusDeployExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	action, ok := octopusDeployActions[req.ActionID]
	if !ok {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	var credential struct {
		APIKey  string `json:"apiKey"`
		BaseURL string `json:"baseUrl"`
	}
	if err := json.Unmarshal([]byte(req.Credentials), &credential); err != nil {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The Octopus Deploy Connection credential must be JSON with apiKey and baseUrl.")
	}
	credential.APIKey = strings.TrimSpace(credential.APIKey)
	if credential.APIKey == "" {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The Octopus Deploy Connection needs an apiKey.")
	}
	baseURL := e.baseURL
	if baseURL == "" {
		url, err := octopusDeployNormalizeBaseURL(credential.BaseURL)
		if err != nil {
			return nil, err
		}
		baseURL = url
	}

	path := action.path
	if strings.Contains(path, "{space}") {
		space, err := providers.ProviderInputString(req.Input, "spaceIdentifier")
		if err != nil {
			return nil, err
		}
		path = strings.ReplaceAll(path, "{space}", providers.JSEncode(space))
	}
	if strings.Contains(path, "{id}") {
		id, err := providers.ProviderInputString(req.Input, "id")
		if err != nil {
			return nil, err
		}
		path = strings.ReplaceAll(path, "{id}", providers.JSEncode(id))
	}
	if skip, ok, err := providers.ProviderOptionalInt(req.Input, "skip"); err != nil || ok && skip < 0 {
		return nil, contract.Errorf(contract.ErrInvalidInput, "skip must be non-negative.")
	}
	if take, ok, err := providers.ProviderOptionalInt(req.Input, "take"); err != nil || ok && take < 1 {
		return nil, contract.Errorf(contract.ErrInvalidInput, "take must be at least 1.")
	}
	query := url.Values{}
	for _, key := range action.query {
		value, ok := req.Input[key]
		if !ok || value == nil {
			continue
		}
		switch typed := value.(type) {
		case []any:
			for _, item := range typed {
				if text := providers.ProviderStringValue(item); text != "" {
					query.Add(key, text)
				}
			}
		default:
			text := providers.ProviderStringValue(value)
			if number, ok := value.(int); ok {
				text = strconv.Itoa(number)
			}
			if text != "" {
				query.Set(key, text)
			}
		}
	}

	target := strings.TrimRight(baseURL, "/") + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  http.MethodGet,
		URL:     target,
		Headers: map[string]string{"X-Octopus-ApiKey": credential.APIKey},
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, credential.APIKey)
	}
	object, err := providers.ProviderJSONObject(raw, "Octopus Deploy")
	if err != nil {
		return nil, providers.ProviderRedactError(err, credential.APIKey)
	}
	if status < http.StatusOK || status >= http.StatusMultipleChoices {
		message := octopusDeployErrorMessage(object)
		if message == "" {
			message = "Octopus Deploy request failed."
		}
		if status == http.StatusBadRequest || status == http.StatusNotFound || status == http.StatusUnprocessableEntity {
			return nil, providers.ProviderRedactError(contract.Errorf(contract.ErrInvalidInput, "%s", message), credential.APIKey)
		}
		return nil, providers.ProviderRedactError(providers.ProviderStatusError(status, message), credential.APIKey)
	}

	if req.ActionID == "octopus_deploy.get_current_user" {
		return map[string]any{"user": object, "raw": object}, nil
	}
	if strings.HasPrefix(req.ActionID, "octopus_deploy.get_") {
		return map[string]any{"resource": object, "raw": object}, nil
	}
	items, _ := object["Items"].([]any)
	if items == nil {
		items = []any{}
	}
	filtered := make([]any, 0, len(items))
	for _, item := range items {
		if _, ok := item.(map[string]any); ok {
			filtered = append(filtered, item)
		}
	}
	links, _ := object["Links"].(map[string]any)
	if links == nil {
		links = map[string]any{}
	}
	return map[string]any{
		"items": filtered,
		"pagination": map[string]any{
			"totalResults":   providers.ProviderNullableNumber(object["TotalResults"]),
			"itemsPerPage":   providers.ProviderNullableNumber(object["ItemsPerPage"]),
			"numberOfPages":  providers.ProviderNullableNumber(object["NumberOfPages"]),
			"lastPageNumber": providers.ProviderNullableNumber(object["LastPageNumber"]),
			"links":          links,
		},
		"raw": object,
	}, nil
}

func octopusDeployNormalizeBaseURL(raw string) (string, error) {
	parsed, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" {
		return "", contract.Errorf(contract.ErrInvalidInput, "baseUrl must be a public HTTP or HTTPS URL.")
	}
	if parsed.User != nil {
		return "", contract.Errorf(contract.ErrInvalidInput, "baseUrl must not include credentials.")
	}
	if err := providers.CheckPublicProviderTarget(parsed.Hostname()); err != nil {
		return "", contract.Errorf(contract.ErrInvalidInput, "baseUrl must target a public host.")
	}
	parsed.RawQuery, parsed.Fragment = "", ""
	path := strings.TrimRight(parsed.Path, "/")
	if !strings.HasSuffix(path, "/api") {
		path += "/api"
	}
	parsed.Path = path
	return strings.TrimRight(parsed.String(), "/"), nil
}

func octopusDeployErrorMessage(object map[string]any) string {
	for _, key := range []string{"ErrorMessage", "Message", "message"} {
		if text := providers.ProviderOptionalString(object, key); text != "" {
			return text
		}
	}
	return ""
}
