package ai

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"

	"app/services/contract"
	"app/services/providers"
)

const (
	fusionAPIDefaultBaseURL     = "https://fusion-api.oomol.com"
	fusionAPILongRunningTimeout = 300 * time.Second
)

type fusionAPIExecutor struct {
	client  *http.Client
	baseURL string
}

func NewFusionAPIExecutor() *fusionAPIExecutor {
	return &fusionAPIExecutor{client: http.DefaultClient, baseURL: fusionAPIDefaultBaseURL}
}

func (e *fusionAPIExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	var operation *fusionAPIOperation
	for index := range fusionAPIOperations {
		if fusionAPIOperations[index].action == req.ActionID {
			operation = &fusionAPIOperations[index]
			break
		}
	}
	if operation == nil {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "OOMOL Fusion API", providers.APIKeyHeader("Authorization", "Bearer "))
	if err != nil {
		return nil, err
	}
	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	if err := fusionAPIValidate(operation, input); err != nil {
		return nil, err
	}

	path, err := fusionAPIBuildPath(operation, input)
	if err != nil {
		return nil, err
	}
	pathParams := map[string]bool{}
	for _, placeholder := range fusionAPIPathParams(operation.path) {
		pathParams[placeholder] = true
	}

	method := operation.method
	if method == "" {
		method = http.MethodGet
	}
	target := strings.TrimRight(e.baseURL, "/") + "/" + strings.TrimLeft(path, "/")
	var body any
	headers := map[string]string{auth.HeaderName: auth.HeaderValue}
	if method == http.MethodGet {
		query := url.Values{}
		for key, value := range input {
			if pathParams[key] || value == nil {
				continue
			}
			fusionAPIAppendQuery(query, key, value)
		}
		if len(query) > 0 {
			target += "?" + query.Encode()
		}
	} else {
		bodyMap := map[string]any{}
		for key, value := range input {
			if !pathParams[key] {
				bodyMap[key] = value
			}
		}
		if len(bodyMap) > 0 {
			body = bodyMap
		}
	}

	timeout := providers.ProviderRequestTimeout
	if path == "/v1/deepseek-ocr/action/recognize" || path == "/v1/jina-reader/action/read" {
		timeout = fusionAPILongRunningTimeout
	}
	raw, status, callErr := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  method,
		URL:     target,
		Body:    body,
		Headers: headers,
		Timeout: timeout,
	})
	if callErr != nil {
		return nil, providers.ProviderRedactError(callErr, secret)
	}
	if !fusionAPIStatusAllowed(operation, status) {
		return nil, providers.ProviderRedactError(fusionAPIStatusError(status, raw), secret)
	}
	payload, parseErr := providers.ProviderJSONValue(raw)
	if parseErr != nil {
		return nil, providers.ProviderRedactError(contract.Errorf(contract.ErrProviderRequest, "fusion-api returned invalid JSON."), secret)
	}
	return fusionAPINormalizePayload(payload), nil
}

func fusionAPIValidate(operation *fusionAPIOperation, input map[string]any) error {
	for _, field := range operation.fields {
		value, present := input[field.name]
		if !present || value == nil {
			if field.required {
				return contract.Errorf(contract.ErrInvalidInput, "%s is required.", field.name)
			}
			continue
		}
		if text, ok := value.(string); ok && field.required && strings.TrimSpace(text) == "" {
			return contract.Errorf(contract.ErrInvalidInput, "%s is required.", field.name)
		}
		if len(field.enum) > 0 {
			text := providers.ProviderStringValue(value)
			allowed := false
			for _, option := range field.enum {
				if option == text {
					allowed = true
					break
				}
			}
			if !allowed {
				return contract.Errorf(contract.ErrInvalidInput, "%s must be one of: %s.", field.name, strings.Join(field.enum, ", "))
			}
		}
		if field.minimum != nil || field.maximum != nil {
			number, ok, err := providers.ProviderOptionalNumber(input, field.name)
			if err != nil {
				return err
			}
			if ok {
				if field.minimum != nil && number < *field.minimum {
					return contract.Errorf(contract.ErrInvalidInput, "%s must be at least %v.", field.name, *field.minimum)
				}
				if field.maximum != nil && number > *field.maximum {
					return contract.Errorf(contract.ErrInvalidInput, "%s must be at most %v.", field.name, *field.maximum)
				}
			}
		}
	}
	return nil
}

