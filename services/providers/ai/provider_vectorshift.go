package ai

import (
	"context"
	"net/http"
	"net/url"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const vectorshiftAPIBaseURL = "https://api.vectorshift.ai/v1"

type vectorshiftExecutor struct {
	client  *http.Client
	baseURL string
}

func NewVectorshiftExecutor() *vectorshiftExecutor {
	return &vectorshiftExecutor{client: http.DefaultClient, baseURL: vectorshiftAPIBaseURL}
}

func (e *vectorshiftExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "VectorShift", providers.APIKeyHeader("Authorization", "Bearer "))
	if err != nil {
		return nil, err
	}
	input := req.Input
	if input == nil {
		input = map[string]any{}
	}

	method := http.MethodGet
	var path string
	query := url.Values{}
	var body map[string]any
	switch strings.TrimPrefix(req.ActionID, "vectorshift.") {
	case "list_pipelines":
		path = "/pipelines"
		for _, key := range []string{"include_shared", "verbose"} {
			if flag, ok, err := providers.ProviderOptionalBool(input, key); err != nil {
				return nil, err
			} else if ok {
				if flag {
					query.Set(key, "true")
				} else {
					query.Set(key, "false")
				}
			}
		}
	case "get_pipeline":
		path = "/pipeline"
		for _, key := range []string{"id", "name", "username", "org_name"} {
			if text := providers.ProviderOptionalString(input, key); text != "" {
				query.Set(key, text)
			}
		}
		if query.Get("id") == "" && query.Get("name") == "" {
			return nil, contract.Errorf(contract.ErrInvalidInput, "pipeline_id or name is required.")
		}
	case "run_pipeline":
		id, err := vectorshiftPipelineID(input)
		if err != nil {
			return nil, err
		}
		inputs, ok, err := providers.ProviderOptionalObject(input, "inputs")
		if err != nil || !ok {
			return nil, contract.Errorf(contract.ErrInvalidInput, "inputs must be an object.")
		}
		if err := vectorshiftAssertJSONSafe(inputs, "inputs"); err != nil {
			return nil, err
		}
		method, path = http.MethodPost, "/pipeline/"+providers.JSEncode(id)+"/run"
		body = map[string]any{"inputs": inputs}
	case "bulk_run_pipeline":
		id, err := vectorshiftPipelineID(input)
		if err != nil {
			return nil, err
		}
		items, ok := input["runs"].([]any)
		if !ok || len(items) == 0 {
			return nil, contract.Errorf(contract.ErrInvalidInput, "runs must be a non-empty array.")
		}
		runs := make([]any, 0, len(items))
		for i, item := range items {
			run, ok := item.(map[string]any)
			if !ok {
				return nil, contract.Errorf(contract.ErrInvalidInput, "runs[%d] must be an object.", i)
			}
			inputs, ok := run["inputs"].(map[string]any)
			if !ok {
				return nil, contract.Errorf(contract.ErrInvalidInput, "runs[%d].inputs must be an object.", i)
			}
			if err := vectorshiftAssertJSONSafe(inputs, "runs"); err != nil {
				return nil, err
			}
			runs = append(runs, map[string]any{"inputs": inputs})
		}
		method, path = http.MethodPost, "/pipeline/"+providers.JSEncode(id)+"/bulk_run"
		body = map[string]any{"runs": runs}
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	headers := map[string]string{auth.HeaderName: auth.HeaderValue, "accept": "application/json"}
	if body != nil {
		headers["content-type"] = "application/json"
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  method,
		URL:     providers.ProviderURL(e.baseURL, path, query),
		Body:    body,
		Headers: headers,
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	payload, decodeErr := providers.ProviderJSONValue(raw)
	if status < 200 || status >= 300 {
		message := providers.ProviderRedactKey(providers.ProviderRESTMessage(raw), secret)
		if message == "" {
			message = "VectorShift request failed"
		}
		if status >= 400 && status < 500 && status != http.StatusTooManyRequests &&
			status != http.StatusUnauthorized && status != http.StatusForbidden {
			return nil, providers.ProviderRedactError(contract.Errorf(contract.ErrInvalidInput, "%s", message), secret)
		}
		return nil, providers.ProviderRedactError(providers.ProviderStatusError(status, message), secret)
	}
	if decodeErr != nil {
		return nil, providers.ProviderRedactError(decodeErr, secret)
	}
	record, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "VectorShift returned a non-object JSON response.")
	}
	switch strings.TrimPrefix(req.ActionID, "vectorshift.") {
	case "list_pipelines":
		statusText := providers.ProviderStringOrEmpty(record["status"])
		if statusText == "" {
			statusText = "success"
		}
		ids := []any{}
		if list, ok := record["object_ids"].([]any); ok {
			for _, item := range list {
				if text, ok := item.(string); ok {
					ids = append(ids, text)
				}
			}
		}
		pipelines := []any{}
		if list, ok := record["objects"].([]any); ok {
			for _, item := range list {
				if _, ok := item.(map[string]any); ok {
					pipelines = append(pipelines, item)
				}
			}
		}
		return map[string]any{"status": statusText, "pipeline_ids": ids, "pipelines": pipelines}, nil
	case "get_pipeline":
		object, ok := record["object"].(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "VectorShift pipeline object is missing.")
		}
		statusText := providers.ProviderStringOrEmpty(record["status"])
		if statusText == "" {
			statusText = "success"
		}
		return map[string]any{"status": statusText, "pipeline": object}, nil
	default:
		return record, nil
	}
}

func vectorshiftPipelineID(input map[string]any) (string, error) {
	return providers.ProviderInputString(input, "pipeline_id")
}

func vectorshiftAssertJSONSafe(value any, path string) error {
	switch typed := value.(type) {
	case nil, string, bool, int, float64:
		return nil
	case []any:
		for i, item := range typed {
			if err := vectorshiftAssertJSONSafe(item, path); err != nil {
				return err
			}
			_ = i
		}
		return nil
	case map[string]any:
		if typed["type"] == "file" {
			return contract.Errorf(contract.ErrInvalidInput, "file inputs are not supported in the VectorShift connector; use JSON-safe inputs only.")
		}
		if typed["type"] == "map" {
			items, ok := typed["items"].(map[string]any)
			if !ok {
				return contract.Errorf(contract.ErrInvalidInput, "%s.items must be an object.", path)
			}
			return vectorshiftAssertJSONSafe(items, path+".items")
		}
		for key, item := range typed {
			if err := vectorshiftAssertJSONSafe(item, path+"."+key); err != nil {
				return err
			}
		}
		return nil
	default:
		return contract.Errorf(contract.ErrInvalidInput, "%s is not JSON-safe.", path)
	}
}
