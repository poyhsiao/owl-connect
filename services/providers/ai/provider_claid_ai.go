package ai

import (
	"context"
	"math"
	"net/http"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const claidAIAPIBaseURL = "https://api.claid.ai/v1"

// claidAIExecutor implements the Claid AI image editing actions.
type claidAIExecutor struct {
	client  *http.Client
	baseURL string
}

func NewClaidAIExecutor() *claidAIExecutor {
	return &claidAIExecutor{client: http.DefaultClient, baseURL: claidAIAPIBaseURL}
}

func (e *claidAIExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, err := providers.ResolveAPIKey(req.Credentials, "Claid", providers.APIKeyHeader("Authorization", "Bearer "))
	if err != nil {
		return nil, err
	}

	call := providers.ProviderCall{Headers: map[string]string{auth.HeaderName: auth.HeaderValue}}
	var normalize func(map[string]any) (any, error)
	switch req.ActionID {
	case "claid_ai.edit_image":
		body, err := claidAIBody(req.Input)
		if err != nil {
			return nil, err
		}
		call.Method, call.URL, call.Body = http.MethodPost, e.baseURL+"/image/edit", body
		normalize = func(payload map[string]any) (any, error) {
			data, err := claidAIData(payload, "edit response")
			if err != nil {
				return nil, err
			}
			input, err := claidAIRequired(data, "input")
			if err != nil {
				return nil, err
			}
			output, err := claidAIRequired(data, "output")
			if err != nil {
				return nil, err
			}
			normalizedInput, err := claidAIProcessingImage(input)
			if err != nil {
				return nil, err
			}
			normalizedOutput, err := claidAIProcessingImage(output)
			if err != nil {
				return nil, err
			}
			result := map[string]any{"input": normalizedInput, "output": normalizedOutput}
			if data["profiling"] != nil {
				result["profiling"] = data["profiling"]
			}

			return map[string]any{"result": result}, nil
		}
	case "claid_ai.submit_edit_image":
		body, err := claidAIBody(req.Input)
		if err != nil {
			return nil, err
		}
		call.Method, call.URL, call.Body = http.MethodPost, e.baseURL+"/image/edit/async", body
		normalize = func(payload map[string]any) (any, error) {
			task, err := claidAIAsyncTask(payload)
			if err != nil {
				return nil, err
			}

			return map[string]any{"task": task}, nil
		}
	case "claid_ai.get_edit_task":
		taskID, err := claidAITaskID(req.Input["taskId"])
		if err != nil {
			return nil, err
		}
		call.Method, call.URL = http.MethodGet, e.baseURL+"/image/edit/async/"+strconv.Itoa(taskID)
		normalize = func(payload map[string]any) (any, error) {
			task, err := claidAIAsyncTask(payload)
			if err != nil {
				return nil, err
			}

			return map[string]any{"task": task}, nil
		}
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	raw, status, err := providers.DoProviderCall(ctx, e.client, call)
	if err != nil {
		return nil, err
	}
	payload, err := claidAIPayload(raw)
	if err != nil {
		return nil, err
	}
	if status < 200 || status >= 300 {
		message := claidAIErrorMessage(payload)
		if message == "" {
			message = "Claid request failed."
		}
		switch status {
		case http.StatusPaymentRequired, http.StatusTooManyRequests, http.StatusServiceUnavailable:
			return nil, providers.ProviderStatusError(http.StatusTooManyRequests, message)
		case http.StatusBadRequest, http.StatusNotFound, http.StatusUnprocessableEntity:
			return nil, contract.Errorf(contract.ErrInvalidInput, "%s", message)
		}

		return nil, providers.ProviderStatusError(status, message)
	}
	record, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Claid response must be an object.")
	}

	return normalize(record)
}

func claidAIBody(input map[string]any) (map[string]any, error) {
	imageInput, err := providers.ProviderInputString(input, "input")
	if err != nil {
		return nil, err
	}
	operations, ok := input["operations"].(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrInvalidInput, "operations must be an object.")
	}
	body := map[string]any{"input": imageInput, "operations": operations}
	if output, exists := input["output"]; exists && output != nil {
		body["output"] = output
	}

	return body, nil
}

func claidAIPayload(raw []byte) (any, error) {
	if len(strings.TrimSpace(string(raw))) == 0 {
		return nil, nil
	}
	value, err := providers.ProviderJSONValue(raw)
	if err != nil {
		return strings.TrimSpace(string(raw)), nil
	}

	return value, nil
}

func claidAIErrorMessage(payload any) string {
	if text, ok := payload.(string); ok {
		return strings.TrimSpace(text)
	}
	if record, ok := payload.(map[string]any); ok {
		for _, field := range []string{"error_message", "message", "error"} {
			if message, ok := record[field].(string); ok && message != "" {
				return message
			}
		}
	}

	return ""
}

