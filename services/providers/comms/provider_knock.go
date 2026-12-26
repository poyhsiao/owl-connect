package comms

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const knockBaseURL = "https://api.knock.app/v1"

// knockExecutor implements Knock user and workflow trigger actions.
type knockExecutor struct {
	client  *http.Client
	baseURL string
}

func NewKnockExecutor() *knockExecutor {
	return &knockExecutor{client: http.DefaultClient, baseURL: knockBaseURL}
}

func (e *knockExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Knock", providers.APIKeyHeader("Authorization", "Bearer "))
	if err != nil {
		return nil, err
	}

	var method, path string
	query := url.Values{}
	var body any
	headers := map[string]string{auth.HeaderName: auth.HeaderValue, "Accept": "application/json", "Content-Type": "application/json"}
	switch req.ActionID {
	case "knock.list_users":
		method, path = http.MethodGet, "/users"
		if after := providers.ProviderOptionalString(req.Input, "after"); after != "" {
			query.Set("after", after)
		}
		if before := providers.ProviderOptionalString(req.Input, "before"); before != "" {
			query.Set("before", before)
		}
		if pageSize, ok, err := providers.ProviderOptionalInt(req.Input, "pageSize"); err != nil {
			return nil, err
		} else if ok {
			if pageSize < 1 || pageSize > 50 {
				return nil, contract.Errorf(contract.ErrInvalidInput, "pageSize must be between 1 and 50.")
			}
			query.Set("page_size", strconv.Itoa(pageSize))
		}
		if includes, ok := req.Input["include"].([]any); ok {
			for _, item := range includes {
				if text, ok := item.(string); ok && text != "" {
					query.Add("include[]", text)
				}
			}
		}
	case "knock.get_user", "knock.identify_user", "knock.delete_user":
		userID, err := providers.ProviderInputString(req.Input, "userId")
		if err != nil {
			return nil, err
		}
		if userID == "." || userID == ".." {
			return nil, contract.Errorf(contract.ErrInvalidInput, "userId must not be a dot path segment.")
		}
		path = "/users/" + providers.JSEncode(userID)
		switch req.ActionID {
		case "knock.get_user":
			method = http.MethodGet
		case "knock.delete_user":
			method = http.MethodDelete
		default:
			method = http.MethodPut
			body = knockIdentifyBody(req.Input)
		}
	case "knock.trigger_workflow":
		key, err := providers.ProviderInputString(req.Input, "key")
		if err != nil {
			return nil, err
		}
		recipients, ok := req.Input["recipients"].([]any)
		if !ok || len(recipients) == 0 {
			return nil, contract.Errorf(contract.ErrInvalidInput, "recipients must be a non-empty array.")
		}
		method, path = http.MethodPost, "/workflows/"+providers.JSEncode(key)+"/trigger"
		body = knockTriggerBody(req.Input, recipients)
		if idempotency := providers.ProviderOptionalString(req.Input, "idempotencyKey"); idempotency != "" {
			headers["Idempotency-Key"] = idempotency
		}
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	target := strings.TrimRight(e.baseURL, "/") + path
	if encoded := query.Encode(); encoded != "" {
		target += "?" + encoded
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: method, URL: target, Body: body, Headers: headers,
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	payload, err := providers.ProviderJSONValue(raw)
	if err != nil {
		return nil, knockStatusError(raw, status, secret)
	}
	if status < 200 || status >= 300 {
		return nil, knockStatusError(raw, status, secret)
	}

	switch req.ActionID {
	case "knock.list_users":
		object, ok := payload.(map[string]any)
		if !ok {
			return nil, providers.ProviderStatusError(http.StatusBadGateway, "Knock users list response is invalid.")
		}
		entries, _ := object["entries"].([]any)
		users := make([]any, 0, len(entries))
		for _, entry := range entries {
			users = append(users, knockNormalizeUser(entry))
		}
		return map[string]any{"users": users, "pageInfo": knockPageInfo(object["page_info"])}, nil
	case "knock.get_user", "knock.identify_user":
		return map[string]any{"user": knockNormalizeUser(payload)}, nil
	case "knock.delete_user":
		return map[string]any{"success": true, "userId": req.Input["userId"]}, nil
	default:
		object, ok := payload.(map[string]any)
		if !ok {
			return nil, providers.ProviderStatusError(http.StatusBadGateway, "Knock workflow trigger response is invalid.")
		}
		runID, _ := object["workflow_run_id"].(string)
		if runID == "" {
			return nil, providers.ProviderStatusError(http.StatusBadGateway, "Knock workflow trigger response is missing workflow_run_id.")
		}
		return map[string]any{"workflowRunId": runID, "raw": object}, nil
	}
}

func knockIdentifyBody(input map[string]any) map[string]any {
	body := map[string]any{}
	if properties, ok := input["properties"].(map[string]any); ok {
		for k, v := range properties {
			body[k] = v
		}
	}
	for inputKey, outputKey := range map[string]string{
		"email": "email", "name": "name", "timezone": "timezone", "avatar": "avatar",
		"phoneNumber": "phone_number", "channelData": "channel_data", "preferences": "preferences",
	} {
		if value := input[inputKey]; value != nil {
			body[outputKey] = value
		}
	}

	return body
}

func knockTriggerBody(input map[string]any, recipients []any) map[string]any {
	body := map[string]any{"recipients": recipients}
	for inputKey, outputKey := range map[string]string{
		"data": "data", "actor": "actor", "tenant": "tenant", "settings": "settings",
		"cancellationKey": "cancellation_key",
	} {
		if value := input[inputKey]; value != nil {
			body[outputKey] = value
		}
	}

	return body
}

func knockNormalizeUser(value any) map[string]any {
	record, ok := value.(map[string]any)
	if !ok {
		return map[string]any{"id": "", "email": nil, "name": nil, "createdAt": nil, "updatedAt": nil, "raw": value}
	}
	id, _ := record["id"].(string)
	return map[string]any{
		"id":        id,
		"email":     providers.ProviderNullableString(record["email"]),
		"name":      providers.ProviderNullableString(record["name"]),
		"createdAt": providers.ProviderNullableString(record["created_at"]),
		"updatedAt": providers.ProviderNullableString(record["updated_at"]),
		"raw":       record,
	}
}

func knockPageInfo(value any) map[string]any {
	record, _ := value.(map[string]any)
	if record == nil {
		record = map[string]any{}
	}
	return map[string]any{
		"after":    providers.ProviderNullableString(record["after"]),
		"before":   providers.ProviderNullableString(record["before"]),
		"pageSize": record["page_size"],
		"raw":      record,
	}
}

func knockStatusError(raw []byte, status int, secret string) error {
	message := ""
	if value, err := providers.ProviderJSONValue(raw); err == nil {
		switch typed := value.(type) {
		case string:
			message = typed
		case map[string]any:
			if text, ok := typed["message"].(string); ok {
				message = text
			} else if text, ok := typed["error"].(string); ok {
				message = text
			} else if errObject, ok := typed["error"].(map[string]any); ok {
				message, _ = errObject["message"].(string)
			}
		}
	}
	if message == "" {
		message = "Knock request failed with HTTP " + strconv.Itoa(status)
	}

	return providers.ProviderStatusError(status, providers.ProviderRedactKey(message, secret))
}
