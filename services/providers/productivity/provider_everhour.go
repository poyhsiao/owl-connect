package productivity

import (
	"context"
	"net/http"
	"net/url"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const everhourBaseURL = "https://api.everhour.com"

type everhourExecutor struct {
	client  *http.Client
	baseURL string
}

func NewEverhourExecutor() *everhourExecutor {
	return &everhourExecutor{client: http.DefaultClient, baseURL: everhourBaseURL}
}

var everhourActions = map[string]bool{
	"everhour.get_current_user":   true,
	"everhour.list_users":         true,
	"everhour.list_projects":      true,
	"everhour.get_project":        true,
	"everhour.list_project_tasks": true,
	"everhour.get_task":           true,
	"everhour.search_tasks":       true,
	"everhour.list_time_records":  true,
	"everhour.create_time_record": true,
	"everhour.start_timer":        true,
	"everhour.get_current_timer":  true,
	"everhour.stop_timer":         true,
}

func (e *everhourExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	if !everhourActions[req.ActionID] {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Everhour", providers.APIKeyHeader("X-Api-Key", ""))
	if err != nil {
		return nil, err
	}

	method := http.MethodGet
	query := url.Values{}
	var body any
	path := ""
	action := strings.TrimPrefix(req.ActionID, "everhour.")
	switch action {
	case "get_current_user":
		path = "/users/me"
	case "list_users":
		path = "/team/users"
	case "list_projects":
		path = "/projects"
		everhourOptionalQuery(query, req.Input, []string{"query", "limit", "platform"})
	case "get_project":
		id, err := providers.ProviderInputString(req.Input, "projectId")
		if err != nil {
			return nil, err
		}
		path = "/projects/" + providers.JSEncode(id)
	case "list_project_tasks":
		id, err := providers.ProviderInputString(req.Input, "projectId")
		if err != nil {
			return nil, err
		}
		path = "/projects/" + providers.JSEncode(id) + "/tasks"
		everhourOptionalQuery(query, req.Input, []string{"page", "limit", "query"})
		if value, ok := req.Input["excludeClosed"].(bool); ok {
			query.Set("exclude-closed", strings.ToLower(strings.TrimSpace(providers.ProviderStringValue(value))))
		}
	case "get_task":
		id, err := providers.ProviderInputString(req.Input, "taskId")
		if err != nil {
			return nil, err
		}
		path = "/tasks/" + providers.JSEncode(id)
	case "search_tasks":
		search, err := providers.ProviderInputString(req.Input, "query")
		if err != nil {
			return nil, err
		}
		path = "/tasks/search"
		query.Set("query", search)
		everhourOptionalQuery(query, req.Input, []string{"limit"})
		if value, ok := req.Input["searchInClosed"].(bool); ok {
			query.Set("searchInClosed", strings.ToLower(strings.TrimSpace(providers.ProviderStringValue(value))))
		}
	case "list_time_records":
		from, to := providers.ProviderOptionalString(req.Input, "from"), providers.ProviderOptionalString(req.Input, "to")
		if from != "" && to != "" && from > to {
			return nil, contract.Errorf(contract.ErrInvalidInput, "from must be on or before to.")
		}
		path = "/team/time"
		everhourOptionalQuery(query, req.Input, []string{"from", "to", "page", "limit"})
	case "create_time_record":
		timeValue, ok := providers.ProviderInteger(req.Input["time"])
		if !ok || timeValue <= 0 {
			return nil, contract.Errorf(contract.ErrInvalidInput, "time must be a positive integer.")
		}
		date, err := providers.ProviderInputString(req.Input, "date")
		if err != nil {
			return nil, err
		}
		body = everhourCompact(map[string]any{
			"time": timeValue, "date": date, "task": req.Input["taskId"],
			"user": req.Input["userId"], "comment": req.Input["comment"],
		})
		method, path = http.MethodPost, "/time"
	case "start_timer":
		taskID, err := providers.ProviderInputString(req.Input, "taskId")
		if err != nil {
			return nil, err
		}
		body = everhourCompact(map[string]any{
			"task": taskID, "userDate": req.Input["userDate"], "comment": req.Input["comment"],
		})
		method, path = http.MethodPost, "/timers"
	case "get_current_timer":
		path = "/timers/current"
	case "stop_timer":
		method, path = http.MethodDelete, "/timers/current"
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	target := strings.TrimRight(e.baseURL, "/") + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: method, URL: target, Body: body,
		Headers: map[string]string{auth.HeaderName: auth.HeaderValue},
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	if status < 200 || status >= 300 {
		return nil, providers.ProviderRedactError(providers.ProviderStatusError(status, everhourErrorMessage(raw)), secret)
	}
	value, err := providers.ProviderJSONValue(raw)
	if err != nil {
		return nil, providers.ProviderRedactError(contract.Errorf(contract.ErrProviderRequest, "Everhour returned invalid JSON."), secret)
	}
	object, _ := value.(map[string]any)
	if strings.HasSuffix(action, "timer") {
		return map[string]any{"timer": object}, nil
	}
	switch action {
	case "list_projects", "get_task", "search_tasks":
		return map[string]any{action[strings.Index(action, "_")+1:]: value}, nil
	case "list_project_tasks":
		return map[string]any{"tasks": value}, nil
	case "list_time_records":
		return map[string]any{"timeRecords": value}, nil
	case "create_time_record":
		return map[string]any{"timeRecord": object}, nil
	default:
		return map[string]any{action[strings.Index(action, "_")+1:]: value}, nil
	}
}

func everhourOptionalQuery(query url.Values, input map[string]any, fields []string) {
	for _, field := range fields {
		if value := providers.ProviderStringValue(input[field]); value != "" {
			query.Set(field, value)
		}
	}
}

func everhourCompact(input map[string]any) map[string]any {
	out := make(map[string]any, len(input))
	for key, value := range input {
		if value != nil {
			out[key] = value
		}
	}
	return out
}

func everhourErrorMessage(raw []byte) string {
	object, err := providers.ProviderJSONObject(raw, "")
	if err != nil {
		return ""
	}
	for _, key := range []string{"message", "error", "errorMessage"} {
		if message := providers.ProviderOptionalString(object, key); message != "" {
			return message
		}
	}
	return ""
}
