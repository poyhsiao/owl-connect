package devtools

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

const bitriseBaseURL = "https://api.bitrise.io/v0.1"

// BitriseExecutor implements the Bitrise app, build and trigger actions.
type BitriseExecutor struct {
	Client  *http.Client
	BaseURL string
}

func NewBitriseExecutor() *BitriseExecutor {
	return &BitriseExecutor{}
}

func (e *BitriseExecutor) baseURL() string {
	if e.BaseURL != "" {
		return e.BaseURL
	}

	return bitriseBaseURL
}

func (e *BitriseExecutor) client() *http.Client {
	if e.Client != nil {
		return e.Client
	}

	return http.DefaultClient
}

func (e *BitriseExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	switch req.ActionID {
	case "bitrise.list_apps", "bitrise.list_builds", "bitrise.get_build", "bitrise.trigger_build":
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	auth, err := providers.ResolveAPIKey(req.Credentials, "Bitrise", providers.APIKeyHeader("Authorization", ""))
	if err != nil {
		return nil, err
	}

	switch req.ActionID {
	case "bitrise.list_apps":
		payload, err := e.request(ctx, auth, http.MethodGet, "/apps", bitriseQuery(req.Input, [][2]string{
			{"sortBy", "sort_by"}, {"next", "next"}, {"limit", "limit"}, {"title", "title"}, {"projectType", "project_type"},
		}), nil)
		if err != nil {
			return nil, err
		}
		record, err := bitriseObject(payload, "bitrise apps response")
		if err != nil {
			return nil, err
		}
		apps, err := bitriseArray(record["data"], "bitrise apps data")
		if err != nil {
			return nil, err
		}

		return bitrisePage("apps", apps, record["paging"]), nil
	case "bitrise.list_builds":
		appSlug, err := providers.ProviderInputString(req.Input, "appSlug")
		if err != nil {
			return nil, err
		}
		payload, err := e.request(ctx, auth, http.MethodGet, "/apps/"+url.PathEscape(strings.TrimSpace(appSlug))+"/builds", bitriseQuery(req.Input, [][2]string{
			{"sortBy", "sort_by"}, {"branch", "branch"}, {"workflow", "workflow"}, {"commitMessage", "commit_message"},
			{"triggerEventType", "trigger_event_type"}, {"pullRequestId", "pull_request_id"}, {"buildNumber", "build_number"},
			{"after", "after"}, {"before", "before"}, {"status", "status"}, {"isPipelineBuild", "is_pipeline_build"},
			{"next", "next"}, {"limit", "limit"},
		}), nil)
		if err != nil {
			return nil, err
		}
		record, err := bitriseObject(payload, "bitrise builds response")
		if err != nil {
			return nil, err
		}
		builds, err := bitriseArray(record["data"], "bitrise builds data")
		if err != nil {
			return nil, err
		}

		return bitrisePage("builds", builds, record["paging"]), nil
	case "bitrise.get_build":
		appSlug, err := providers.ProviderInputString(req.Input, "appSlug")
		if err != nil {
			return nil, err
		}
		buildSlug, err := providers.ProviderInputString(req.Input, "buildSlug")
		if err != nil {
			return nil, err
		}
		payload, err := e.request(ctx, auth, http.MethodGet, "/apps/"+url.PathEscape(strings.TrimSpace(appSlug))+"/builds/"+url.PathEscape(strings.TrimSpace(buildSlug)), nil, nil)
		if err != nil {
			return nil, err
		}
		record, err := bitriseObject(payload, "bitrise build response")
		if err != nil {
			return nil, err
		}
		build, err := bitriseObject(record["data"], "bitrise build data")
		if err != nil {
			return nil, err
		}

		return map[string]any{"build": build}, nil
	default:
		appSlug, err := providers.ProviderInputString(req.Input, "appSlug")
		if err != nil {
			return nil, err
		}
		body, err := bitriseTriggerBody(req.Input)
		if err != nil {
			return nil, err
		}
		payload, err := e.request(ctx, auth, http.MethodPost, "/apps/"+url.PathEscape(strings.TrimSpace(appSlug))+"/builds", nil, body)
		if err != nil {
			return nil, err
		}
		trigger, err := bitriseObject(payload, "bitrise trigger response")
		if err != nil {
			return nil, err
		}

		return map[string]any{"trigger": trigger}, nil
	}
}

func (e *BitriseExecutor) request(ctx context.Context, auth providers.APIKeyAuth, method, path string, query url.Values, body any) (any, error) {
	endpoint := e.baseURL() + path
	if encoded := query.Encode(); encoded != "" {
		endpoint += "?" + encoded
	}

	raw, status, err := providers.DoProviderCall(ctx, e.client(), providers.ProviderCall{
		Method:  method,
		URL:     endpoint,
		Body:    body,
		Headers: map[string]string{auth.HeaderName: auth.HeaderValue},
	})
	if err != nil {
		return nil, err
	}

	payload := any(nil)
	if len(raw) > 0 {
		if err := json.Unmarshal(raw, &payload); err != nil {
			return nil, contract.Errorf(contract.ErrProviderRequest, "bitrise returned invalid JSON")
		}
	}
	if status < 200 || status >= 300 {
		message := bitriseErrorMessage(payload)
		if message == "" {
			message = fmt.Sprintf("bitrise request failed with status %d", status)
		}

		return nil, providers.ProviderStatusError(status, message)
	}

	return payload, nil
}

func bitriseQuery(input map[string]any, mappings [][2]string) url.Values {
	query := url.Values{}
	for _, mapping := range mappings {
		value := input[mapping[0]]
		if value == nil || value == "" {
			continue
		}
		query.Add(mapping[1], fmt.Sprint(value))
	}

	return query
}

func bitrisePage(field string, items []any, paging any) map[string]any {
	page := map[string]any{field: items}
	if record, ok := paging.(map[string]any); ok {
		page["paging"] = record
	}

	return page
}

func bitriseObject(value any, label string) (map[string]any, error) {
	record, ok := value.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "%s is not an object", label)
	}

	return record, nil
}

