package comms

import (
	"context"
	"net/http"
	"net/url"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const courierAPIBaseURL = "https://api.courier.com"

type courierExecutor struct {
	client  *http.Client
	baseURL string
}

func NewCourierExecutor() *courierExecutor {
	return &courierExecutor{client: http.DefaultClient, baseURL: courierAPIBaseURL}
}

func (e *courierExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	switch req.ActionID {
	case "courier.send_message", "courier.get_profile", "courier.merge_profile", "courier.delete_profile",
		"courier.list_lists", "courier.get_list", "courier.upsert_list", "courier.delete_list",
		"courier.list_list_subscriptions", "courier.add_list_subscribers", "courier.unsubscribe_list_subscriber":
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Courier", providers.APIKeyHeader("Authorization", "Bearer "))
	if err != nil {
		return nil, err
	}

	method := http.MethodGet
	var path string
	query := url.Values{}
	var body map[string]any
	headers := map[string]string{auth.HeaderName: auth.HeaderValue}
	switch req.ActionID {
	case "courier.send_message":
		message, ok := req.Input["message"].(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrInvalidInput, "message must be an object.")
		}
		method, path = http.MethodPost, "/send"
		body = map[string]any{"message": message}
		if key := providers.ProviderOptionalString(req.Input, "idempotencyKey"); key != "" {
			headers["idempotency-key"] = key
		}
	case "courier.get_profile", "courier.merge_profile", "courier.delete_profile":
		userID, err := providers.ProviderInputString(req.Input, "userId")
		if err != nil {
			return nil, err
		}
		path = "/profiles/" + providers.JSEncode(userID)
		if req.ActionID == "courier.merge_profile" {
			profile, ok := req.Input["profile"].(map[string]any)
			if !ok {
				return nil, contract.Errorf(contract.ErrInvalidInput, "profile must be an object.")
			}
			method, body = http.MethodPost, map[string]any{"profile": profile}
		} else if req.ActionID == "courier.delete_profile" {
			method = http.MethodDelete
		}
	case "courier.list_lists":
		path = "/lists"
		for _, key := range []string{"cursor", "pattern"} {
			if value := providers.ProviderOptionalString(req.Input, key); value != "" {
				query.Set(key, value)
			}
		}
	case "courier.get_list", "courier.upsert_list", "courier.delete_list":
		listID, err := providers.ProviderInputString(req.Input, "listId")
		if err != nil {
			return nil, err
		}
		path = "/lists/" + providers.JSEncode(listID)
		switch req.ActionID {
		case "courier.upsert_list":
			method = http.MethodPut
			name, err := providers.ProviderInputString(req.Input, "name")
			if err != nil {
				return nil, err
			}
			body = map[string]any{"name": name}
			if preferences, ok := req.Input["preferences"].(map[string]any); ok {
				body["preferences"] = preferences
			}
		case "courier.delete_list":
			method = http.MethodDelete
		}
	case "courier.list_list_subscriptions", "courier.add_list_subscribers", "courier.unsubscribe_list_subscriber":
		listID, err := providers.ProviderInputString(req.Input, "listId")
		if err != nil {
			return nil, err
		}
		path = "/lists/" + providers.JSEncode(listID) + "/subscriptions"
		switch req.ActionID {
		case "courier.list_list_subscriptions":
			if cursor := providers.ProviderOptionalString(req.Input, "cursor"); cursor != "" {
				query.Set("cursor", cursor)
			}
		case "courier.add_list_subscribers":
			method = http.MethodPost
			recipients, ok := req.Input["recipients"].([]any)
			if !ok {
				return nil, contract.Errorf(contract.ErrInvalidInput, "recipients must be an array.")
			}
			normalized := make([]any, 0, len(recipients))
			for _, item := range recipients {
				recipient, ok := item.(map[string]any)
				if !ok {
					return nil, contract.Errorf(contract.ErrInvalidInput, "recipients items must be objects.")
				}
				id, err := providers.ProviderInputString(recipient, "recipientId")
				if err != nil {
					return nil, err
				}
				entry := map[string]any{"recipientId": id}
				if preferences, ok := recipient["preferences"].(map[string]any); ok {
					entry["preferences"] = preferences
				}
				normalized = append(normalized, entry)
			}
			body = map[string]any{"recipients": normalized}
		case "courier.unsubscribe_list_subscriber":
			method = http.MethodDelete
			userID, err := providers.ProviderInputString(req.Input, "userId")
			if err != nil {
				return nil, err
			}
			path += "/" + providers.JSEncode(userID)
		}
	}
	if body != nil {
		headers["content-type"] = "application/json"
	}
	target := strings.TrimRight(e.baseURL, "/") + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: method, URL: target, Body: body, Headers: headers,
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	payload, message := courierDecode(raw)
	if status < 200 || status >= 300 {
		return nil, providers.ProviderStatusError(status, providers.ProviderRedactKey(message, secret))
	}
	record, _ := payload.(map[string]any)
	if record == nil {
		record = map[string]any{}
	}

	switch req.ActionID {
	case "courier.send_message":
		requestID := record["requestId"]
		if requestID == nil {
			requestID = ""
		}
		return map[string]any{"requestId": requestID, "raw": record}, nil
	case "courier.get_profile":
		profile, _ := record["profile"].(map[string]any)
		if profile == nil {
			profile = map[string]any{}
		}
		preferences, _ := record["preferences"].(map[string]any)
		return map[string]any{
			"userId": req.Input["userId"], "profile": profile, "preferences": preferences, "raw": record,
		}, nil
	case "courier.merge_profile":
		statusValue, _ := record["status"].(string)
		return map[string]any{"userId": req.Input["userId"], "status": statusValue, "raw": record}, nil
	case "courier.delete_profile":
		return map[string]any{"userId": req.Input["userId"], "success": true, "statusCode": status}, nil
	case "courier.list_lists":
		return map[string]any{"paging": courierPaging(record["paging"]), "lists": courierLists(record["items"]), "raw": record}, nil
	case "courier.get_list":
		return map[string]any{"list": courierList(record), "raw": record}, nil
	case "courier.upsert_list", "courier.delete_list":
		return map[string]any{"listId": req.Input["listId"], "success": true, "statusCode": status}, nil
	case "courier.list_list_subscriptions":
		return map[string]any{
			"listId": req.Input["listId"], "paging": courierPaging(record["paging"]),
			"subscriptions": courierSubscriptions(record["items"]), "raw": record,
		}, nil
	case "courier.add_list_subscribers":
		return map[string]any{"listId": req.Input["listId"], "success": true, "statusCode": status}, nil
	case "courier.unsubscribe_list_subscriber":
		return map[string]any{"listId": req.Input["listId"], "userId": req.Input["userId"], "success": true, "statusCode": status}, nil
	}
	return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
}

func courierPaging(value any) map[string]any {
	paging, _ := value.(map[string]any)
	if paging == nil {
		paging = map[string]any{}
	}
	cursor, _ := paging["cursor"].(string)
	more, _ := paging["more"].(bool)
	return map[string]any{"cursor": cursor, "more": more}
}

func courierLists(value any) []any {
	items, ok := value.([]any)
	if !ok {
		return []any{}
	}
	out := make([]any, 0, len(items))
	for _, item := range items {
		if record, ok := item.(map[string]any); ok {
			out = append(out, courierList(record))
		}
	}
	return out
}

func courierList(record map[string]any) map[string]any {
	id, _ := record["id"].(string)
	name, _ := record["name"].(string)
	return map[string]any{"id": id, "name": name, "created": courierNullableString(record["created"]), "updated": courierNullableString(record["updated"]), "raw": record}
}

func courierSubscriptions(value any) []any {
	items, ok := value.([]any)
	if !ok {
		return []any{}
	}
	out := make([]any, 0, len(items))
	for _, item := range items {
		record, ok := item.(map[string]any)
		if !ok {
			continue
		}
		recipientID, _ := record["recipientId"].(string)
		preferences, _ := record["preferences"].(map[string]any)
		out = append(out, map[string]any{
			"recipientId": recipientID, "created": courierNullableString(record["created"]),
			"preferences": preferences, "raw": record,
		})
	}
	return out
}

func courierNullableString(value any) any {
	if value == nil {
		return nil
	}
	if text, ok := value.(string); ok {
		return text
	}
	return nil
}

func courierDecode(raw []byte) (any, string) {
	value, err := providers.ProviderJSONValue(raw)
	if err != nil {
		return nil, strings.TrimSpace(string(raw))
	}
	if record, ok := value.(map[string]any); ok {
		for _, key := range []string{"message", "error", "type"} {
			if text, ok := record[key].(string); ok && strings.TrimSpace(text) != "" {
				return value, strings.TrimSpace(text)
			}
		}
		return value, ""
	}
	if text, ok := value.(string); ok {
		return value, strings.TrimSpace(text)
	}
	return value, ""
}
