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

const dartAPIBaseURL = "https://app.dartai.com/api/v0/public"

var dartListTaskQueryKeys = []string{
	"title", "ids", "dartboard", "dartboard_id", "status", "status_id", "assignee", "assignee_id",
	"reviewer", "reviewer_id", "tag", "tag_id", "priority", "type", "type_id", "parent_id",
	"is_completed", "in_trash", "start_at_after", "start_at_before", "due_at_after", "due_at_before",
	"created_at_after", "created_at_before", "updated_at_after", "updated_at_before", "no_defaults",
	"o", "limit", "offset",
}

type dartExecutor struct {
	client  *http.Client
	baseURL string
}

func NewDartExecutor() *dartExecutor {
	return &dartExecutor{client: http.DefaultClient, baseURL: dartAPIBaseURL}
}

var dartActionNames = map[string]bool{
	"dart.get_config":  true,
	"dart.list_tasks":  true,
	"dart.get_task":    true,
	"dart.create_task": true,
	"dart.update_task": true,
	"dart.delete_task": true,
}

func (e *dartExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	if !dartActionNames[req.ActionID] {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Dart", providers.APIKeyHeader("Authorization", "Bearer "))
	if err != nil {
		return nil, err
	}

	var method, path string
	var query url.Values
	var body any
	switch req.ActionID {
	case "dart.get_config":
		method, path = http.MethodGet, "/config"
	case "dart.list_tasks":
		method, path = http.MethodGet, "/tasks/list"
		query = dartListQuery(req.Input)
	case "dart.get_task", "dart.delete_task":
		id, err := providers.ProviderInputString(req.Input, "id")
		if err != nil {
			return nil, err
		}
		method, path = http.MethodGet, "/tasks/"+providers.JSEncode(id)
		if req.ActionID == "dart.delete_task" {
			method = http.MethodDelete
		}
	case "dart.create_task":
		item, ok := req.Input["item"].(map[string]any)
		if !ok || len(item) == 0 {
			return nil, contract.Errorf(contract.ErrInvalidInput, "item must be a non-empty object.")
		}
		method, path, body = http.MethodPost, "/tasks", req.Input
	case "dart.update_task":
		item, ok := req.Input["item"].(map[string]any)
		if !ok || len(item) == 0 {
			return nil, contract.Errorf(contract.ErrInvalidInput, "item must be a non-empty object.")
		}
		id, _ := item["id"].(string)
		if strings.TrimSpace(id) == "" {
			return nil, contract.Errorf(contract.ErrInvalidInput, "item.id must be a non-empty string.")
		}
		method, path, body = http.MethodPut, "/tasks/"+providers.JSEncode(id), req.Input
	}

	headers := map[string]string{auth.HeaderName: auth.HeaderValue}
	if body != nil {
		headers["content-type"] = "application/json"
	}
	call := providers.ProviderCall{
		Method:  method,
		URL:     e.baseURL + path,
		Headers: headers,
		Body:    body,
	}
	if len(query) > 0 {
		call.URL += "?" + query.Encode()
	}

	raw, status, err := providers.DoProviderCall(ctx, e.client, call)
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	if status < 200 || status >= 300 {
		return nil, providers.ProviderRedactError(
			providers.ProviderStatusError(status, providers.ProviderRedactKey(strings.TrimSpace(string(raw)), secret)),
			secret,
		)
	}
	payload, err := providers.ProviderJSONValue(raw)
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}

	return payload, nil
}

func dartListQuery(input map[string]any) url.Values {
	query := url.Values{}
	for _, key := range dartListTaskQueryKeys {
		value, ok := input[key]
		if !ok || value == nil {
			continue
		}
		switch typed := value.(type) {
		case []any:
			parts := make([]string, 0, len(typed))
			for _, item := range typed {
				parts = append(parts, dartScalar(item))
			}
			query.Set(key, strings.Join(parts, ","))
		case string, bool, float64, int:
			query.Set(key, dartScalar(typed))
		}
	}

	return query
}

func dartScalar(value any) string {
	switch typed := value.(type) {
	case string:
		return typed
	case bool:
		return strconv.FormatBool(typed)
	case float64:
		return strconv.FormatFloat(typed, 'f', -1, 64)
	case int:
		return strconv.Itoa(typed)
	default:
		return ""
	}
}
