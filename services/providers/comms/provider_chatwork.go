package comms

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/credentials"
	"app/services/providers"
)

const chatworkAPIBaseURL = "https://api.chatwork.com/v2"

// chatworkExecutor implements the Chatwork account, room, message and task
// actions and the Chatwork proxy.
type chatworkExecutor struct {
	client  *http.Client
	baseURL string
}

func NewChatworkExecutor() *chatworkExecutor {
	return &chatworkExecutor{client: http.DefaultClient, baseURL: chatworkAPIBaseURL}
}

func (e *chatworkExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	_, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Chatwork", providers.APIKeyHeader("X-ChatWorkToken", ""))
	if err != nil {
		return nil, err
	}
	if !strings.HasPrefix(req.ActionID, "chatwork.") {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	name := strings.TrimPrefix(req.ActionID, "chatwork.")
	switch name {
	case "get_me":
		profile, err := e.requestObject(ctx, secret, http.MethodGet, "/me", nil, nil, false)
		if err != nil {
			return nil, err
		}

		return map[string]any{"profile": profile}, nil
	case "get_contacts":
		contacts, err := e.requestArray(ctx, secret, http.MethodGet, "/contacts", nil, nil, false)
		if err != nil {
			return nil, err
		}

		return map[string]any{"contacts": contacts}, nil
	case "list_rooms":
		rooms, err := e.requestArray(ctx, secret, http.MethodGet, "/rooms", nil, nil, false)
		if err != nil {
			return nil, err
		}

		return map[string]any{"rooms": rooms}, nil
	case "get_room":
		roomID, err := chatworkPositive(req.Input["roomId"], "roomId")
		if err != nil {
			return nil, err
		}
		room, err := e.requestObject(ctx, secret, http.MethodGet, fmt.Sprintf("/rooms/%d", roomID), nil, nil, false)
		if err != nil {
			return nil, err
		}

		return map[string]any{"room": room}, nil
	case "list_room_members":
		roomID, err := chatworkPositive(req.Input["roomId"], "roomId")
		if err != nil {
			return nil, err
		}
		members, err := e.requestArray(ctx, secret, http.MethodGet, fmt.Sprintf("/rooms/%d/members", roomID), nil, nil, false)
		if err != nil {
			return nil, err
		}

		return map[string]any{"members": members}, nil
	case "list_room_messages":
		roomID, err := chatworkPositive(req.Input["roomId"], "roomId")
		if err != nil {
			return nil, err
		}
		query := url.Values{}
		if force, ok := req.Input["force"].(bool); ok && force {
			query.Set("force", "1")
		}
		payload, err := e.requestPayload(ctx, secret, http.MethodGet, fmt.Sprintf("/rooms/%d/messages", roomID), query, nil, false)
		if err != nil {
			return nil, err
		}
		messages, ok := payload.([]any)
		if !ok {
			messages = []any{}
		}

		return map[string]any{"messages": messages}, nil
	case "get_message":
		roomID, err := chatworkPositive(req.Input["roomId"], "roomId")
		if err != nil {
			return nil, err
		}
		messageID, err := providers.ProviderInputString(req.Input, "messageId")
		if err != nil {
			return nil, err
		}
		message, err := e.requestObject(ctx, secret, http.MethodGet, fmt.Sprintf("/rooms/%d/messages/%s", roomID, url.PathEscape(messageID)), nil, nil, false)
		if err != nil {
			return nil, err
		}

		return map[string]any{"message": message}, nil
	case "post_message":
		roomID, err := chatworkPositive(req.Input["roomId"], "roomId")
		if err != nil {
			return nil, err
		}
		body, err := providers.ProviderInputString(req.Input, "body")
		if err != nil {
			return nil, err
		}
		form := url.Values{"body": {body}}
		if selfUnread, ok := req.Input["selfUnread"].(bool); ok && selfUnread {
			form.Set("self_unread", "1")
		}
		payload, err := e.requestObject(ctx, secret, http.MethodPost, fmt.Sprintf("/rooms/%d/messages", roomID), nil, form, false)
		if err != nil {
			return nil, err
		}
		messageID, err := providers.ProviderInputString(payload, "message_id")
		if err != nil {
			return nil, err
		}

		return map[string]any{"messageId": messageID}, nil
	case "update_message":
		roomID, err := chatworkPositive(req.Input["roomId"], "roomId")
		if err != nil {
			return nil, err
		}
		messageID, err := providers.ProviderInputString(req.Input, "messageId")
		if err != nil {
			return nil, err
		}
		body, err := providers.ProviderInputString(req.Input, "body")
		if err != nil {
			return nil, err
		}
		payload, err := e.requestPayload(ctx, secret, http.MethodPut, fmt.Sprintf("/rooms/%d/messages/%s", roomID, url.PathEscape(messageID)), nil, url.Values{"body": {body}}, false)
		if err != nil {
			return nil, err
		}
		record, _ := payload.(map[string]any)
		if updated, ok := record["message_id"].(string); ok && updated != "" {
			messageID = updated
		}

		return map[string]any{"messageId": messageID}, nil
	case "delete_message":
		roomID, err := chatworkPositive(req.Input["roomId"], "roomId")
		if err != nil {
			return nil, err
		}
		messageID, err := providers.ProviderInputString(req.Input, "messageId")
		if err != nil {
			return nil, err
		}
		payload, err := e.requestPayload(ctx, secret, http.MethodDelete, fmt.Sprintf("/rooms/%d/messages/%s", roomID, url.PathEscape(messageID)), nil, nil, false)
		if err != nil {
			return nil, err
		}
		record, _ := payload.(map[string]any)
		if deleted, ok := record["message_id"].(string); ok && deleted != "" {
			messageID = deleted
		}

		return map[string]any{"messageId": messageID}, nil
	case "list_my_tasks":
		query := url.Values{}
		if assignedBy, ok, err := providers.ProviderOptionalInt(req.Input, "assignedByAccountId"); err != nil {
			return nil, err
		} else if ok {
			query.Set("assigned_by_account_id", strconv.Itoa(assignedBy))
		}
		if status := providers.ProviderOptionalString(req.Input, "status"); status != "" {
			query.Set("status", status)
		}
		tasks, err := e.requestArray(ctx, secret, http.MethodGet, "/my/tasks", query, nil, false)
		if err != nil {
			return nil, err
		}

		return map[string]any{"tasks": tasks}, nil
	case "list_room_tasks":
		roomID, err := chatworkPositive(req.Input["roomId"], "roomId")
		if err != nil {
			return nil, err
		}
		query := url.Values{}
		if accountID, ok, err := providers.ProviderOptionalInt(req.Input, "accountId"); err != nil {
			return nil, err
		} else if ok {
			query.Set("account_id", strconv.Itoa(accountID))
		}
		if assignedBy, ok, err := providers.ProviderOptionalInt(req.Input, "assignedByAccountId"); err != nil {
			return nil, err
		} else if ok {
			query.Set("assigned_by_account_id", strconv.Itoa(assignedBy))
		}
		if status := providers.ProviderOptionalString(req.Input, "status"); status != "" {
			query.Set("status", status)
		}
		tasks, err := e.requestArray(ctx, secret, http.MethodGet, fmt.Sprintf("/rooms/%d/tasks", roomID), query, nil, false)
		if err != nil {
			return nil, err
		}

		return map[string]any{"tasks": tasks}, nil
	case "get_task":
		roomID, err := chatworkPositive(req.Input["roomId"], "roomId")
		if err != nil {
			return nil, err
		}
		taskID, err := chatworkPositive(req.Input["taskId"], "taskId")
		if err != nil {
			return nil, err
		}
		task, err := e.requestObject(ctx, secret, http.MethodGet, fmt.Sprintf("/rooms/%d/tasks/%d", roomID, taskID), nil, nil, false)
		if err != nil {
			return nil, err
		}

		return map[string]any{"task": task}, nil
	case "create_task":
		roomID, err := chatworkPositive(req.Input["roomId"], "roomId")
		if err != nil {
			return nil, err
		}
		body, err := providers.ProviderInputString(req.Input, "body")
		if err != nil {
			return nil, err
		}
		rawAssignees, _ := req.Input["assigneeAccountIds"].([]any)
		assignees := make([]string, 0, len(rawAssignees))
		for _, rawAssignee := range rawAssignees {
			assignee, err := chatworkPositive(rawAssignee, "assigneeAccountIds")
			if err != nil {
				return nil, err
			}
			assignees = append(assignees, strconv.Itoa(assignee))
		}
		if len(assignees) == 0 {
			return nil, contract.Errorf(contract.ErrInvalidInput, "assigneeAccountIds is required")
		}
		form := url.Values{"body": {body}, "to_ids": {strings.Join(assignees, ",")}}
		if limit, ok, err := providers.ProviderOptionalInt(req.Input, "limitTime"); err != nil {
			return nil, err
		} else if ok && limit != 0 {
			form.Set("limit", strconv.Itoa(limit))
			limitType := providers.ProviderOptionalString(req.Input, "limitType")
			if limitType == "" {
				limitType = "time"
			}
			form.Set("limit_type", limitType)
		}
		payload, err := e.requestObject(ctx, secret, http.MethodPost, fmt.Sprintf("/rooms/%d/tasks", roomID), nil, form, false)
		if err != nil {
			return nil, err
		}
		taskIDs := []any{}
		if rawTaskIDs, ok := payload["task_ids"].([]any); ok {
			for _, rawTaskID := range rawTaskIDs {
				taskID, err := chatworkPositive(rawTaskID, "task_ids")
				if err != nil {
					return nil, err
				}
				taskIDs = append(taskIDs, taskID)
			}
		}

		return map[string]any{"taskIds": taskIDs}, nil
	case "update_task_status":
		roomID, err := chatworkPositive(req.Input["roomId"], "roomId")
		if err != nil {
			return nil, err
		}
		taskID, err := chatworkPositive(req.Input["taskId"], "taskId")
		if err != nil {
			return nil, err
		}
		status := providers.ProviderOptionalString(req.Input, "status")
		if status == "" {
			status = "open"
		}
		payload, err := e.requestObject(ctx, secret, http.MethodPut, fmt.Sprintf("/rooms/%d/tasks/%d/status", roomID, taskID), nil, url.Values{"body": {status}}, false)
		if err != nil {
			return nil, err
		}
		if rawTaskID, ok := payload["task_id"]; ok && rawTaskID != nil {
			updated, err := chatworkPositive(rawTaskID, "task_id")
			if err != nil {
				return nil, err
			}
			taskID = updated
		}

		return map[string]any{"taskId": taskID}, nil
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
}

// QueryIdentity reads /me to prove the API token works and reports the account id.
func (e *chatworkExecutor) QueryIdentity(ctx context.Context, credentialsValue string) (string, error) {
	_, secret, err := providers.ResolveAPIKeySecret(credentialsValue, "Chatwork", providers.APIKeyHeader("X-ChatWorkToken", ""))
	if err != nil {
		return "", err
	}
	profile, err := e.requestObject(ctx, secret, http.MethodGet, "/me", nil, nil, true)
	if err != nil {
		return "", err
	}
	if id, ok := credentials.ProviderIdentity(profile, "account_id"); ok {
		return "chatwork:" + id, nil
	}

	return "chatwork:api_key", nil
}

func (e *chatworkExecutor) requestObject(ctx context.Context, secret, method, path string, query, form url.Values, validate bool) (map[string]any, error) {
	payload, err := e.requestPayload(ctx, secret, method, path, query, form, validate)
	if err != nil {
		return nil, err
	}
	record, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "invalid Chatwork object response")
	}

	return record, nil
}

