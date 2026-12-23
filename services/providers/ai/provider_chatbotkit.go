package ai

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const chatbotkitAPIBaseURL = "https://api.chatbotkit.com/api/v1"

// chatbotkitExecutor implements the ChatBotKit resource actions.
type chatbotkitExecutor struct {
	client  *http.Client
	baseURL string
}

func NewChatbotkitExecutor() *chatbotkitExecutor {
	return &chatbotkitExecutor{client: http.DefaultClient, baseURL: chatbotkitAPIBaseURL}
}

func (e *chatbotkitExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	call, err := chatbotkitRequestFor(req.Input, req.ActionID)
	if err != nil {
		return nil, err
	}
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "ChatBotKit", providers.APIKeyHeader("Authorization", "Bearer "))
	if err != nil {
		return nil, err
	}

	return e.request(ctx, auth, secret, call)
}

type chatbotkitCall struct {
	method string
	path   string
	query  url.Values
	body   map[string]any
}

func chatbotkitRequestFor(input map[string]any, actionID string) (chatbotkitCall, error) {
	switch actionID {
	case "chatbotkit.fetch_usage":
		return chatbotkitCall{method: http.MethodGet, path: "/usage/fetch"}, nil
	case "chatbotkit.list_bots":
		return chatbotkitListCall(input, "/bot/list")
	case "chatbotkit.fetch_bot":
		return chatbotkitGetResource(input, "botId", "/bot/", "/fetch")
	case "chatbotkit.create_bot":
		return chatbotkitPostCall(input, "/bot/create"), nil
	case "chatbotkit.update_bot":
		return chatbotkitPostResource(input, "botId", "/bot/", "/update")
	case "chatbotkit.list_conversations":
		return chatbotkitListCall(input, "/conversation/list")
	case "chatbotkit.fetch_conversation":
		return chatbotkitGetResource(input, "conversationId", "/conversation/", "/fetch")
	case "chatbotkit.create_conversation":
		return chatbotkitPostCall(input, "/conversation/create"), nil
	case "chatbotkit.list_conversation_messages":
		return chatbotkitListResource(input, "conversationId", "/conversation/", "/message/list")
	case "chatbotkit.create_conversation_message":
		return chatbotkitPostResource(input, "conversationId", "/conversation/", "/message/create")
	case "chatbotkit.complete_conversation":
		return chatbotkitPostResource(input, "conversationId", "/conversation/", "/complete")
	case "chatbotkit.list_datasets":
		return chatbotkitListCall(input, "/dataset/list")
	case "chatbotkit.fetch_dataset":
		return chatbotkitGetResource(input, "datasetId", "/dataset/", "/fetch")
	case "chatbotkit.create_dataset":
		return chatbotkitPostCall(input, "/dataset/create"), nil
	case "chatbotkit.update_dataset":
		return chatbotkitPostResource(input, "datasetId", "/dataset/", "/update")
	case "chatbotkit.list_dataset_records":
		return chatbotkitListResource(input, "datasetId", "/dataset/", "/record/list")
	case "chatbotkit.create_dataset_record":
		return chatbotkitPostResource(input, "datasetId", "/dataset/", "/record/create")
	case "chatbotkit.search_dataset":
		return chatbotkitPostResource(input, "datasetId", "/dataset/", "/search")
	case "chatbotkit.list_files":
		return chatbotkitListCall(input, "/file/list")
	case "chatbotkit.fetch_file":
		return chatbotkitGetResource(input, "fileId", "/file/", "/fetch")
	case "chatbotkit.create_file":
		return chatbotkitPostCall(input, "/file/create"), nil
	case "chatbotkit.upload_file":
		return chatbotkitPostResource(input, "fileId", "/file/", "/upload")
	case "chatbotkit.download_file":
		return chatbotkitGetResource(input, "fileId", "/file/", "/download")
	case "chatbotkit.sync_file":
		return chatbotkitPostResource(input, "fileId", "/file/", "/sync")
	case "chatbotkit.list_dataset_files":
		return chatbotkitListResource(input, "datasetId", "/dataset/", "/file/list")
	case "chatbotkit.attach_dataset_file":
		return chatbotkitDatasetFileCall(input, "/attach")
	case "chatbotkit.detach_dataset_file":
		return chatbotkitDatasetFileCall(input, "/detach")
	default:
		return chatbotkitCall{}, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", actionID)
	}
}

func chatbotkitGetResource(input map[string]any, field, prefix, suffix string) (chatbotkitCall, error) {
	id, err := providers.ProviderInputString(input, field)
	if err != nil {
		return chatbotkitCall{}, err
	}

	return chatbotkitCall{method: http.MethodGet, path: prefix + providers.JSEncode(id) + suffix}, nil
}

func chatbotkitListCall(input map[string]any, path string) (chatbotkitCall, error) {
	query, err := chatbotkitListQuery(input)
	if err != nil {
		return chatbotkitCall{}, err
	}

	return chatbotkitCall{method: http.MethodGet, path: path, query: query}, nil
}

func chatbotkitListResource(input map[string]any, field, prefix, suffix string) (chatbotkitCall, error) {
	id, err := providers.ProviderInputString(input, field)
	if err != nil {
		return chatbotkitCall{}, err
	}
	query, err := chatbotkitListQuery(input)
	if err != nil {
		return chatbotkitCall{}, err
	}

	return chatbotkitCall{method: http.MethodGet, path: prefix + providers.JSEncode(id) + suffix, query: query}, nil
}

func chatbotkitPostCall(input map[string]any, path string) chatbotkitCall {
	return chatbotkitCall{method: http.MethodPost, path: path, body: chatbotkitBody(input)}
}

