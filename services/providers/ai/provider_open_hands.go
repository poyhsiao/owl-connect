package ai

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const openHandsAPIBaseURL = "https://app.all-hands.dev"

type openHandsExecutor struct {
	client  *http.Client
	baseURL string
}

func NewOpenHandsExecutor() *openHandsExecutor {
	return &openHandsExecutor{client: http.DefaultClient, baseURL: openHandsAPIBaseURL}
}

func (e *openHandsExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "OpenHands", providers.APIKeyHeader("Authorization", "Bearer "))
	if err != nil {
		return nil, err
	}

	method := http.MethodGet
	query := url.Values{}
	var body any
	var path string
	switch req.ActionID {
	case "open_hands.start_conversation":
		method, path = http.MethodPost, "/api/v1/app-conversations"
		body, err = openHandsStartBody(req.Input)
	case "open_hands.get_start_task":
		path = "/api/v1/app-conversations/start-tasks"
		var id string
		id, err = providers.ProviderInputString(req.Input, "task_id")
		query.Set("ids", id)
	case "open_hands.get_conversation":
		path = "/api/v1/app-conversations"
		var id string
		id, err = providers.ProviderInputString(req.Input, "conversation_id")
		query.Set("ids", id)
	case "open_hands.list_conversations":
		path = "/api/v1/app-conversations/search"
		openHandsListQuery(query, req.Input)
	case "open_hands.send_message":
		method = http.MethodPost
		var id string
		id, err = providers.ProviderInputString(req.Input, "conversation_id")
		path = "/api/v1/app-conversations/" + providers.JSEncode(id) + "/send-message"
		body, err = openHandsMessageBody(req.Input)
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	if err != nil {
		return nil, err
	}

	target := strings.TrimRight(e.baseURL, "/") + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	headers := map[string]string{"Authorization": auth.HeaderValue}
	if body != nil {
		headers["content-type"] = "application/json"
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  method,
		URL:     target,
		Body:    body,
		Headers: headers,
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	payload, decodeErr := providers.ProviderJSONValue(raw)
	if status < 200 || status >= 300 {
		return nil, providers.ProviderRedactError(providers.ProviderError("OpenHands", secret, status, payload), secret)
	}
	if decodeErr != nil {
		return nil, providers.ProviderRedactError(decodeErr, secret)
	}

	switch req.ActionID {
	case "open_hands.start_conversation":
		record, ok := payload.(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "OpenHands returned a non-object response.")
		}
		return openHandsStartTaskOutput(record), nil
	case "open_hands.get_start_task":
		items, ok := payload.([]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "OpenHands returned a non-array batch response.")
		}
		if len(items) == 0 || items[0] == nil {
			return nil, contract.Errorf(contract.ErrProviderRequest, "OpenHands start task was not found.")
		}
		record, ok := items[0].(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "OpenHands start task response is invalid.")
		}
		return openHandsStartTaskOutput(record), nil
	case "open_hands.get_conversation":
		items, ok := payload.([]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "OpenHands returned a non-array batch response.")
		}
		var conversation any
		if len(items) > 0 && items[0] != nil {
			if record, ok := items[0].(map[string]any); ok {
				conversation = openHandsNormalizeConversation(record)
			}
		}
		return map[string]any{"conversation": conversation, "raw": map[string]any{"items": items}}, nil
	case "open_hands.list_conversations":
		record, ok := payload.(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "OpenHands returned a non-object response.")
		}
		items := make([]any, 0)
		if rawItems, ok := record["items"].([]any); ok {
			for _, item := range rawItems {
				conversation, _ := item.(map[string]any)
				if conversation == nil {
					conversation = map[string]any{}
				}
				items = append(items, openHandsNormalizeConversation(conversation))
			}
		}
		next, _ := record["next_page_id"].(string)
		return map[string]any{"items": items, "page": map[string]any{"next_page_id": next}, "raw": record}, nil
	case "open_hands.send_message":
		record, ok := payload.(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "OpenHands returned a non-object response.")
		}
		sandboxStatus, _ := record["sandbox_status"].(string)
		if sandboxStatus == "" {
			sandboxStatus = "MISSING"
		}
		message, _ := record["message"].(string)
		return map[string]any{
			"success": record["success"] == true, "sandbox_status": sandboxStatus, "message": message, "raw": record,
		}, nil
	}

	return payload, nil
}

