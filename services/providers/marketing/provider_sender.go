package marketing

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const senderAPIBaseURL = "https://api.sender.net/v2"

type senderRoute struct {
	method      string
	path        string
	pathKey     string
	queryKeys   []string
	bodyKeys    []string
	listKey     string
	objectKey   string
	mutationKey string
	generic     bool
}

var senderRoutes = map[string]senderRoute{
	"sender.list_subscribers":              {path: "/subscribers", queryKeys: []string{"page", "limit"}, listKey: "subscribers"},
	"sender.get_subscriber":                {path: "/subscribers/{id}", pathKey: "identifier", objectKey: "subscriber"},
	"sender.create_subscriber":             {method: http.MethodPost, path: "/subscribers", bodyKeys: []string{"email", "firstname", "lastname", "groups", "fields", "phone", "trigger_automation"}, mutationKey: "subscriber"},
	"sender.update_subscriber":             {method: http.MethodPatch, path: "/subscribers/{id}", pathKey: "identifier", bodyKeys: []string{"firstname", "lastname", "groups", "fields", "phone", "trigger_automation", "subscriber_status", "sms_status", "transactional_email_status"}, mutationKey: "subscriber"},
	"sender.add_subscribers_to_group":      {method: http.MethodPost, path: "/subscribers/groups/{id}", pathKey: "groupId", bodyKeys: []string{"subscribers", "conditions", "trigger_automation"}, generic: true},
	"sender.remove_subscribers_from_group": {method: http.MethodDelete, path: "/subscribers/groups/{id}", pathKey: "groupId", bodyKeys: []string{"subscribers", "conditions"}, generic: true},
	"sender.list_groups":                   {path: "/groups", queryKeys: []string{"page", "limit"}, listKey: "groups"},
	"sender.get_group":                     {path: "/groups/{id}", pathKey: "id", objectKey: "group"},
	"sender.list_fields":                   {path: "/fields", queryKeys: []string{"page", "limit"}, listKey: "fields"},
	"sender.create_field":                  {method: http.MethodPost, path: "/fields", bodyKeys: []string{"title", "type"}, mutationKey: "field"},
	"sender.list_campaigns":                {path: "/campaigns", queryKeys: []string{"page", "limit", "status"}, listKey: "campaigns"},
	"sender.get_campaign":                  {path: "/campaigns/{id}", pathKey: "id", objectKey: "campaign"},
	"sender.list_workflows":                {path: "/workflows", queryKeys: []string{"page", "limit", "status", "title"}, listKey: "workflows"},
	"sender.get_workflow":                  {path: "/workflows/{id}", pathKey: "id", objectKey: "workflow"},
}

type senderExecutor struct {
	client  *http.Client
	baseURL string
}

func NewSenderExecutor() *senderExecutor {
	return &senderExecutor{client: http.DefaultClient, baseURL: senderAPIBaseURL}
}

func (e *senderExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	route, ok := senderRoutes[req.ActionID]
	if !ok {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	secret, err := providers.ProviderAPIKey(req.Credentials, "Sender", true)
	if err != nil {
		return nil, err
	}
	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	path := route.path
	if route.pathKey != "" {
		id, err := providers.ProviderInputString(input, route.pathKey)
		if err != nil {
			return nil, err
		}
		path = strings.ReplaceAll(path, "{id}", providers.JSEncode(id))
	}
	query := url.Values{}
	for _, key := range route.queryKeys {
		if value, ok := input[key]; ok && value != nil {
			query.Set(key, providers.ProviderStringValue(value))
		}
	}
	target := strings.TrimRight(e.baseURL, "/") + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	headers := map[string]string{"Authorization": "Bearer " + secret, "accept": "application/json"}
	method := route.method
	if method == "" {
		method = http.MethodGet
	}
	var body any
	if len(route.bodyKeys) > 0 {
		payload := map[string]any{}
		for _, key := range route.bodyKeys {
			if value, ok := input[key]; ok && value != nil {
				payload[key] = value
			}
		}
		if len(payload) > 0 {
			body = payload
			headers["content-type"] = "application/json"
		}
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: method, URL: target, Headers: headers, Body: body,
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	payload, parseErr := providers.ProviderJSONValue(raw)
	if status < 200 || status >= 300 {
		message := senderErrorMessage(payload)
		if message == "" {
			message = "Sender request failed."
		}
		return nil, providers.ProviderRedactError(senderStatusError(status, message), secret)
	}
	if parseErr != nil {
		return nil, providers.ProviderRedactError(contract.Errorf(contract.ErrProviderRequest, "Sender returned invalid JSON."), secret)
	}
	record, ok := payload.(map[string]any)
	if !ok {
		return nil, providers.ProviderRedactError(providers.ProviderStatusError(http.StatusBadGateway, "Sender response is invalid."), secret)
	}
	if record["success"] == false {
		message := senderErrorMessage(payload)
		if message == "" {
			message = "Sender rejected the request."
		}
		return nil, providers.ProviderRedactError(contract.Errorf(contract.ErrInvalidInput, "%s", message), secret)
	}
	return senderTransform(route, record), nil
}

func senderTransform(route senderRoute, record map[string]any) any {
	if route.listKey != "" {
		items := senderObjectArray(record["data"])
		out := map[string]any{route.listKey: items}
		if links, ok := record["links"].(map[string]any); ok {
			out["links"] = links
		}
		if meta, ok := record["meta"].(map[string]any); ok {
			out["meta"] = meta
		}
		if more, ok := record["has_more_resources"].(bool); ok {
			out["hasMoreResources"] = more
		} else if more, ok := record["has_more_not_deleted_subscribers"].(bool); ok {
			out["hasMoreResources"] = more
		}
		return out
	}
	if route.objectKey != "" {
		data, _ := record["data"].(map[string]any)
		if data == nil {
			data = map[string]any{}
		}
		return map[string]any{route.objectKey: data}
	}
	out := map[string]any{"success": true}
	if message, ok := record["message"]; ok {
		out["message"] = message
	}
	if route.mutationKey != "" {
		if data, ok := record["data"].(map[string]any); ok {
			out[route.mutationKey] = data
		}
	}
	return out
}

func senderObjectArray(value any) []any {
	if items, ok := value.([]any); ok {
		return items
	}
	if value == nil {
		return []any{}
	}
	if object, ok := value.(map[string]any); ok {
		return []any{object}
	}
	return []any{}
}

func senderErrorMessage(payload any) string {
	if text, ok := payload.(string); ok && strings.TrimSpace(text) != "" {
		return strings.TrimSpace(text)
	}
	record, ok := payload.(map[string]any)
	if !ok {
		return ""
	}
	switch message := record["message"].(type) {
	case string:
		if message != "" {
			return message
		}
	case []any:
		parts := make([]string, 0, len(message))
		for _, item := range message {
			parts = append(parts, providers.ProviderStringValue(item))
		}
		if len(parts) > 0 {
			return strings.Join(parts, "; ")
		}
	case map[string]any:
		if raw, err := json.Marshal(message); err == nil {
			return string(raw)
		}
	}
	if text, ok := record["error"].(string); ok && text != "" {
		return text
	}
	if errors, ok := record["errors"].([]any); ok && len(errors) > 0 {
		parts := make([]string, 0, len(errors))
		for _, item := range errors {
			parts = append(parts, providers.ProviderStringValue(item))
		}
		return strings.Join(parts, "; ")
	}
	return ""
}

func senderStatusError(status int, message string) error {
	if status == http.StatusTooManyRequests {
		return &contract.RuntimeError{Code: "rate_limited", Status: status, Message: message}
	}
	return providers.ProviderStatusError(status, message)
}
