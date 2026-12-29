package productivity

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const desktimeAPIBaseURL = "https://desktime.com/api/v2/json"

type desktimeExecutor struct {
	client  *http.Client
	baseURL string
}

func NewDesktimeExecutor() *desktimeExecutor {
	return &desktimeExecutor{client: http.DefaultClient, baseURL: desktimeAPIBaseURL}
}

var desktimeActionNames = map[string]bool{
	"desktime.get_company":    true,
	"desktime.list_employees": true,
	"desktime.get_employee":   true,
	"desktime.list_projects":  true,
	"desktime.create_project": true,
}

func (e *desktimeExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	if !desktimeActionNames[req.ActionID] {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "DeskTime", providers.APIKeyQuery("apiKey"))
	if err != nil {
		return nil, err
	}

	method, path := http.MethodGet, ""
	query := url.Values{auth.QueryName: {auth.QueryValue}}
	switch req.ActionID {
	case "desktime.get_company":
		path = "/company"
	case "desktime.list_employees":
		path = "/employees"
		for _, key := range []string{"date", "period"} {
			if value := providers.ProviderOptionalString(req.Input, key); value != "" {
				query.Set(key, value)
			}
		}
	case "desktime.get_employee":
		path = "/employee"
		id, ok, err := providers.ProviderOptionalInt(req.Input, "employeeId")
		if err != nil {
			return nil, err
		}
		if ok {
			query.Set("id", strconv.Itoa(id))
		}
		if date := providers.ProviderOptionalString(req.Input, "date"); date != "" {
			query.Set("date", date)
		}
	case "desktime.list_projects":
		path = "/projects"
	case "desktime.create_project":
		project, err := providers.ProviderInputString(req.Input, "project")
		if err != nil {
			return nil, err
		}
		method, path = http.MethodPost, "/create-project"
		query.Set("project", project)
		if task := providers.ProviderOptionalString(req.Input, "task"); task != "" {
			query.Set("task", task)
		}
	}

	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: method, URL: e.baseURL + path + "?" + query.Encode(),
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	payload, err := providers.ProviderJSONObject(raw, "DeskTime")
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	if status < 200 || status >= 300 {
		message := desktimeErrorMessage(payload)
		if message == "" {
			message = strings.TrimSpace(string(raw))
		}
		return nil, providers.ProviderRedactError(providers.ProviderStatusError(status, message), secret)
	}

	switch req.ActionID {
	case "desktime.list_projects":
		items, ok := payload["projects"].([]any)
		if !ok {
			return nil, providers.ProviderRedactError(
				providers.ProviderStatusError(http.StatusBadGateway, "DeskTime returned an invalid projects payload."), secret)
		}
		projects := make([]any, 0, len(items))
		for _, item := range items {
			projects = append(projects, desktimeNormalizeProject(item))
		}
		return map[string]any{"data": payload, "projects": projects}, nil
	case "desktime.create_project":
		projectpayload := desktimeObject(payload["project"])
		if len(projectpayload) == 0 {
			projectpayload = payload
		}
		return map[string]any{"data": payload, "project": desktimeNormalizeProject(projectpayload)}, nil
	default:
		return map[string]any{"data": payload}, nil
	}
}

func desktimeNormalizeProject(value any) map[string]any {
	record := desktimeObject(value)
	tasks := make([]any, 0)
	if items, ok := record["tasks"].([]any); ok {
		for _, item := range items {
			task := desktimeObject(item)
			tasks = append(tasks, map[string]any{"id": desktimeInt(task["id"]), "name": desktimeString(task["name"]), "raw": task})
		}
	}
	created := record["created"]
	if created == nil {
		created = record["created_at"]
	}
	if created == nil {
		created = record["createdAt"]
	}

	return map[string]any{
		"id": desktimeInt(record["id"]), "name": desktimeString(record["name"]),
		"createdAt": desktimeString(created), "tasks": tasks, "raw": record,
	}
}

func desktimeObject(value any) map[string]any {
	record, _ := value.(map[string]any)
	return record
}

func desktimeString(value any) any {
	if text, ok := value.(string); ok {
		return text
	}
	return nil
}

func desktimeInt(value any) any {
	switch typed := value.(type) {
	case float64:
		if typed == float64(int64(typed)) {
			return int64(typed)
		}
		return nil
	case int:
		return typed
	case string:
		parsed, err := strconv.Atoi(strings.TrimSpace(typed))
		if err == nil {
			return parsed
		}
	}
	return nil
}

func desktimeErrorMessage(payload map[string]any) string {
	for _, key := range []string{"error", "message", "msg"} {
		switch value := payload[key].(type) {
		case string:
			if strings.TrimSpace(value) != "" {
				return strings.TrimSpace(value)
			}
		case map[string]any:
			if message, ok := value["message"].(string); ok && message != "" {
				return message
			}
		}
	}

	return ""
}