func openHandsMessageBody(input map[string]any) (map[string]any, error) {
	message, err := providers.ProviderInputString(input, "message")
	if err != nil {
		return nil, err
	}
	body := map[string]any{
		"role":    "user",
		"content": []any{map[string]any{"type": "text", "text": message}},
	}
	if run, ok, err := providers.OptionalBool(input, "run"); err != nil {
		return nil, err
	} else if ok {
		body["run"] = run
	}

	return body, nil
}

func openHandsStartBody(input map[string]any) (map[string]any, error) {
	initial, err := openHandsMessageBody(input)
	if err != nil {
		return nil, err
	}
	body := map[string]any{"initial_message": initial}
	for _, key := range []string{"selected_repository", "selected_branch", "title", "llm_model", "system_message_suffix"} {
		if value := providers.ProviderOptionalString(input, key); value != "" {
			body[key] = value
		}
	}

	return body, nil
}

func openHandsListQuery(query url.Values, input map[string]any) {
	for _, key := range []string{"title__contains", "created_at__gte", "created_at__lt", "updated_at__gte", "updated_at__lt", "sandbox_id__eq", "page_id"} {
		if value := providers.ProviderOptionalString(input, key); value != "" {
			query.Set(key, value)
		}
	}
	if limit, ok, err := providers.ProviderOptionalInt(input, "limit"); err == nil && ok {
		query.Set("limit", strconv.Itoa(limit))
	}
	if include, ok, err := providers.OptionalBool(input, "include_sub_conversations"); err == nil && ok {
		query.Set("include_sub_conversations", strconv.FormatBool(include))
	}
}

func openHandsNormalizeConversation(record map[string]any) map[string]any {
	out := make(map[string]any, len(record)+4)
	for key, value := range record {
		out[key] = value
	}
	id, _ := record["id"].(string)
	for _, key := range []string{"sandbox_id", "selected_repository", "selected_branch", "title", "execution_status"} {
		if _, ok := out[key]; !ok {
			out[key] = nil
		}
	}
	if _, ok := out["sandbox_status"]; !ok {
		out["sandbox_status"] = "MISSING"
	}
	if value, ok := out["conversation_url"].(string); !ok || value == "" {
		if id != "" {
			out["conversation_url"] = openHandsAPIBaseURL + "/conversations/" + providers.JSEncode(id)
		} else {
			out["conversation_url"] = nil
		}
	}
	for _, key := range []string{"created_at", "updated_at"} {
		if value, ok := out[key].(string); !ok || value == "" {
			out[key] = "1970-01-01T00:00:00.000Z"
		}
	}

	return out
}

func openHandsStartTaskOutput(record map[string]any) map[string]any {
	task := make(map[string]any, len(record)+6)
	for key, value := range record {
		task[key] = value
	}
	if _, ok := task["id"]; !ok {
		task["id"] = ""
	}
	if _, ok := task["status"]; !ok {
		task["status"] = "WORKING"
	}
	for _, key := range []string{"detail", "app_conversation_id", "sandbox_id", "agent_server_url"} {
		if _, ok := task[key]; !ok {
			task[key] = nil
		}
	}
	for _, key := range []string{"created_at", "updated_at"} {
		if value, ok := task[key].(string); !ok || value == "" {
			task[key] = "1970-01-01T00:00:00.000Z"
		}
	}
	var conversationURL any
	if id, ok := task["app_conversation_id"].(string); ok && id != "" {
		conversationURL = openHandsAPIBaseURL + "/conversations/" + providers.JSEncode(id)
	}

	return map[string]any{"task": task, "conversation_url": conversationURL, "raw": record}
}