func chatbotkitPostResource(input map[string]any, field, prefix, suffix string) (chatbotkitCall, error) {
	id, err := providers.ProviderInputString(input, field)
	if err != nil {
		return chatbotkitCall{}, err
	}

	return chatbotkitCall{
		method: http.MethodPost,
		path:   prefix + providers.JSEncode(id) + suffix,
		body:   chatbotkitBody(input, field),
	}, nil
}

func chatbotkitDatasetFileCall(input map[string]any, suffix string) (chatbotkitCall, error) {
	datasetID, err := providers.ProviderInputString(input, "datasetId")
	if err != nil {
		return chatbotkitCall{}, err
	}
	fileID, err := providers.ProviderInputString(input, "fileId")
	if err != nil {
		return chatbotkitCall{}, err
	}

	return chatbotkitCall{
		method: http.MethodPost,
		path:   "/dataset/" + providers.JSEncode(datasetID) + "/file/" + providers.JSEncode(fileID) + suffix,
		body:   chatbotkitBody(input, "datasetId", "fileId"),
	}, nil
}

// chatbotkitBody copies the loose provider input, dropping the path fields the
// URL already carries.
func chatbotkitBody(input map[string]any, omit ...string) map[string]any {
	body := make(map[string]any, len(input))
	for key, value := range input {
		body[key] = value
	}
	for _, key := range omit {
		delete(body, key)
	}

	return body
}

func chatbotkitListQuery(input map[string]any) (url.Values, error) {
	query := url.Values{}
	take, present, err := providers.ProviderOptionalInt(input, "take")
	if err != nil {
		return nil, err
	}
	if present {
		if take <= 0 {
			return nil, contract.Errorf(contract.ErrInvalidInput, "take must be a positive integer.")
		}
		query.Set("take", strconv.Itoa(take))
	}
	if cursor := providers.ProviderOptionalString(input, "cursor"); cursor != "" {
		query.Set("cursor", cursor)
	}
	if order := providers.ProviderOptionalString(input, "order"); order != "" {
		if order != "asc" && order != "desc" {
			return nil, contract.Errorf(contract.ErrInvalidInput, "order must be asc or desc.")
		}
		query.Set("order", order)
	}
	if raw, present := input["meta"]; present && raw != nil {
		meta, ok := raw.(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrInvalidInput, "meta must be an object.")
		}
		for key, value := range meta {
			text, ok := value.(string)
			if !ok {
				return nil, contract.Errorf(contract.ErrInvalidInput, "meta.%s must be a string.", key)
			}
			if text == "" {
				continue
			}
			query.Set("meta["+key+"]", text)
		}
	}

	return query, nil
}

func (e *chatbotkitExecutor) request(ctx context.Context, auth providers.APIKeyAuth, secret string, call chatbotkitCall) (any, error) {
	target := strings.TrimRight(e.baseURL, "/") + call.path
	if len(call.query) > 0 {
		target += "?" + call.query.Encode()
	}

	headers := map[string]string{auth.HeaderName: auth.HeaderValue}
	var body any
	if call.body != nil {
		headers["content-type"] = "application/json"
		body = call.body
	}

	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  call.method,
		URL:     target,
		Body:    body,
		Headers: headers,
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	payload, payloadErr := chatbotkitPayload(raw, status)
	if status < 200 || status >= 300 {
		message := providers.ProviderRedactKey(chatbotkitErrorMessage(payload, status), secret)
		return nil, providers.ProviderStatusError(status, message)
	}
	if payloadErr != nil {
		return nil, providers.ProviderRedactError(payloadErr, secret)
	}

	return payload, nil
}

func chatbotkitPayload(raw []byte, status int) (any, error) {
	if len(bytes.TrimSpace(raw)) == 0 {
		return nil, nil
	}
	var payload any
	if err := json.Unmarshal(raw, &payload); err != nil {
		if status < 200 || status >= 300 {
			return strings.TrimSpace(string(raw)), nil
		}
		return nil, contract.Errorf(contract.ErrProviderRequest, "ChatBotKit returned invalid JSON.")
	}

	return payload, nil
}

func chatbotkitErrorMessage(payload any, status int) string {
	if record, ok := payload.(map[string]any); ok {
		for _, field := range []string{"message", "error"} {
			if text, ok := record[field].(string); ok && strings.TrimSpace(text) != "" {
				return text
			}
		}
	}
	if message := http.StatusText(status); message != "" {
		return message
	}

	return fmt.Sprintf("ChatBotKit request failed with HTTP %d", status)
}

// chatbotkitProxy forwards caller requests to the ChatBotKit API with the
// stored bearer key.
type chatbotkitProxy struct {
	forward *providers.HTTPProxyExecutor
	baseURL string
}

func NewChatbotkitProxy() *chatbotkitProxy {
	return &chatbotkitProxy{
		forward: &providers.HTTPProxyExecutor{
			MaxResponseBytes: contract.DefaultProxyMaxResponseBytes,
			Authorize:        func(apiKey string) (string, string) { return "authorization", "Bearer " + apiKey },
		},
		baseURL: chatbotkitAPIBaseURL,
	}
}

func (p *chatbotkitProxy) Proxy(ctx context.Context, req contract.ProxyRequest) (*contract.ProxyResponse, error) {
	apiKey, err := providers.ParseAPIKeyCredential(req.Credentials, "ChatBotKit")
	if err != nil {
		return nil, err
	}
	forwarded, err := json.Marshal(map[string]string{"baseUrl": p.baseURL, "apiKey": apiKey})
	if err != nil {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The ChatBotKit Connection credential is invalid.")
	}
	req.Credentials = string(forwarded)

	return p.forward.Proxy(ctx, req)
}
