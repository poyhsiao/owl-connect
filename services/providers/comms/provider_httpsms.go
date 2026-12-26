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

const httpsmsBaseURL = "https://api.httpsms.com/v1"

// httpsmsExecutor implements httpSMS messaging, phone and billing actions.
type httpsmsExecutor struct {
	client  *http.Client
	baseURL string
}

func NewHttpsmsExecutor() *httpsmsExecutor {
	return &httpsmsExecutor{client: http.DefaultClient, baseURL: httpsmsBaseURL}
}

func (e *httpsmsExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	switch req.ActionID {
	case "httpsms.get_current_user", "httpsms.get_billing_usage", "httpsms.list_billing_usage_history",
		"httpsms.list_phones", "httpsms.send_message", "httpsms.list_messages", "httpsms.get_message",
		"httpsms.delete_message", "httpsms.list_message_threads":
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "httpSMS", providers.APIKeyHeader("x-api-key", ""))
	if err != nil {
		return nil, err
	}

	var method, path string
	var body any
	query := url.Values{}
	input := req.Input
	switch req.ActionID {
	case "httpsms.get_current_user":
		method, path = http.MethodGet, "/users/me"
	case "httpsms.get_billing_usage":
		method, path = http.MethodGet, "/billing/usage"
	case "httpsms.list_billing_usage_history":
		method, path = http.MethodGet, "/billing/usage-history"
		if err := httpsmsPagingQuery(input, query, 100); err != nil {
			return nil, err
		}
	case "httpsms.list_phones":
		method, path = http.MethodGet, "/phones"
		if err := httpsmsListQuery(input, query, 20); err != nil {
			return nil, err
		}
	case "httpsms.send_message":
		method, path = http.MethodPost, "/messages/send"
		body, err = httpsmsSendBody(input)
		if err != nil {
			return nil, err
		}
	case "httpsms.list_messages":
		method, path = http.MethodGet, "/messages"
		owner, err := providers.ProviderInputString(input, "owner")
		if err != nil {
			return nil, err
		}
		contact, err := providers.ProviderInputString(input, "contact")
		if err != nil {
			return nil, err
		}
		if err := httpsmsListQuery(input, query, 20); err != nil {
			return nil, err
		}
		query.Set("owner", owner)
		query.Set("contact", contact)
	case "httpsms.get_message", "httpsms.delete_message":
		messageID, err := providers.ProviderInputString(input, "messageId")
		if err != nil {
			return nil, err
		}
		method = http.MethodGet
		if req.ActionID == "httpsms.delete_message" {
			method = http.MethodDelete
		}
		path = "/messages/" + providers.JSEncode(messageID)
	case "httpsms.list_message_threads":
		method, path = http.MethodGet, "/message-threads"
		owner, err := providers.ProviderInputString(input, "owner")
		if err != nil {
			return nil, err
		}
		if err := httpsmsListQuery(input, query, 20); err != nil {
			return nil, err
		}
		query.Set("owner", owner)
	}

	target := e.baseURL + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  method,
		URL:     target,
		Body:    body,
		Headers: map[string]string{"x-api-key": auth.HeaderValue},
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	payload := httpsmsPayload(raw)
	if status < 200 || status >= 300 {
		mapped := status
		if status == http.StatusBadRequest || status == http.StatusNotFound || status == http.StatusUnprocessableEntity {
			mapped = http.StatusBadRequest
		}
		return nil, providers.ProviderRedactError(providers.ProviderStatusError(mapped, httpsmsErrorMessage(payload)), secret)
	}

	envelope := httpsmsEnvelope(payload)
	switch req.ActionID {
	case "httpsms.get_current_user":
		user, err := httpsmsObjectData(payload, "/users/me")
		if err != nil {
			return nil, providers.ProviderRedactError(err, secret)
		}
		delete(user, "api_key")
		envelope["user"] = user
	case "httpsms.get_billing_usage":
		data, err := httpsmsObjectData(payload, "/billing/usage")
		if err != nil {
			return nil, providers.ProviderRedactError(err, secret)
		}
		envelope["usage"] = data
	case "httpsms.list_billing_usage_history", "httpsms.list_phones", "httpsms.list_messages", "httpsms.list_message_threads":
		items, err := httpsmsArrayData(payload)
		if err != nil {
			return nil, providers.ProviderRedactError(err, secret)
		}
		key := map[string]string{
			"httpsms.list_billing_usage_history": "usages",
			"httpsms.list_phones":                "phones",
			"httpsms.list_messages":              "messages",
			"httpsms.list_message_threads":       "threads",
		}[req.ActionID]
		envelope[key] = items
	case "httpsms.send_message":
		data, err := httpsmsObjectData(payload, "/messages/send")
		if err != nil {
			return nil, providers.ProviderRedactError(err, secret)
		}
		envelope["message"] = data
	case "httpsms.get_message":
		data, err := httpsmsObjectData(payload, "/messages/{messageID}")
		if err != nil {
			return nil, providers.ProviderRedactError(err, secret)
		}
		envelope["message"] = data
	case "httpsms.delete_message":
		envelope["deleted"] = true
	}
	return envelope, nil
}

