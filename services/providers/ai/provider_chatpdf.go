package ai

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const chatpdfAPIBaseURL = "https://api.chatpdf.com/v1"

// chatpdfExecutor implements the ChatPDF source and chat actions.
type chatpdfExecutor struct {
	client  *http.Client
	baseURL string
}

func NewChatpdfExecutor() *chatpdfExecutor {
	return &chatpdfExecutor{client: http.DefaultClient, baseURL: chatpdfAPIBaseURL}
}

func (e *chatpdfExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	switch req.ActionID {
	case "chatpdf.add_source_url":
		return e.addSourceURL(ctx, req)
	case "chatpdf.chat":
		return e.chat(ctx, req)
	case "chatpdf.delete_sources":
		return e.deleteSources(ctx, req)
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
}

func (e *chatpdfExecutor) addSourceURL(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	sourceURL, err := providers.ProviderInputString(req.Input, "url")
	if err != nil {
		return nil, err
	}
	payload, err := e.request(ctx, req, "/sources/add-url", map[string]any{"url": sourceURL})
	if err != nil {
		return nil, err
	}
	record, err := chatpdfObject(payload, "ChatPDF add source response must be an object")
	if err != nil {
		return nil, err
	}
	sourceID, err := chatpdfString(record["sourceId"], "ChatPDF add source response requires sourceId")
	if err != nil {
		return nil, err
	}

	return map[string]any{"sourceId": sourceID}, nil
}

func (e *chatpdfExecutor) chat(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	sourceID, err := providers.ProviderInputString(req.Input, "sourceId")
	if err != nil {
		return nil, err
	}
	messages, ok := req.Input["messages"].([]any)
	if !ok || len(messages) == 0 || len(messages) > 6 {
		return nil, contract.Errorf(contract.ErrInvalidInput, "messages must be an array of 1 to 6 messages.")
	}
	body := map[string]any{"sourceId": sourceID, "messages": messages}
	if raw, present := req.Input["referenceSources"]; present && raw != nil {
		referenceSources, ok := raw.(bool)
		if !ok {
			return nil, contract.Errorf(contract.ErrInvalidInput, "referenceSources must be a boolean.")
		}
		body["referenceSources"] = referenceSources
	}

	payload, err := e.request(ctx, req, "/chats/message", body)
	if err != nil {
		return nil, err
	}
	record, err := chatpdfObject(payload, "ChatPDF chat response must be an object")
	if err != nil {
		return nil, err
	}
	content, err := chatpdfString(record["content"], "ChatPDF chat response requires content")
	if err != nil {
		return nil, err
	}
	out := map[string]any{"content": content}
	if references, present := record["references"]; present {
		out["references"] = references
	}

	return out, nil
}

func (e *chatpdfExecutor) deleteSources(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	raw, ok := req.Input["sources"].([]any)
	if !ok || len(raw) == 0 {
		return nil, contract.Errorf(contract.ErrInvalidInput, "sources must be a non-empty array.")
	}
	sources := make([]string, 0, len(raw))
	for _, value := range raw {
		text, ok := value.(string)
		if !ok || strings.TrimSpace(text) == "" {
			return nil, contract.Errorf(contract.ErrInvalidInput, "sources must contain non-empty strings.")
		}
		sources = append(sources, text)
	}
	if _, err := e.request(ctx, req, "/sources/delete", map[string]any{"sources": sources}); err != nil {
		return nil, err
	}

	return map[string]any{"deletedSources": sources}, nil
}

func (e *chatpdfExecutor) request(ctx context.Context, req contract.ExecuteRequest, path string, body map[string]any) (any, error) {
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "ChatPDF", providers.APIKeyHeader("x-api-key", ""))
	if err != nil {
		return nil, err
	}

	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  http.MethodPost,
		URL:     strings.TrimRight(e.baseURL, "/") + path,
		Body:    body,
		Headers: map[string]string{auth.HeaderName: auth.HeaderValue},
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}

	payload, payloadErr := chatpdfPayload(raw, status)
	if status < 200 || status >= 300 {
		message := providers.ProviderRedactKey(chatpdfErrorMessage(payload, status), secret)
		return nil, chatpdfStatusError(status, message)
	}
	if payloadErr != nil {
		return nil, providers.ProviderRedactError(payloadErr, secret)
	}

	return payload, nil
}

func chatpdfPayload(raw []byte, status int) (any, error) {
	if len(raw) == 0 {
		return nil, nil
	}
	var payload any
	if err := json.Unmarshal(raw, &payload); err != nil {
		if status < 200 || status >= 300 {
			return string(raw), nil
		}
		return nil, contract.Errorf(contract.ErrProviderRequest, "ChatPDF returned invalid JSON.")
	}

	return payload, nil
}

func chatpdfErrorMessage(payload any, status int) string {
	switch typed := payload.(type) {
	case string:
		if strings.TrimSpace(typed) != "" {
			return typed
		}
	case map[string]any:
		for _, field := range []string{"message", "error"} {
			if text, ok := typed[field].(string); ok && strings.TrimSpace(text) != "" {
				return text
			}
		}
	}
	if message := http.StatusText(status); message != "" {
		return message
	}

	return fmt.Sprintf("ChatPDF request failed with HTTP %d", status)
}

func chatpdfStatusError(status int, message string) error {
	switch status {
	case http.StatusBadRequest, http.StatusNotFound, http.StatusUnprocessableEntity:
		return contract.Errorf(contract.ErrInvalidInput, "%s", message)
	default:
		return providers.ProviderStatusError(status, message)
	}
}

func chatpdfObject(payload any, message string) (map[string]any, error) {
	record, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "%s", message)
	}

	return record, nil
}

func chatpdfString(value any, message string) (string, error) {
	text, ok := value.(string)
	if !ok || text == "" {
		return "", contract.Errorf(contract.ErrProviderRequest, "%s", message)
	}

	return text, nil
}

// chatpdfProxy forwards caller requests to the ChatPDF API with the stored
// x-api-key header.
type chatpdfProxy struct {
	forward *providers.HTTPProxyExecutor
	baseURL string
}

func NewChatpdfProxy() *chatpdfProxy {
	return &chatpdfProxy{
		forward: &providers.HTTPProxyExecutor{
			MaxResponseBytes: contract.DefaultProxyMaxResponseBytes,
			Authorize:        func(apiKey string) (string, string) { return "x-api-key", apiKey },
		},
		baseURL: chatpdfAPIBaseURL,
	}
}

func (p *chatpdfProxy) Proxy(ctx context.Context, req contract.ProxyRequest) (*contract.ProxyResponse, error) {
	apiKey, err := providers.ParseAPIKeyCredential(req.Credentials, "ChatPDF")
	if err != nil {
		return nil, err
	}
	forwarded, err := json.Marshal(map[string]string{"baseUrl": p.baseURL, "apiKey": apiKey})
	if err != nil {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The ChatPDF Connection credential is invalid.")
	}
	req.Credentials = string(forwarded)

	return p.forward.Proxy(ctx, req)
}
