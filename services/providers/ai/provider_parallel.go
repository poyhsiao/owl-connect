package ai

import (
	"context"
	"net/http"
	"net/url"

	"app/services/contract"
	"app/services/providers"
)

const parallelAPIBaseURL = "https://api.parallel.ai"

type parallelExecutor struct {
	client  *http.Client
	baseURL string
}

func NewParallelExecutor() *parallelExecutor {
	return &parallelExecutor{client: http.DefaultClient, baseURL: parallelAPIBaseURL}
}

var parallelBodyFields = map[string][]string{
	"parallel.search":  {"objective", "search_queries", "mode", "max_chars_total", "session_id", "client_model", "advanced_settings"},
	"parallel.extract": {"urls", "objective", "search_queries", "max_chars_total", "session_id", "client_model", "advanced_settings"},
	"parallel.create_task_run": {"processor", "input", "metadata", "source_policy", "advanced_settings", "task_spec",
		"previous_interaction_id", "enable_events", "webhook"},
}

func (e *parallelExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Parallel", providers.APIKeyHeader("x-api-key", ""))
	if err != nil {
		return nil, err
	}
	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	method := http.MethodPost
	path := ""
	var body any
	switch req.ActionID {
	case "parallel.search", "parallel.extract", "parallel.create_task_run":
		switch req.ActionID {
		case "parallel.search":
			path = "/v1/search"
			if _, ok := input["search_queries"].([]any); !ok {
				return nil, contract.Errorf(contract.ErrInvalidInput, "search_queries must be an array.")
			}
		case "parallel.extract":
			path = "/v1/extract"
			if _, ok := input["urls"].([]any); !ok {
				return nil, contract.Errorf(contract.ErrInvalidInput, "urls must be an array.")
			}
		default:
			path = "/v1/tasks/runs"
			if _, err := providers.ProviderInputString(input, "processor"); err != nil {
				return nil, err
			}
			if _, ok := input["input"].(map[string]any); !ok {
				return nil, contract.Errorf(contract.ErrInvalidInput, "input must be an object.")
			}
		}
		payload := map[string]any{}
		for _, key := range parallelBodyFields[req.ActionID] {
			if value, present := input[key]; present && value != nil {
				payload[key] = value
			}
		}
		body = payload
	case "parallel.retrieve_task_run", "parallel.retrieve_task_run_result":
		runID, err := providers.ProviderInputString(input, "run_id")
		if err != nil {
			return nil, err
		}
		method = http.MethodGet
		path = "/v1/tasks/runs/" + providers.JSEncode(runID)
		if req.ActionID == "parallel.retrieve_task_run_result" {
			path += "/result"
			if timeout, present := input["timeout"]; present && timeout != nil {
				path += "?timeout=" + url.QueryEscape(providers.ProviderStringValue(timeout))
			}
		}
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	headers := map[string]string{auth.HeaderName: auth.HeaderValue, "accept": "application/json"}
	if body != nil {
		headers["content-type"] = "application/json"
	}
	if beta := providers.ProviderOptionalString(input, "parallel_beta"); beta != "" {
		headers["parallel-beta"] = beta
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: method, URL: e.baseURL + path, Headers: headers, Body: body,
	})
	if err != nil {
		return nil, providers.ProviderRedactAll(err, secret)
	}
	payload, _ := providers.ProviderJSONValue(raw)
	if status < 200 || status >= 300 {
		return nil, providers.ProviderRedactError(parallelStatusError(status, payload), secret)
	}
	record, ok := payload.(map[string]any)
	if !ok {
		return nil, providers.ProviderRedactError(contract.Errorf(contract.ErrProviderRequest, "Parallel returned an invalid JSON payload."), secret)
	}
	switch req.ActionID {
	case "parallel.search", "parallel.extract":
		out := map[string]any{"raw": record}
		if req.ActionID == "parallel.search" {
			out["search_id"] = providers.ProviderStringOrEmpty(record["search_id"])
		} else {
			out["extract_id"] = providers.ProviderStringOrEmpty(record["extract_id"])
			out["errors"] = providers.ProviderNullableArray(record["errors"])
		}
		results, _ := record["results"].([]any)
		if results == nil {
			results = []any{}
		}
		out["results"] = results
		out["warnings"] = providers.ProviderNullableArray(record["warnings"])
		out["usage"] = providers.ProviderNullableArray(record["usage"])
		out["session_id"] = providers.ProviderStringOrEmpty(record["session_id"])
		return out, nil
	case "parallel.create_task_run", "parallel.retrieve_task_run":
		return map[string]any{"run": record}, nil
	}
	out := map[string]any{"raw": record}
	run, _ := record["run"].(map[string]any)
	if run == nil {
		run = map[string]any{}
	}
	out["run"] = run
	out["output"] = record["output"]

	return out, nil
}

func parallelStatusError(status int, payload any) error {
	message := providers.ProviderErrorMessage(payload)
	if status == http.StatusRequestTimeout {
		return providers.ProviderStatusError(http.StatusGatewayTimeout, message)
	}
	if status == http.StatusUnauthorized || status == http.StatusForbidden ||
		status == http.StatusNotFound || status == http.StatusUnprocessableEntity {
		return contract.Errorf(contract.ErrInvalidInput, "%s", message)
	}

	return providers.ProviderStatusError(status, message)
}