func (e *chatworkExecutor) requestArray(ctx context.Context, secret, method, path string, query, form url.Values, validate bool) ([]any, error) {
	payload, err := e.requestPayload(ctx, secret, method, path, query, form, validate)
	if err != nil {
		return nil, err
	}
	array, ok := payload.([]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "invalid Chatwork array response")
	}

	return array, nil
}

func (e *chatworkExecutor) requestPayload(ctx context.Context, secret, method, path string, query, form url.Values, validate bool) (any, error) {
	target := strings.TrimRight(e.baseURL, "/") + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	call := providers.ProviderCall{
		Method:  method,
		URL:     target,
		Headers: map[string]string{"accept": "application/json", "X-ChatWorkToken": secret},
	}
	if form != nil {
		call.Form = form
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, call)
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	payload, parseErr := providers.ProviderJSONValue(raw)
	if status < 200 || status >= 300 {
		message := chatworkErrorMessage(payload, raw, status)
		if validate && (status == http.StatusUnauthorized || status == http.StatusForbidden) {
			return nil, contract.Errorf(contract.ErrCredentialInvalid, "%s", providers.ProviderRedactKey(message, secret))
		}

		return nil, providers.ProviderStatusError(status, providers.ProviderRedactKey(message, secret))
	}
	if parseErr != nil {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Chatwork returned invalid JSON")
	}

	return payload, nil
}

