package comms

import (
	"context"
	"net/http"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const lineAPIBaseURL = "https://api.line.me"

type lineExecutor struct {
	client  *http.Client
	baseURL string
}

func NewLineExecutor() *lineExecutor {
	return &lineExecutor{client: http.DefaultClient, baseURL: lineAPIBaseURL}
}

func (e *lineExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	switch req.ActionID {
	case "line.get_bot_info", "line.get_profile", "line.send_push_text",
		"line.send_multicast_text", "line.send_broadcast_text":
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "LINE", providers.APIKeyHeader("authorization", "Bearer "))
	if err != nil {
		return nil, err
	}

	path := "/v2/bot/info"
	method := http.MethodGet
	var body map[string]any
	headers := map[string]string{auth.HeaderName: auth.HeaderValue}

	switch req.ActionID {
	case "line.get_bot_info":
	case "line.get_profile":
		userID, err := providers.ProviderInputString(req.Input, "userId")
		if err != nil {
			return nil, err
		}
		path = "/v2/bot/profile/" + providers.JSEncode(userID)
	case "line.send_push_text", "line.send_multicast_text", "line.send_broadcast_text":
		texts, err := lineTexts(req.Input["texts"])
		if err != nil {
			return nil, err
		}
		body = map[string]any{"messages": texts}
		if req.ActionID == "line.send_push_text" {
			to, err := providers.ProviderInputString(req.Input, "to")
			if err != nil {
				return nil, err
			}
			body["to"] = to
			path = "/v2/bot/message/push"
		} else {
			if req.ActionID == "line.send_multicast_text" {
				to, ok := req.Input["to"].([]any)
				if !ok || len(to) == 0 {
					return nil, contract.Errorf(contract.ErrInvalidInput, "to must be a non-empty array of user IDs.")
				}
				body["to"] = to
				path = "/v2/bot/message/multicast"
			} else {
				path = "/v2/bot/message/broadcast"
			}
		}
		if value, ok := req.Input["notificationDisabled"]; ok {
			body["notificationDisabled"] = value
		}
		if retryKey := providers.ProviderOptionalString(req.Input, "retryKey"); retryKey != "" {
			headers["x-line-retry-key"] = retryKey
		}
		method = http.MethodPost
	}

	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: method, URL: strings.TrimRight(e.baseURL, "/") + path, Headers: headers, Body: body,
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	payload, parseErr := providers.ProviderJSONValue(raw)
	if parseErr != nil {
		if status < 200 || status >= 300 {
			payload = strings.TrimSpace(string(raw))
		} else {
			return nil, contract.Errorf(contract.ErrProviderRequest, "LINE response was not valid JSON.")
		}
	}
	if status < 200 || status >= 300 {
		message := providers.ProviderRedactKey(lineErrorMessage(payload, status), secret)
		return nil, providers.ProviderRedactError(providers.ProviderStatusError(status, message), secret)
	}
	if req.ActionID == "line.send_broadcast_text" || req.ActionID == "line.send_multicast_text" {
		return map[string]any{}, nil
	}
	return payload, nil
}

func lineTexts(value any) ([]any, error) {
	items, ok := value.([]any)
	if !ok || len(items) == 0 {
		return nil, contract.Errorf(contract.ErrInvalidInput, "texts must be a non-empty array of strings.")
	}
	out := make([]any, 0, len(items))
	for _, item := range items {
		text, ok := item.(string)
		if !ok || strings.TrimSpace(text) == "" {
			return nil, contract.Errorf(contract.ErrInvalidInput, "texts must contain non-empty strings.")
		}
		out = append(out, map[string]any{"type": "text", "text": text})
	}
	return out, nil
}

func lineErrorMessage(payload any, status int) string {
	if record, ok := payload.(map[string]any); ok {
		for _, key := range []string{"message", "error", "detail"} {
			if value := providers.ProviderOptionalString(record, key); value != "" {
				return value
			}
		}
	}
	if text, ok := payload.(string); ok {
		return text
	}
	return ""
}