func httpsmsPagingQuery(input map[string]any, query url.Values, maxLimit int) error {
	if skip, ok, err := providers.ProviderOptionalInt(input, "skip"); err != nil {
		return err
	} else if ok {
		if skip < 0 {
			return contract.Errorf(contract.ErrInvalidInput, "skip must be at least 0.")
		}
		query.Set("skip", strconv.Itoa(skip))
	}
	if limit, ok, err := providers.ProviderOptionalInt(input, "limit"); err != nil {
		return err
	} else if ok {
		if limit < 1 || limit > maxLimit {
			return contract.Errorf(contract.ErrInvalidInput, "limit must be from 1 to %d.", maxLimit)
		}
		query.Set("limit", strconv.Itoa(limit))
	}
	return nil
}

func httpsmsListQuery(input map[string]any, query url.Values, maxLimit int) error {
	if err := httpsmsPagingQuery(input, query, maxLimit); err != nil {
		return err
	}
	if text := providers.ProviderOptionalString(input, "query"); text != "" {
		query.Set("query", text)
	}
	return nil
}

func httpsmsSendBody(input map[string]any) (map[string]any, error) {
	from, err := providers.ProviderInputString(input, "from")
	if err != nil {
		return nil, err
	}
	to, err := providers.ProviderInputString(input, "to")
	if err != nil {
		return nil, err
	}
	content, err := providers.ProviderInputString(input, "content")
	if err != nil {
		return nil, err
	}
	body := map[string]any{"from": from, "to": to, "content": content}
	if attachments, ok := input["attachments"]; ok && attachments != nil {
		items, ok := attachments.([]any)
		if !ok || len(items) == 0 {
			return nil, contract.Errorf(contract.ErrInvalidInput, "attachments must be a non-empty array of strings.")
		}
		for _, item := range items {
			if _, ok := item.(string); !ok || strings.TrimSpace(item.(string)) == "" {
				return nil, contract.Errorf(contract.ErrInvalidInput, "attachments must contain non-empty strings.")
			}
		}
		body["attachments"] = attachments
	}
	if requestID := providers.ProviderOptionalString(input, "requestId"); requestID != "" {
		body["request_id"] = requestID
	}
	if sendAt := providers.ProviderOptionalString(input, "sendAt"); sendAt != "" {
		body["send_at"] = sendAt
	}
	if encrypted, ok := input["encrypted"].(bool); ok {
		body["encrypted"] = encrypted
	}
	return body, nil
}

func httpsmsPayload(raw []byte) any {
	if strings.TrimSpace(string(raw)) == "" {
		return map[string]any{"message": "action performed successfully", "status": "success"}
	}
	payload, err := providers.ProviderJSONValue(raw)
	if err != nil {
		return strings.TrimSpace(string(raw))
	}
	return payload
}

func httpsmsEnvelope(payload any) map[string]any {
	record, _ := payload.(map[string]any)
	envelope := map[string]any{"status": "success", "responseMessage": "Request handled successfully"}
	if record != nil {
		if status, ok := record["status"].(string); ok {
			envelope["status"] = status
		}
		if message, ok := record["message"].(string); ok {
			envelope["responseMessage"] = message
		}
	}
	return envelope
}

func httpsmsObjectData(payload any, label string) (map[string]any, error) {
	record, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "httpSMS %s response data is not an object.", label)
	}
	data, ok := record["data"].(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "httpSMS %s response data is not an object.", label)
	}
	return data, nil
}

func httpsmsArrayData(payload any) ([]any, error) {
	record, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "httpSMS response data is not an array of objects.")
	}
	items, ok := record["data"].([]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "httpSMS response data is not an array of objects.")
	}
	return items, nil
}

func httpsmsErrorMessage(payload any) string {
	switch value := payload.(type) {
	case string:
		return value
	case map[string]any:
		if data, ok := value["data"].(map[string]any); ok {
			var details []string
			for field, entry := range data {
				if messages, ok := entry.([]any); ok {
					for _, message := range messages {
						details = append(details, field+": "+providers.ProviderStringValue(message))
					}
				}
			}
			if len(details) > 0 {
				return strings.Join(details, "; ")
			}
		}
		if message, ok := value["message"].(string); ok && strings.TrimSpace(message) != "" {
			return message
		}
	}
	return "httpSMS request failed"
}
