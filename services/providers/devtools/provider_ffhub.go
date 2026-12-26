package devtools

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const ffhubDefaultBaseURL = "https://api.ffhub.io/v1"

type ffhubExecutor struct {
	client  *http.Client
	baseURL string
}

func NewFfhubExecutor() *ffhubExecutor {
	return &ffhubExecutor{client: http.DefaultClient, baseURL: ffhubDefaultBaseURL}
}

func (e *ffhubExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "FFHub", providers.APIKeyHeader("Authorization", "Bearer "))
	if err != nil {
		return nil, err
	}

	method := http.MethodGet
	path := ""
	query := url.Values{}
	var body map[string]any

	switch req.ActionID {
	case "ffhub.create_ffmpeg_task":
		command, err := providers.ProviderInputString(req.Input, "command")
		if err != nil {
			return nil, err
		}
		method, path = http.MethodPost, "/tasks"
		body = map[string]any{"command": command}
		if webhook := providers.ProviderOptionalString(req.Input, "webhook"); webhook != "" {
			body["webhook"] = webhook
		}
		if value, ok := req.Input["withMetadata"]; ok && value != nil {
			flag, isBool := value.(bool)
			if !isBool {
				return nil, contract.Errorf(contract.ErrInvalidInput, "withMetadata must be a boolean.")
			}
			body["with_metadata"] = flag
		}
	case "ffhub.get_ffmpeg_task":
		id, err := providers.ProviderInputString(req.Input, "taskId")
		if err != nil {
			return nil, err
		}
		path = "/tasks/" + providers.JSEncode(id)
	case "ffhub.list_ffmpeg_tasks":
		path = "/tasks"
		for key, field := range map[string]string{"userId": "user_id", "status": "status"} {
			if value := providers.ProviderOptionalString(req.Input, key); value != "" {
				query.Set(field, value)
			}
		}
		for _, key := range []string{"limit", "offset"} {
			if value, ok, err := providers.ProviderOptionalInt(req.Input, key); err != nil {
				return nil, err
			} else if ok {
				query.Set(key, strconv.Itoa(value))
			}
		}
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	target := strings.TrimRight(e.baseURL, "/") + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	call := providers.ProviderCall{
		Method:  method,
		URL:     target,
		Headers: map[string]string{"Authorization": auth.HeaderValue},
	}
	if body != nil {
		call.Body = body
	}

	raw, status, err := providers.DoProviderCall(ctx, e.client, call)
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	value, err := providers.ProviderJSONValue(raw)
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	if status < 200 || status >= 300 {
		return nil, providers.ProviderStatusError(status, providers.ProviderRedactKey(ffhubErrorMessage(value), secret))
	}
	record, ok := value.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "FFHub returned a non-object JSON response.")
	}

	switch req.ActionID {
	case "ffhub.create_ffmpeg_task":
		taskID, ok := record["task_id"].(string)
		if !ok || taskID == "" {
			return nil, contract.Errorf(contract.ErrProviderRequest, "FFHub response is missing task_id.")
		}
		return map[string]any{"taskId": taskID}, nil
	case "ffhub.get_ffmpeg_task":
		return map[string]any{"task": ffhubNormalizeTask(record)}, nil
	default:
		tasks, ok := record["tasks"].([]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "FFHub response tasks is invalid.")
		}
		normalized := make([]any, 0, len(tasks))
		for _, item := range tasks {
			task, ok := item.(map[string]any)
			if !ok {
				return nil, contract.Errorf(contract.ErrProviderRequest, "FFHub response contains an invalid task.")
			}
			normalized = append(normalized, ffhubNormalizeTask(task))
		}
		total, ok := providers.ProviderInteger(record["total"])
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "FFHub response total is missing.")
		}
		return map[string]any{"tasks": normalized, "total": total}, nil
	}
}

func ffhubNormalizeTask(task map[string]any) map[string]any {
	out := map[string]any{
		"taskId":       ffhubString(task["task_id"]),
		"userId":       ffhubNullableString(task["user_id"]),
		"status":       ffhubString(task["status"]),
		"progress":     ffhubNullableInt(task["progress"]),
		"error":        ffhubNullableString(task["error"]),
		"elapsed":      ffhubNullableString(task["elapsed"]),
		"totalElapsed": ffhubNullableString(task["total_elapsed"]),
		"createdAt":    ffhubNullableString(task["created_at"]),
		"finishedAt":   ffhubNullableString(task["finished_at"]),
		"outputs":      ffhubNormalizeOutputs(task["outputs"]),
	}

	return out
}

func ffhubNormalizeOutputs(value any) []any {
	if value == nil {
		return []any{}
	}
	items, ok := value.([]any)
	if !ok {
		return []any{}
	}
	out := make([]any, 0, len(items))
	for _, item := range items {
		file, ok := item.(map[string]any)
		if !ok {
			continue
		}
		out = append(out, map[string]any{
			"filename": ffhubString(file["filename"]),
			"url":      ffhubString(file["url"]),
			"size":     ffhubNullableInt(file["size"]),
			"metadata": ffhubNullableObject(file["metadata"]),
		})
	}

	return out
}

func ffhubString(value any) string {
	if text, ok := value.(string); ok {
		return text
	}

	return ""
}

func ffhubNullableString(value any) any {
	if value == nil {
		return nil
	}
	if text, ok := value.(string); ok {
		return text
	}

	return nil
}

func ffhubNullableInt(value any) any {
	if value == nil {
		return nil
	}
	if number, ok := providers.ProviderInteger(value); ok {
		return number
	}

	return nil
}

func ffhubNullableObject(value any) any {
	if value == nil {
		return nil
	}
	if record, ok := value.(map[string]any); ok {
		return record
	}

	return nil
}

func ffhubErrorMessage(value any) string {
	record, ok := value.(map[string]any)
	if !ok {
		return ""
	}
	for _, key := range []string{"message", "error"} {
		if message, ok := record[key].(string); ok && message != "" {
			return message
		}
	}

	return ""
}
