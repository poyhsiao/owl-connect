package productivity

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

const (
	assuredPlatformBaseURL   = "https://prod-backend.withassured.com"
	assuredPlatformUserPath  = "/api/v1/users/logged-in-user-details/"
	assuredPlatformTasksPath = "/api/v1/task-management/tasks/"
)

// assuredPlatformExecutor implements the Assured Platform user and task reads.
type assuredPlatformExecutor struct {
	client  *http.Client
	baseURL string
}

func NewAssuredPlatformExecutor() *assuredPlatformExecutor {
	return &assuredPlatformExecutor{client: http.DefaultClient, baseURL: assuredPlatformBaseURL}
}

func (e *assuredPlatformExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Assured Platform", providers.APIKeyHeader("x-api-key", ""))
	if err != nil {
		return nil, err
	}

	switch req.ActionID {
	case "assured_platform.get_current_user":
		payload, err := e.request(ctx, auth, secret, assuredPlatformUserPath, nil)
		if err != nil {
			return nil, err
		}
		user, err := assuredPlatformRecord(payload, "Assured Platform current user")
		if err != nil {
			return nil, err
		}

		return map[string]any{"user": user}, nil
	case "assured_platform.list_tasks":
		query, err := assuredPlatformTaskQuery(req.Input)
		if err != nil {
			return nil, err
		}
		payload, err := e.request(ctx, auth, secret, assuredPlatformTasksPath, query)
		if err != nil {
			return nil, err
		}
		record, err := assuredPlatformRecord(payload, "Assured Platform task list")
		if err != nil {
			return nil, err
		}
		count, ok := assuredPlatformInteger(record["count"])
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Assured Platform task count must be an integer")
		}
		rawTasks, ok := record["results"].([]any)
		if !ok {
			rawTasks = []any{}
		}
		tasks := make([]any, 0, len(rawTasks))
		for _, task := range rawTasks {
			if _, ok := task.(map[string]any); !ok {
				return nil, contract.Errorf(contract.ErrProviderRequest, "Assured Platform tasks must be an array of objects")
			}
			tasks = append(tasks, task)
		}
		next, err := assuredPlatformNullableString(record["next"], "Assured Platform next page")
		if err != nil {
			return nil, err
		}
		previous, err := assuredPlatformNullableString(record["previous"], "Assured Platform previous page")
		if err != nil {
			return nil, err
		}

		return map[string]any{"count": count, "next": next, "previous": previous, "tasks": tasks}, nil
	case "assured_platform.get_task":
		taskID, err := providers.ProviderInputString(req.Input, "taskId")
		if err != nil {
			return nil, err
		}
		payload, err := e.request(ctx, auth, secret, assuredPlatformTasksPath+url.PathEscape(strings.TrimSpace(taskID))+"/", nil)
		if err != nil {
			return nil, err
		}
		task, err := assuredPlatformRecord(payload, "Assured Platform task")
		if err != nil {
			return nil, err
		}

		return map[string]any{"task": task}, nil
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
}

func assuredPlatformTaskQuery(input map[string]any) (url.Values, error) {
	query := url.Values{}
	setString := func(name string, value any) {
		text, ok := value.(string)
		if !ok {
			return
		}
		if trimmed := strings.TrimSpace(text); trimmed != "" {
			query.Set(name, trimmed)
		}
	}
	for _, name := range []string{"limit", "offset"} {
		number, ok, err := providers.ProviderOptionalInt(input, name)
		if err != nil {
			return nil, err
		}
		if ok {
			query.Set(name, strconv.Itoa(number))
		}
	}
	for _, field := range []struct{ input, query string }{
		{"search", "search"},
		{"status", "status"},
		{"taskType", "task_type"},
		{"assigneeId", "assignee"},
		{"clientId", "client"},
		{"facilityId", "facility"},
		{"createdAtAfter", "created_at_after"},
		{"createdAtBefore", "created_at_before"},
		{"dueOnAfter", "due_on_after"},
		{"dueOnBefore", "due_on_before"},
		{"ordering", "ordering"},
	} {
		setString(field.query, input[field.input])
	}

	return query, nil
}

func (e *assuredPlatformExecutor) request(ctx context.Context, auth providers.APIKeyAuth, secret, path string, query url.Values) (any, error) {
	target := strings.TrimRight(e.baseURL, "/") + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  http.MethodGet,
		URL:     target,
		Headers: map[string]string{"accept": "application/json", auth.HeaderName: auth.HeaderValue},
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	ok := status >= 200 && status < 300
	payload, err := assuredPlatformPayload(raw, ok)
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, assuredPlatformStatusError(status, assuredPlatformErrorMessage(payload), secret)
	}

	return payload, nil
}

func assuredPlatformPayload(raw []byte, ok bool) (any, error) {
	text := strings.TrimSpace(string(raw))
	if text == "" {
		return nil, nil
	}
	var payload any
	if err := json.Unmarshal(raw, &payload); err != nil {
		if ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Assured Platform returned invalid JSON")
		}

		return text, nil
	}

	return payload, nil
}

func assuredPlatformStatusError(status int, message, secret string) error {
	if strings.TrimSpace(message) == "" {
		message = "Assured Platform request failed with status " + strconv.Itoa(status)
	}
	message = providers.ProviderRedactKey(message, secret)
	switch {
	case status == http.StatusUnauthorized || status == http.StatusForbidden:
		return providers.ProviderStatusError(status, message)
	case status == http.StatusTooManyRequests:
		return providers.ProviderStatusError(status, message)
	case status >= 400 && status < 500:
		return contract.Errorf(contract.ErrInvalidInput, "%s", message)
	default:
		return providers.ProviderStatusError(status, message)
	}
}

func assuredPlatformErrorMessage(payload any) string {
	if text, ok := payload.(string); ok && strings.TrimSpace(text) != "" {
		return strings.TrimSpace(text)
	}
	record, _ := payload.(map[string]any)
	for _, field := range []string{"detail", "message", "error"} {
		if text, ok := assuredPlatformOptionalString(record[field]); ok {
			return text
		}
	}

	return ""
}

func assuredPlatformRecord(payload any, label string) (map[string]any, error) {
	record, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "%s must be a JSON object", label)
	}

	return record, nil
}

func assuredPlatformNullableString(value any, label string) (any, error) {
	if value == nil {
		return nil, nil
	}
	if text, ok := assuredPlatformOptionalString(value); ok {
		return text, nil
	}

	return nil, contract.Errorf(contract.ErrProviderRequest, "%s must be a string or null", label)
}

func assuredPlatformOptionalString(value any) (string, bool) {
	text, ok := value.(string)
	if !ok {
		return "", false
	}
	trimmed := strings.TrimSpace(text)
	if trimmed == "" {
		return "", false
	}

	return trimmed, true
}

func assuredPlatformInteger(value any) (int, bool) {
	switch typed := value.(type) {
	case float64:
		if typed == float64(int(typed)) {
			return int(typed), true
		}
	case int:
		return typed, true
	}

	return 0, false
}
