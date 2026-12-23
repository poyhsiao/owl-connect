package ai

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const (
	botsonicAPIBaseURL = "https://api.botsonic.ai"
	botsonicAuthHeader = "X-BOT-KEY"

	botsonicFAQPath           = "/v1/business/bot-faq/all"
	botsonicChatPath          = "/v1/business/botsonic"
	botsonicConversationsPath = "/v1/business/bot-data/conversations/all"
)

// botsonicExecutor implements the Botsonic chat, FAQ and conversation actions.
type botsonicExecutor struct {
	client  *http.Client
	baseURL string
}

func NewBotsonicExecutor() *botsonicExecutor {
	return &botsonicExecutor{client: http.DefaultClient, baseURL: botsonicAPIBaseURL}
}

func (e *botsonicExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Botsonic", providers.APIKeyHeader(botsonicAuthHeader, ""))
	if err != nil {
		return nil, err
	}

	switch req.ActionID {
	case "botsonic.generate_response":
		body := map[string]any{}
		for _, field := range []string{
			"input_text", "chat_id", "source", "starter_question_id", "user_unique_identifier", "chat_history",
			"response_type", "chat_user_id", "extra_metadata", "full_history", "message_id", "timeout",
		} {
			if value, ok := req.Input[field]; ok {
				body[field] = value
			}
		}
		return e.request(ctx, auth, secret, http.MethodPost, botsonicChatPath, nil, body)
	case "botsonic.list_faqs":
		query := url.Values{}
		for _, name := range []string{"search_query", "sort_by", "sort_order"} {
			botsonicSetQuery(query, name, req.Input[name])
		}
		for _, name := range []string{"page", "size"} {
			botsonicSetIntQuery(query, name, req.Input[name])
		}
		return e.request(ctx, auth, secret, http.MethodGet, botsonicFAQPath, query, nil)
	case "botsonic.list_conversations":
		query := url.Values{}
		for _, name := range []string{"search_query", "sort_by", "sort_order", "updated_after", "updated_before"} {
			botsonicSetQuery(query, name, req.Input[name])
		}
		for _, name := range []string{"page", "size"} {
			botsonicSetIntQuery(query, name, req.Input[name])
		}
		return e.request(ctx, auth, secret, http.MethodGet, botsonicConversationsPath, query, nil)
	case "botsonic.get_conversation":
		chatID, err := providers.ProviderInputString(req.Input, "chat_id")
		if err != nil {
			return nil, err
		}
		return e.request(ctx, auth, secret, http.MethodGet, "/v1/business/bot-data/conversations/"+providers.JSEncode(chatID), nil, nil)
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
}

func (e *botsonicExecutor) request(ctx context.Context, auth providers.APIKeyAuth, secret, method, path string, query url.Values, body any) (map[string]any, error) {
	target := strings.TrimRight(e.baseURL, "/") + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	call := providers.ProviderCall{
		Method:  method,
		URL:     target,
		Headers: map[string]string{auth.HeaderName: auth.HeaderValue},
	}
	if body != nil {
		call.Body = body
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, call)
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	payload, parseErr := providers.ProviderJSONValue(raw)
	if parseErr != nil {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Botsonic returned invalid JSON")
	}
	if payload == nil {
		payload = map[string]any{}
	}
	if status < 200 || status >= 300 {
		message := botsonicErrorMessage(payload)
		if message == "" {
			message = "Botsonic request failed with " + strconv.Itoa(status)
		}
		if status == http.StatusUnprocessableEntity {
			status = http.StatusBadRequest
		}

		return nil, providers.ProviderStatusError(status, providers.ProviderRedactKey(message, secret))
	}
	record, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Botsonic returned a non-object response")
	}

	return record, nil
}

func botsonicErrorMessage(payload any) string {
	if text, ok := payload.(string); ok {
		return text
	}
	record, ok := payload.(map[string]any)
	if !ok {
		return ""
	}
	if text, ok := record["detail"].(string); ok {
		return text
	}
	if details, ok := record["detail"].([]any); ok {
		messages := make([]string, 0, len(details))
		for _, item := range details {
			if detail, ok := item.(map[string]any); ok {
				if message, ok := detail["msg"].(string); ok {
					messages = append(messages, message)
				}
			}
		}
		if len(messages) > 0 {
			return strings.Join(messages, "; ")
		}
	}
	for _, field := range []string{"message", "error"} {
		if text, ok := record[field].(string); ok {
			return text
		}
	}
	if errorRecord, ok := record["error"].(map[string]any); ok {
		if message, ok := errorRecord["message"].(string); ok {
			return message
		}
	}

	return ""
}

func botsonicSetQuery(query url.Values, name string, value any) {
	if text, ok := value.(string); ok && text != "" {
		query.Set(name, text)
	}
}

func botsonicSetIntQuery(query url.Values, name string, value any) {
	switch number := value.(type) {
	case int:
		query.Set(name, strconv.Itoa(number))
	case float64:
		query.Set(name, strconv.FormatFloat(number, 'f', -1, 64))
	}
}

// botsonicProxy forwards caller requests to Botsonic with the stored bot API
// token in the X-BOT-KEY header.
type botsonicProxy struct {
	forward *providers.HTTPProxyExecutor
	baseURL string
}

func NewBotsonicProxy() *botsonicProxy {
	return &botsonicProxy{
		forward: &providers.HTTPProxyExecutor{
			MaxResponseBytes: contract.DefaultProxyMaxResponseBytes,
			Authorize:        func(apiKey string) (string, string) { return botsonicAuthHeader, apiKey },
		},
		baseURL: botsonicAPIBaseURL,
	}
}

func (p *botsonicProxy) Proxy(ctx context.Context, req contract.ProxyRequest) (*contract.ProxyResponse, error) {
	_, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Botsonic", providers.APIKeyHeader(botsonicAuthHeader, ""))
	if err != nil {
		return nil, err
	}
	forwarded, err := json.Marshal(map[string]string{"baseUrl": p.baseURL, "apiKey": secret})
	if err != nil {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The Botsonic Connection credential is invalid.")
	}
	req.Credentials = string(forwarded)

	return p.forward.Proxy(ctx, req)
}