func claidAIData(payload map[string]any, label string) (map[string]any, error) {
	data, ok := payload["data"].(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Claid %s.data must be an object.", label)
	}

	return data, nil
}

func claidAIRequired(record map[string]any, field string) (map[string]any, error) {
	value, ok := record[field].(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Claid %s must be an object.", field)
	}

	return value, nil
}

func claidAIProcessingImage(record map[string]any) (map[string]any, error) {
	out := map[string]any{}
	for _, field := range []string{"ext", "mime", "format"} {
		value, err := claidAIString(record, field)
		if err != nil {
			return nil, err
		}
		out[field] = value
	}
	for _, field := range []string{"width", "height"} {
		value, ok := claidAIInteger(record[field])
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Claid %s must be an integer.", field)
		}
		out[field] = value
	}
	mps, ok := claidAINumber(record["mps"])
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Claid mps must be a number.")
	}
	out["mps"] = mps
	for _, field := range []string{"tmp_url", "object_key", "object_bucket", "object_uri", "claid_storage_uri"} {
		if value, ok := record[field].(string); ok && value != "" {
			out[field] = value
		}
	}

	return out, nil
}

func claidAIAsyncTask(payload map[string]any) (map[string]any, error) {
	data, err := claidAIData(payload, "async task response")
	if err != nil {
		return nil, err
	}
	id, ok := claidAIInteger(data["id"])
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Claid id must be an integer.")
	}
	status, err := claidAIString(data, "status")
	if err != nil {
		return nil, err
	}
	createdAt, err := claidAIString(data, "created_at")
	if err != nil {
		return nil, err
	}
	requestRecord, ok := data["request"].(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Claid data.request must be an object.")
	}
	requestInput, err := claidAIString(requestRecord, "input")
	if err != nil {
		return nil, err
	}
	operations, ok := requestRecord["operations"].(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Claid request.operations must be an object.")
	}
	request := map[string]any{"input": requestInput, "operations": operations}
	if output, exists := requestRecord["output"]; exists && output != nil {
		request["output"] = output
	}

	resultURL := any(nil)
	if value, exists := data["result_url"]; exists {
		if value == nil {
			resultURL = nil
		} else if text, ok := value.(string); ok && text != "" {
			resultURL = text
		}
	}

	errors := []any{}
	if items, ok := data["errors"].([]any); ok {
		for index, item := range items {
			record, ok := item.(map[string]any)
			if !ok {
				return nil, contract.Errorf(contract.ErrProviderRequest, "Claid errors[%d] must be an object.", index)
			}
			normalized := map[string]any{}
			for _, field := range []string{"error", "created_at"} {
				if value, ok := record[field].(string); ok && value != "" {
					normalized[field] = value
				}
			}
			if inputObject, ok := record["input_object"].(map[string]any); ok {
				image, err := claidAIProcessingImage(inputObject)
				if err != nil {
					return nil, err
				}
				normalized["input_object"] = image
			}
			if len(normalized) > 0 {
				errors = append(errors, normalized)
			}
		}
	}

	var result any
	if resultRecord, ok := data["result"].(map[string]any); ok {
		inputObject, err := claidAIRequired(resultRecord, "input_object")
		if err != nil {
			return nil, err
		}
		outputObject, err := claidAIRequired(resultRecord, "output_object")
		if err != nil {
			return nil, err
		}
		normalizedInput, err := claidAIProcessingImage(inputObject)
		if err != nil {
			return nil, err
		}
		normalizedOutput, err := claidAIProcessingImage(outputObject)
		if err != nil {
			return nil, err
		}
		result = map[string]any{"input_object": normalizedInput, "output_object": normalizedOutput}
	}

	return map[string]any{
		"id":         id,
		"status":     status,
		"result_url": resultURL,
		"created_at": createdAt,
		"request":    request,
		"errors":     errors,
		"result":     result,
	}, nil
}

func claidAITaskID(value any) (int, error) {
	number, ok := value.(float64)
	if !ok || number != math.Trunc(number) {
		return 0, contract.Errorf(contract.ErrInvalidInput, "taskId must be an integer.")
	}

	return int(number), nil
}

func claidAIString(record map[string]any, field string) (string, error) {
	value, ok := record[field].(string)
	if !ok || value == "" {
		return "", contract.Errorf(contract.ErrProviderRequest, "Claid %s is required.", field)
	}

	return value, nil
}

func claidAINumber(value any) (float64, bool) {
	switch typed := value.(type) {
	case float64:
		if !math.IsNaN(typed) && !math.IsInf(typed, 0) {
			return typed, true
		}
	case int:
		return float64(typed), true
	}

	return 0, false
}

func claidAIInteger(value any) (int, bool) {
	number, ok := claidAINumber(value)
	if !ok || number != math.Trunc(number) {
		return 0, false
	}

	return int(number), true
}
