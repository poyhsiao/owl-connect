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

const (
	langsmithUSAPIURL   = "https://api.smith.langchain.com"
	langsmithEUAPIURL   = "https://eu.api.smith.langchain.com"
	langsmithAPACAPIURL = "https://apac.api.smith.langchain.com"
	langsmithAWSAPIURL  = "https://aws.api.smith.langchain.com"
)

// langsmithExecutor implements the LangSmith workspace, project, dataset and example actions.
type langsmithExecutor struct {
	client  *http.Client
	baseURL string
}

func NewLangsmithExecutor() *langsmithExecutor {
	return &langsmithExecutor{client: http.DefaultClient, baseURL: langsmithUSAPIURL}
}

func (e *langsmithExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "LangSmith", providers.APIKeyHeader("X-Api-Key", ""))
	if err != nil {
		return nil, err
	}
	var credential struct {
		Region      string `json:"region"`
		WorkspaceID string `json:"workspaceId"`
	}
	if err := json.Unmarshal([]byte(req.Credentials), &credential); err != nil {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The LangSmith Connection credential must be JSON with an apiKey.")
	}
	region := strings.TrimSpace(credential.Region)
	if region == "" {
		region = "us"
	}
	baseURL := map[string]string{
		"us": langsmithUSAPIURL, "eu": langsmithEUAPIURL,
		"apac": langsmithAPACAPIURL, "aws_us": langsmithAWSAPIURL,
	}[region]
	if baseURL == "" {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "region must be us, eu, apac, or aws_us.")
	}
	if e.baseURL != langsmithUSAPIURL {
		baseURL = e.baseURL
	}

	var method, path, key string
	query := url.Values{}
	var body any
	switch req.ActionID {
	case "langsmith.list_workspaces":
		path, key = "/api/v1/workspaces", "workspaces"
		langsmithQuery(query, req.Input, []string{"include_deleted", "data_plane_id"})
	case "langsmith.list_projects":
		path, key = "/api/v1/sessions", "projects"
		langsmithQuery(query, req.Input, []string{"name", "name_contains", "include_stats", "sort_by_desc", "offset", "limit"})
	case "langsmith.get_project":
		var id string
		id, err = providers.ProviderInputString(req.Input, "projectId")
		path, key = "/api/v1/sessions/"+url.PathEscape(id), "project"
		langsmithQuery(query, req.Input, []string{"include_stats"})
	case "langsmith.create_project":
		method, path, key = http.MethodPost, "/api/v1/sessions", "project"
		langsmithQuery(query, req.Input, []string{"upsert"})
		body = langsmithPick(req.Input, []string{
			"name", "description", "start_time", "end_time", "extra",
			"default_dataset_id", "reference_dataset_id",
		}, map[string]string{
			"start_time": "start_time", "end_time": "end_time",
			"default_dataset_id": "default_dataset_id", "reference_dataset_id": "reference_dataset_id",
		})
	case "langsmith.list_datasets":
		path, key = "/api/v1/datasets", "datasets"
		langsmithQuery(query, req.Input, []string{"name", "name_contains", "data_type", "offset", "limit"})
	case "langsmith.get_dataset":
		var id string
		id, err = providers.ProviderInputString(req.Input, "datasetId")
		path, key = "/api/v1/datasets/"+url.PathEscape(id), "dataset"
	case "langsmith.create_dataset":
		method, path, key = http.MethodPost, "/api/v1/datasets", "dataset"
		body = langsmithPick(req.Input, []string{
			"name", "description", "data_type", "inputs_schema_definition",
			"outputs_schema_definition", "metadata", "externally_managed",
		}, nil)
	case "langsmith.list_examples":
		path, key = "/api/v1/examples", "examples"
		langsmithQuery(query, req.Input, []string{"full_text_contains", "as_of", "offset", "limit"})
		if dataset := providers.ProviderOptionalString(req.Input, "datasetId"); dataset != "" {
			query.Set("dataset", dataset)
		}
	case "langsmith.get_example":
		var id string
		id, err = providers.ProviderInputString(req.Input, "exampleId")
		path, key = "/api/v1/examples/"+url.PathEscape(id), "example"
		langsmithQuery(query, req.Input, []string{"as_of"})
		if dataset := providers.ProviderOptionalString(req.Input, "datasetId"); dataset != "" {
			query.Set("dataset", dataset)
		}
	case "langsmith.create_example":
		method, path, key = http.MethodPost, "/api/v1/examples", "example"
		body = langsmithPick(req.Input, []string{"datasetId", "inputs", "outputs", "metadata", "split", "id", "created_at"}, map[string]string{"datasetId": "dataset_id"})
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	if err != nil {
		return nil, err
	}

	target := strings.TrimRight(baseURL, "/") + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	if method == "" {
		method = http.MethodGet
	}
	headers := map[string]string{auth.HeaderName: auth.HeaderValue}
	if workspaceID := strings.TrimSpace(credential.WorkspaceID); workspaceID != "" {
		headers["X-Tenant-Id"] = workspaceID
	}
	if body != nil {
		headers["content-type"] = "application/json"
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: method, URL: target, Headers: headers, Body: body,
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	if status < 200 || status >= 300 {
		return nil, providers.ProviderUpstreamError(raw, status, secret, "LangSmith")
	}
	value, err := providers.ProviderJSONValue(raw)
	if err != nil {
		return nil, err
	}
	if items, ok := value.([]any); ok {
		return map[string]any{key: items}, nil
	}
	record, ok := value.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "LangSmith returned an invalid response.")
	}
	if strings.HasPrefix(key, "list_") {
		return map[string]any{key: []any{}}, nil
	}

	return map[string]any{key: record}, nil
}

func langsmithQuery(query url.Values, input map[string]any, fields []string) {
	for _, field := range fields {
		switch typed := input[field].(type) {
		case string:
			if strings.TrimSpace(typed) != "" {
				query.Set(field, typed)
			}
		case float64, int, bool:
			query.Set(field, fmt.Sprint(typed))
		}
	}
}

func langsmithPick(input map[string]any, fields []string, rename map[string]string) map[string]any {
	out := map[string]any{}
	for _, field := range fields {
		if value, ok := input[field]; ok {
			to := field
			if mapped, exists := rename[field]; exists {
				to = mapped
			}
			out[to] = value
		}
	}

	return out
}