func bitriseArray(value any, label string) ([]any, error) {
	items, ok := value.([]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "%s is not an array", label)
	}

	return items, nil
}

func bitriseErrorMessage(payload any) string {
	if text, ok := payload.(string); ok && text != "" {
		return text
	}
	record, _ := payload.(map[string]any)
	for _, field := range []string{"message", "error_msg", "error"} {
		if text, ok := record[field].(string); ok && text != "" {
			return text
		}
	}

	return ""
}

func bitriseTriggerBody(input map[string]any) (map[string]any, error) {
	buildParams := map[string]any{}
	for _, field := range [][2]string{
		{"branch", "branch"}, {"workflowId", "workflow_id"}, {"pipelineId", "pipeline_id"},
		{"commitHash", "commit_hash"}, {"tag", "tag"}, {"branchDest", "branch_dest"},
		{"machineTypeId", "machine_type_id"}, {"stack", "stack"},
	} {
		if value := strings.TrimSpace(providers.ProviderOptionalString(input, field[0])); value != "" {
			buildParams[field[1]] = value
		}
	}
	for _, field := range [][2]string{
		{"pullRequestId", "pull_request_id"}, {"skipGitStatusReport", "skip_git_status_report"}, {"priority", "priority"},
	} {
		if value := input[field[0]]; value != nil {
			buildParams[field[1]] = value
		}
	}
	environments, err := bitriseEnvironments(input["environments"])
	if err != nil {
		return nil, err
	}
	if environments != nil {
		buildParams["environments"] = environments
	}

	if buildParams["branch"] == nil && buildParams["tag"] == nil && buildParams["commit_hash"] == nil &&
		buildParams["workflow_id"] == nil && buildParams["pipeline_id"] == nil {
		return nil, contract.Errorf(contract.ErrInvalidInput, "trigger_build requires at least one of branch, tag, commitHash, workflowId, or pipelineId")
	}

	return map[string]any{"hook_info": map[string]any{"type": "bitrise"}, "build_params": buildParams}, nil
}

func bitriseEnvironments(value any) ([]any, error) {
	if value == nil {
		return nil, nil
	}
	items, ok := value.([]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrInvalidInput, "environments must be an array")
	}

	environments := make([]any, 0, len(items))
	for _, item := range items {
		record, ok := item.(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrInvalidInput, "bitrise environment input is not an object")
		}
		key := strings.TrimSpace(providers.ProviderOptionalString(record, "key"))
		if key == "" {
			return nil, contract.Errorf(contract.ErrInvalidInput, "environments.key is required")
		}
		rawValue, ok := record["value"].(string)
		if !ok {
			return nil, contract.Errorf(contract.ErrInvalidInput, "environments.value is required")
		}
		environment := map[string]any{"mapped_to": key, "value": rawValue}
		if expand, ok := record["isExpand"].(bool); ok {
			environment["is_expand"] = expand
		}
		environments = append(environments, environment)
	}

	return environments, nil
}