func fusionAPIPathParams(path string) []string {
	params := []string{}
	for _, segment := range strings.Split(path, "/") {
		if strings.HasPrefix(segment, "{") && strings.HasSuffix(segment, "}") {
			params = append(params, strings.TrimSuffix(strings.TrimPrefix(segment, "{"), "}"))
		}
	}
	return params
}

func fusionAPIBuildPath(operation *fusionAPIOperation, input map[string]any) (string, error) {
	path := operation.path
	for _, param := range fusionAPIPathParams(path) {
		value, err := providers.ProviderInputString(input, param)
		if err != nil {
			return "", err
		}
		path = strings.ReplaceAll(path, "{"+param+"}", providers.JSEncode(value))
	}
	return path, nil
}

func fusionAPIAppendQuery(query url.Values, key string, value any) {
	switch typed := value.(type) {
	case []any:
		for _, item := range typed {
			fusionAPIAppendQuery(query, key, item)
		}
	case map[string]any:
		raw, err := json.Marshal(typed)
		if err == nil {
			query.Add(key, string(raw))
		}
	case bool:
		if typed {
			query.Add(key, "true")
		} else {
			query.Add(key, "false")
		}
	default:
		query.Add(key, providers.ProviderStringValue(value))
	}
}

func fusionAPIStatusAllowed(operation *fusionAPIOperation, status int) bool {
	for _, allowed := range operation.statuses {
		if allowed == status {
			return true
		}
	}
	return false
}

func fusionAPIStatusError(status int, raw []byte) error {
	var record map[string]any
	_ = json.Unmarshal(raw, &record)
	message := strings.TrimSpace(string(raw))
	state := ""
	if record != nil {
		state = providers.ProviderOptionalString(record, "state")
		if value := providers.ProviderOptionalString(record, "error"); value != "" {
			message = value
		} else if value := providers.ProviderOptionalString(record, "message"); value != "" {
			message = value
		}
	}
	if message == "" {
		message = fmt.Sprintf("fusion-api request failed with %d", status)
	}
	if status == http.StatusBadRequest || status == http.StatusUnprocessableEntity || (status == http.StatusInternalServerError && state == "params_error") {
		return contract.Errorf(contract.ErrInvalidInput, "%s", message)
	}
	return providers.ProviderStatusError(status, message)
}

func fusionAPINormalizePayload(payload any) any {
	record, ok := payload.(map[string]any)
	if !ok {
		return payload
	}
	success, hasSuccess := record["success"].(bool)
	state, _ := record["state"].(string)
	switch {
	case hasSuccess && success && record["sessionID"] != nil:
		return map[string]any{"sessionId": record["sessionID"]}
	case hasSuccess && success && state == "completed":
		if data, present := record["data"]; present {
			return map[string]any{"state": "completed", "data": data}
		}
		return map[string]any{"state": "completed"}
	case hasSuccess && success && state == "processing":
		return map[string]any{"state": "processing", "progress": record["progress"]}
	case (hasSuccess && success && state == "failed") || (hasSuccess && !success && state == "error"):
		return map[string]any{"state": "failed", "error": fusionAPIErrorMessage(payload, "fusion-api task failed")}
	case hasSuccess && !success && state == "not_found":
		return map[string]any{"state": "not_found", "error": record["error"]}
	case hasSuccess && success:
		if data, present := record["data"]; present {
			return data
		}
	}
	return payload
}

func fusionAPIErrorMessage(payload any, fallback string) string {
	record, ok := payload.(map[string]any)
	if !ok {
		return fallback
	}
	if text := providers.ProviderOptionalString(record, "error"); text != "" {
		return text
	}
	if nested, ok := record["error"].(map[string]any); ok {
		if text := providers.ProviderOptionalString(nested, "message"); text != "" {
			return text
		}
	}
	if text := providers.ProviderOptionalString(record, "message"); text != "" {
		return text
	}
	return fallback
}