func chatworkErrorMessage(payload any, raw []byte, status int) string {
	if record, ok := payload.(map[string]any); ok {
		if errors, ok := record["errors"].([]any); ok {
			parts := make([]string, 0, len(errors))
			for _, item := range errors {
				if text, ok := item.(string); ok {
					parts = append(parts, text)
				}
			}
			if len(parts) > 0 {
				return strings.Join(parts, ", ")
			}
		}
		if text, ok := record["message"].(string); ok && strings.TrimSpace(text) != "" {
			return text
		}
	}
	if text := strings.TrimSpace(string(raw)); text != "" && !json.Valid(raw) {
		return text
	}
	if text := http.StatusText(status); text != "" {
		return text
	}

	return fmt.Sprintf("Chatwork request failed with HTTP %d", status)
}

func chatworkPositive(value any, field string) (int, error) {
	switch number := value.(type) {
	case float64:
		if number == math.Trunc(number) && number > 0 {
			return int(number), nil
		}
	case int:
		if number > 0 {
			return number, nil
		}
	case string:
		if parsed, err := strconv.Atoi(strings.TrimSpace(number)); err == nil && parsed > 0 {
			return parsed, nil
		}
	}

	return 0, contract.Errorf(contract.ErrInvalidInput, "%s must be a positive integer", field)
}

type chatworkProxy struct {
	executor *chatworkExecutor
}

func NewChatworkProxy() *chatworkProxy {
	return &chatworkProxy{executor: NewChatworkExecutor()}
}

// Proxy forwards a caller request to Chatwork with the API token header.
func (p *chatworkProxy) Proxy(ctx context.Context, req contract.ProxyRequest) (*contract.ProxyResponse, error) {
	_, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Chatwork", providers.APIKeyHeader("X-ChatWorkToken", ""))
	if err != nil {
		return nil, err
	}
	forwarded, err := json.Marshal(map[string]string{"baseUrl": p.executor.baseURL, "apiKey": secret})
	if err != nil {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The Chatwork Connection credential is invalid.")
	}
	req.Credentials = string(forwarded)
	forward := &providers.HTTPProxyExecutor{
		MaxResponseBytes: contract.DefaultProxyMaxResponseBytes,
		Headers: func(key string) map[string]string {
			return map[string]string{"X-ChatWorkToken": key, "accept": "application/json"}
		},
	}

	return forward.Proxy(ctx, req)
}
