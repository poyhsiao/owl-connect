package devtools

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const cronlyticDefaultBaseURL = "https://api.cronlytic.com/prog"

type cronlyticExecutor struct {
	client  *http.Client
	baseURL string
}

func NewCronlyticExecutor() *cronlyticExecutor {
	return &cronlyticExecutor{client: http.DefaultClient, baseURL: cronlyticDefaultBaseURL}
}

func (e *cronlyticExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	_, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Cronlytic", providers.APIKeyHeader("X-API-Key", ""))
	if err != nil {
		return nil, err
	}
	var credential struct {
		UserID string `json:"userId"`
	}
	if err := json.Unmarshal([]byte(req.Credentials), &credential); err != nil {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The Cronlytic Connection credential must be JSON.")
	}
	credential.UserID = strings.TrimSpace(credential.UserID)
	if credential.UserID == "" {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The Cronlytic Connection credential needs userId.")
	}

	method := http.MethodGet
	path := "/jobs"
	var body map[string]any
	switch req.ActionID {
	case "cronlytic.list_jobs":
	case "cronlytic.create_job", "cronlytic.update_job":
		body = map[string]any{}
		if req.ActionID == "cronlytic.update_job" {
			jobID, err := cronlyticJobID(req.Input)
			if err != nil {
				return nil, err
			}
			path += "/" + providers.JSEncode(jobID)
			method = http.MethodPut
		} else {
			method = http.MethodPost
		}
		name, err := providers.ProviderInputString(req.Input, "name")
		if err != nil {
			return nil, err
		}
		urlValue, err := providers.ProviderInputString(req.Input, "url")
		if err != nil {
			return nil, err
		}
		cron, err := providers.ProviderInputString(req.Input, "cron_expression")
		if err != nil {
			return nil, err
		}
		requestMethod := "GET"
		if value, ok := req.Input["method"]; ok && value != nil {
			text, ok := value.(string)
			if !ok || !cronlyticOneOf(text, "GET", "POST", "PUT", "DELETE", "PATCH", "HEAD", "OPTIONS") {
				return nil, contract.Errorf(contract.ErrInvalidInput, "method must be a supported HTTP method.")
			}
			requestMethod = text
		}
		headers := map[string]any{}
		if value, ok := req.Input["headers"].(map[string]any); ok {
			headers = value
		}
		messageBody := ""
		if value, ok := req.Input["body"]; ok && value != nil {
			text, ok := value.(string)
			if !ok {
				return nil, contract.Errorf(contract.ErrInvalidInput, "body must be a string.")
			}
			messageBody = text
		}
		body = map[string]any{
			"name": name, "url": urlValue, "method": requestMethod,
			"headers": headers, "body": messageBody, "cron_expression": cron,
		}
	case "cronlytic.get_job", "cronlytic.delete_job", "cronlytic.pause_job", "cronlytic.resume_job", "cronlytic.get_job_logs":
		jobID, err := cronlyticJobID(req.Input)
		if err != nil {
			return nil, err
		}
		path += "/" + providers.JSEncode(jobID)
		switch req.ActionID {
		case "cronlytic.delete_job":
			method = http.MethodDelete
		case "cronlytic.pause_job":
			method, path = http.MethodPost, path+"/pause"
		case "cronlytic.resume_job":
			method, path = http.MethodPost, path+"/resume"
		case "cronlytic.get_job_logs":
			path += "/logs"
		}
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	call := providers.ProviderCall{
		Method: method,
		URL:    strings.TrimRight(e.baseURL, "/") + path,
		Headers: map[string]string{
			"X-API-Key":    secret,
			"X-User-ID":    credential.UserID,
			"Content-Type": "application/json",
		},
	}
	if body != nil {
		call.Body = body
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, call)
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	payload, err := providers.ProviderJSONValue(raw)
	if err != nil {
		return nil, providers.ProviderStatusError(http.StatusBadGateway, "Cronlytic returned non-JSON content")
	}
	if status < 200 || status >= 300 {
		return nil, providers.ProviderStatusError(status, providers.ProviderRedactKey(cronlyticErrorMessage(payload, status), secret))
	}
	if req.ActionID == "cronlytic.list_jobs" {
		jobs, ok := payload.([]any)
		if !ok {
			return nil, providers.ProviderStatusError(http.StatusBadGateway, "Cronlytic returned an invalid job list")
		}
		return map[string]any{"jobs": jobs}, nil
	}
	record, ok := payload.(map[string]any)
	if !ok {
		return nil, providers.ProviderStatusError(http.StatusBadGateway, "Cronlytic response must be an object")
	}
	return record, nil
}

func cronlyticJobID(input map[string]any) (string, error) {
	id, err := providers.ProviderInputString(input, "job_id")
	if err != nil {
		return "", err
	}
	if id == "." || id == ".." {
		return "", contract.Errorf(contract.ErrInvalidInput, "Invalid job_id")
	}
	return id, nil
}

func cronlyticOneOf(value string, allowed ...string) bool {
	for _, candidate := range allowed {
		if value == candidate {
			return true
		}
	}
	return false
}

func cronlyticErrorMessage(payload any, status int) string {
	record, ok := payload.(map[string]any)
	if !ok {
		return fmt.Sprintf("Cronlytic request failed (HTTP %d)", status)
	}
	detail := record["detail"]
	if text, ok := detail.(string); ok && strings.TrimSpace(text) != "" {
		return "Cronlytic: " + strings.TrimSpace(text)
	}
	if items, ok := detail.([]any); ok {
		messages := make([]string, 0, len(items))
		for _, item := range items {
			entry, ok := item.(map[string]any)
			if !ok {
				continue
			}
			if msg, ok := entry["msg"].(string); ok && strings.TrimSpace(msg) != "" {
				messages = append(messages, strings.TrimSpace(msg))
			}
		}
		if len(messages) > 0 {
			return "Cronlytic: " + strings.Join(messages, "; ")
		}
	}
	if entry, ok := detail.(map[string]any); ok {
		if msg, ok := entry["error"].(string); ok && strings.TrimSpace(msg) != "" {
			return "Cronlytic: " + strings.TrimSpace(msg)
		}
	}
	return fmt.Sprintf("Cronlytic request failed (HTTP %d)", status)
}
