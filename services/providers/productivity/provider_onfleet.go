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

const onfleetDefaultBaseURL = "https://onfleet.com/api/v2"

type onfleetExecutor struct {
	client  *http.Client
	baseURL string
}

func NewOnfleetExecutor() *onfleetExecutor {
	return &onfleetExecutor{client: http.DefaultClient}
}

func (e *onfleetExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Onfleet", providers.APIKeyBasic(":"))
	if err != nil {
		return nil, err
	}
	baseURL := e.baseURL
	if baseURL == "" {
		baseURL = onfleetDefaultBaseURL
	}
	input := req.Input
	method := http.MethodGet
	path := ""
	query := url.Values{}
	var body any
	switch req.ActionID {
	case "onfleet.create_task":
		if err := onfleetValidateCreate(input); err != nil {
			return nil, err
		}
		method, path, body = http.MethodPost, "/tasks", onfleetCompact(input)
	case "onfleet.list_tasks":
		path = "/tasks/all"
		if _, ok, err := providers.ProviderOptionalInt(input, "from"); err != nil || !ok {
			return nil, contract.Errorf(contract.ErrInvalidInput, "from is required.")
		}
		for _, key := range []string{"from", "to", "lastId", "worker", "completeBeforeBefore", "completeAfterAfter"} {
			text := onfleetString(input[key])
			if text != "" {
				query.Set(key, text)
			}
		}
		for _, key := range []string{"state", "dependencies", "containers"} {
			if text := onfleetJoinArray(input[key]); text != "" {
				query.Set(key, text)
			}
		}
	case "onfleet.get_task", "onfleet.update_task", "onfleet.clone_task", "onfleet.complete_task", "onfleet.delete_task":
		taskID, err := providers.ProviderInputString(input, "taskId")
		if err != nil {
			return nil, err
		}
		path = "/tasks/" + providers.JSEncode(taskID)
		switch req.ActionID {
		case "onfleet.update_task":
			method = http.MethodPut
			body = onfleetCompactWithout(input, "taskId")
		case "onfleet.clone_task":
			method = http.MethodPost
			path += "/clone"
			if options, ok := input["options"]; ok && options != nil {
				body = map[string]any{"options": options}
			}
		case "onfleet.complete_task":
			method = http.MethodPost
			path += "/complete"
			details, ok := input["completionDetails"].(map[string]any)
			if !ok || len(details) == 0 {
				return nil, contract.Errorf(contract.ErrInvalidInput, "completionDetails must be an object.")
			}
			body = map[string]any{"completionDetails": details}
		case "onfleet.delete_task":
			method = http.MethodDelete
		}
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	target := strings.TrimRight(baseURL, "/") + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  method,
		URL:     target,
		Body:    body,
		Headers: map[string]string{"Authorization": auth.HeaderValue},
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	value, err := providers.ProviderJSONValue(raw)
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	if status < http.StatusOK || status >= http.StatusMultipleChoices {
		object, _ := value.(map[string]any)
		message := onfleetErrorMessage(object)
		if message == "" {
			message = "Onfleet request failed."
		}
		return nil, providers.ProviderRedactError(providers.ProviderStatusError(status, message), secret)
	}
	if req.ActionID == "onfleet.complete_task" || req.ActionID == "onfleet.delete_task" {
		return map[string]any{"success": true}, nil
	}
	object, ok := value.(map[string]any)
	if !ok {
		return nil, providers.ProviderRedactError(contract.Errorf(contract.ErrProviderRequest, "Onfleet response must be an object."), secret)
	}
	if req.ActionID == "onfleet.list_tasks" {
		tasks, ok := object["tasks"].([]any)
		if !ok {
			return nil, providers.ProviderRedactError(contract.Errorf(contract.ErrProviderRequest, "Onfleet list_tasks response missing tasks."), secret)
		}
		result := map[string]any{"tasks": tasks}
		if lastID := providers.ProviderOptionalString(object, "lastId"); lastID != "" {
			result["lastId"] = lastID
		}
		return result, nil
	}
	return object, nil
}

func onfleetValidateCreate(input map[string]any) error {
	if _, ok := input["destination"].(map[string]any); !ok {
		if _, err := providers.ProviderInputString(input, "destination"); err != nil {
			return contract.Errorf(contract.ErrInvalidInput, "destination must be a non-empty string or object.")
		}
	}
	if recipients, ok := input["recipients"].([]any); !ok || len(recipients) == 0 {
		return contract.Errorf(contract.ErrInvalidInput, "recipients must be a non-empty array.")
	}
	if priority, ok, err := providers.ProviderOptionalInt(input, "priority"); err != nil || ok && (priority < 0 || priority > 499) {
		return contract.Errorf(contract.ErrInvalidInput, "priority must be between 0 and 499.")
	}
	return nil
}

func onfleetCompact(input map[string]any) map[string]any {
	body := make(map[string]any, len(input))
	for key, value := range input {
		if value != nil {
			body[key] = value
		}
	}
	return body
}

func onfleetCompactWithout(input map[string]any, exclude string) map[string]any {
	body := onfleetCompact(input)
	delete(body, exclude)
	return body
}

func onfleetString(value any) string {
	switch typed := value.(type) {
	case string:
		return strings.TrimSpace(typed)
	case int:
		return strconv.Itoa(typed)
	default:
		return providers.ProviderStringValue(value)
	}
}

func onfleetJoinArray(value any) string {
	items, ok := value.([]any)
	if !ok {
		return ""
	}
	parts := make([]string, 0, len(items))
	for _, item := range items {
		if text := onfleetString(item); text != "" {
			parts = append(parts, text)
		}
	}
	return strings.Join(parts, ",")
}

func onfleetErrorMessage(object map[string]any) string {
	if text := providers.ProviderOptionalString(object, "message"); text != "" {
		return text
	}
	if nested, ok := object["message"].(map[string]any); ok {
		if text := providers.ProviderOptionalString(nested, "message"); text != "" {
			return text
		}
	}
	return providers.ProviderOptionalString(object, "error")
}
