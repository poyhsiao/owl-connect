package devtools

import (
	"context"
	"net/http"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const cronlyDefaultBaseURL = "https://cronly.app/api"

type cronlyExecutor struct {
	client  *http.Client
	baseURL string
}

func NewCronlyExecutor() *cronlyExecutor {
	return &cronlyExecutor{client: http.DefaultClient, baseURL: cronlyDefaultBaseURL}
}

func (e *cronlyExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	var method string
	var path string
	body := map[string]any{}
	switch req.ActionID {
	case "cronly.list_projects":
		method, path = http.MethodGet, "/projects"
	case "cronly.list_monitors":
		method, path = http.MethodGet, "/monitors"
	case "cronly.create_project":
		name, err := providers.ProviderInputString(req.Input, "name")
		if err != nil {
			return nil, err
		}
		method, path, body = http.MethodPost, "/projects", map[string]any{"name": name}
	case "cronly.create_monitor":
		name, err := providers.ProviderInputString(req.Input, "name")
		if err != nil {
			return nil, err
		}
		timezone, err := providers.ProviderInputString(req.Input, "timezone")
		if err != nil {
			return nil, err
		}
		schedule, err := providers.ProviderInputString(req.Input, "schedule")
		if err != nil {
			return nil, err
		}
		duration, ok, err := providers.ProviderOptionalInt(req.Input, "duration")
		if err != nil || !ok {
			return nil, contract.Errorf(contract.ErrInvalidInput, "duration must be an integer.")
		}
		body = map[string]any{"name": name, "timezone": timezone, "schedule": schedule, "duration": duration}
		if projectID, ok, err := providers.ProviderOptionalInt(req.Input, "project_id"); err != nil {
			return nil, err
		} else if ok {
			body["project_id"] = projectID
		}
		method, path = http.MethodPost, "/monitors"
	case "cronly.get_project", "cronly.delete_project", "cronly.get_monitor", "cronly.delete_monitor":
		id, ok, err := providers.ProviderOptionalInt(req.Input, "id")
		if err != nil || !ok {
			return nil, contract.Errorf(contract.ErrInvalidInput, "id must be an integer.")
		}
		resource := "projects"
		if strings.HasSuffix(req.ActionID, "monitor") {
			resource = "monitors"
		}
		path = "/" + resource + "/" + strconv.Itoa(id)
		if strings.HasPrefix(req.ActionID, "cronly.delete_") {
			method = http.MethodDelete
		} else {
			method = http.MethodGet
		}
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Cronly", providers.APIKeyHeader("Authorization", "Bearer "))
	if err != nil {
		return nil, err
	}
	call := providers.ProviderCall{
		Method:  method,
		URL:     strings.TrimRight(e.baseURL, "/") + path,
		Headers: map[string]string{auth.HeaderName: auth.HeaderValue},
	}
	if len(body) > 0 {
		call.Body = body
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, call)
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	payload, err := providers.ProviderJSONValue(raw)
	if err != nil {
		return nil, providers.ProviderStatusError(http.StatusBadGateway, "Cronly returned invalid JSON")
	}
	if status < 200 || status >= 300 {
		return nil, providers.ProviderStatusError(status, providers.ProviderRedactKey(cronlyErrorMessage(payload), secret))
	}
	if record, ok := payload.(map[string]any); ok && record["status"] == "error" {
		return nil, providers.ProviderStatusError(http.StatusBadGateway, providers.ProviderRedactKey(cronlyErrorMessage(record), secret))
	}

	switch req.ActionID {
	case "cronly.list_projects", "cronly.list_monitors":
		items, ok := payload.([]any)
		if !ok {
			return nil, providers.ProviderStatusError(http.StatusBadGateway, "Cronly response is not an object array")
		}
		field := "projects"
		if req.ActionID == "cronly.list_monitors" {
			field = "monitors"
			for i, item := range items {
				record, ok := item.(map[string]any)
				if !ok {
					return nil, providers.ProviderStatusError(http.StatusBadGateway, "Cronly monitor response is not an object")
				}
				if duration, ok := cronlyIntegerValue(record["duration"]); ok {
					record["duration"] = duration
				}
				items[i] = record
			}
		}
		return map[string]any{field: items}, nil
	case "cronly.get_monitor", "cronly.create_monitor":
		record, ok := payload.(map[string]any)
		if !ok {
			return nil, providers.ProviderStatusError(http.StatusBadGateway, "Cronly monitor response is not an object")
		}
		if duration, ok := cronlyIntegerValue(record["duration"]); ok {
			record["duration"] = duration
		}
		return map[string]any{"monitor": record}, nil
	case "cronly.get_project", "cronly.create_project":
		record, ok := payload.(map[string]any)
		if !ok {
			return nil, providers.ProviderStatusError(http.StatusBadGateway, "Cronly project response is not an object")
		}
		return map[string]any{"project": record}, nil
	default:
		id, _, _ := providers.ProviderOptionalInt(req.Input, "id")
		return map[string]any{"deleted": true, "id": float64(id)}, nil
	}
}

func cronlyIntegerValue(value any) (float64, bool) {
	switch typed := value.(type) {
	case float64:
		if typed == float64(int(typed)) {
			return typed, true
		}
	case string:
		if parsed, err := strconv.ParseFloat(strings.TrimSpace(typed), 64); err == nil && parsed == float64(int(parsed)) {
			return parsed, true
		}
	}
	return 0, false
}

func cronlyErrorMessage(payload any) string {
	record, ok := payload.(map[string]any)
	if !ok {
		return ""
	}
	for _, key := range []string{"reason", "error", "message"} {
		if text, ok := record[key].(string); ok && strings.TrimSpace(text) != "" {
			return strings.TrimSpace(text)
		}
	}
	return ""
}
