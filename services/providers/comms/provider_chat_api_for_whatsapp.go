package comms

import (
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

const chatAPIForWhatsappAPIOrigin = "https://api.chat-api.com"

type chatAPIForWhatsappCredential struct {
	Auth       providers.APIKeyAuth
	Secret     string
	InstanceID string
}

// chatAPIForWhatsappExecutor implements the Chat API for WhatsApp instance,
// chat, message and queue actions and the Chat API proxy.
type chatAPIForWhatsappExecutor struct {
	client  *http.Client
	baseURL string
}

func NewChatApiForWhatsappExecutor() *chatAPIForWhatsappExecutor {
	return &chatAPIForWhatsappExecutor{client: http.DefaultClient, baseURL: chatAPIForWhatsappAPIOrigin}
}

func (e *chatAPIForWhatsappExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	credential, err := readChatAPIForWhatsappCredential(req.Credentials)
	if err != nil {
		return nil, err
	}
	baseURL := e.instanceBaseURL(credential.InstanceID)
	switch req.ActionID {
	case "chat_api_for_whatsapp.test_api_key", "chat_api_for_whatsapp.get_status":
		return e.getStatus(ctx, credential, baseURL, false)
	case "chat_api_for_whatsapp.get_settings":
		payload, err := e.request(ctx, credential, baseURL, http.MethodGet, "/settings", nil, nil, false)
		if err != nil {
			return nil, err
		}
		root, err := chatAPIForWhatsappRecord(payload, "settings")
		if err != nil {
			return nil, err
		}

		return map[string]any{
			"webhookUrl":         chatAPIForWhatsappOptionalRawString(root["webhookUrl"]),
			"ackNotificationsOn": chatAPIForWhatsappOptionalBoolOrNil(root["ackNotificationsOn"]),
			"chatUpdateOn":       chatAPIForWhatsappOptionalBoolOrNil(root["chatUpdateOn"]),
			"videoUploadOn":      chatAPIForWhatsappOptionalBoolOrNil(root["videoUploadOn"]),
			"proxy":              chatAPIForWhatsappOptionalRawString(root["proxy"]),
			"raw":                root,
		}, nil
	case "chat_api_for_whatsapp.list_chats":
		payload, err := e.request(ctx, credential, baseURL, http.MethodGet, "/dialogs", nil, nil, false)
		if err != nil {
			return nil, err
		}
		root, err := chatAPIForWhatsappRecord(payload, "dialogs")
		if err != nil {
			return nil, err
		}
		items, err := chatAPIForWhatsappArray(root["dialogs"], "dialogs")
		if err != nil {
			return nil, err
		}
		chats := make([]any, 0, len(items))
		for index, item := range items {
			record, err := chatAPIForWhatsappRecord(item, fmt.Sprintf("dialogs[%d]", index))
			if err != nil {
				return nil, err
			}
			chat, err := chatAPIForWhatsappChat(record)
			if err != nil {
				return nil, err
			}
			chats = append(chats, chat)
		}

		return map[string]any{"chats": chats}, nil
	case "chat_api_for_whatsapp.list_messages":
		query := url.Values{}
		if lastMessageNumber, ok, err := providers.ProviderOptionalInt(req.Input, "lastMessageNumber"); err != nil {
			return nil, err
		} else if ok {
			query.Set("lastMessageNumber", strconv.Itoa(lastMessageNumber))
		}
		if last, ok := req.Input["last"].(bool); ok {
			query.Set("last", strconv.FormatBool(last))
		}
		if chatID := chatAPIForWhatsappOptionalString(req.Input["chatId"]); chatID != "" {
			query.Set("chatId", chatID)
		}
		payload, err := e.request(ctx, credential, baseURL, http.MethodGet, "/messages", query, nil, false)
		if err != nil {
			return nil, err
		}
		root, err := chatAPIForWhatsappRecord(payload, "messages")
		if err != nil {
			return nil, err
		}
		items, err := chatAPIForWhatsappArray(root["messages"], "messages")
		if err != nil {
			return nil, err
		}
		messages := make([]any, 0, len(items))
		for index, item := range items {
			record, err := chatAPIForWhatsappRecord(item, fmt.Sprintf("messages[%d]", index))
			if err != nil {
				return nil, err
			}
			message, err := chatAPIForWhatsappMessage(record)
			if err != nil {
				return nil, err
			}
			messages = append(messages, message)
		}
		out := map[string]any{"messages": messages}
		if lastMessageNumber, ok := chatAPIForWhatsappOptionalInteger(root["lastMessageNumber"]); ok {
			out["lastMessageNumber"] = lastMessageNumber
		}

		return out, nil
	case "chat_api_for_whatsapp.send_text_message":
		if err := chatAPIForWhatsappDestination(req.Input); err != nil {
			return nil, err
		}
		text, err := providers.ProviderInputString(req.Input, "text")
		if err != nil {
			return nil, err
		}
		body := chatAPIForWhatsappDestinationBody(req.Input)
		body["body"] = text
		payload, err := e.request(ctx, credential, baseURL, http.MethodPost, "/sendMessage", nil, body, false)
		if err != nil {
			return nil, err
		}

		return chatAPIForWhatsappSendStatus(payload)
	case "chat_api_for_whatsapp.send_file_by_url":
		if err := chatAPIForWhatsappDestination(req.Input); err != nil {
			return nil, err
		}
		fileURL, err := providers.ProviderInputString(req.Input, "fileUrl")
		if err != nil {
			return nil, err
		}
		filename, err := providers.ProviderInputString(req.Input, "filename")
		if err != nil {
			return nil, err
		}
		body := chatAPIForWhatsappDestinationBody(req.Input)
		body["body"] = fileURL
		body["filename"] = filename
		if caption := chatAPIForWhatsappOptionalString(req.Input["caption"]); caption != "" {
			body["caption"] = caption
		}
		payload, err := e.request(ctx, credential, baseURL, http.MethodPost, "/sendFile", nil, body, false)
		if err != nil {
			return nil, err
		}

		return chatAPIForWhatsappSendStatus(payload)
	case "chat_api_for_whatsapp.list_messages_queue":
		payload, err := e.request(ctx, credential, baseURL, http.MethodGet, "/showMessagesQueue", nil, nil, false)
		if err != nil {
			return nil, err
		}
		root, err := chatAPIForWhatsappRecord(payload, "message queue")
		if err != nil {
			return nil, err
		}
		total, err := chatAPIForWhatsappInteger(root["totalMessages"], "totalMessages")
		if err != nil {
			return nil, err
		}
		items, err := chatAPIForWhatsappArray(root["first100"], "first100")
		if err != nil {
			return nil, err
		}
		queued := make([]any, 0, len(items))
		for index, item := range items {
			record, err := chatAPIForWhatsappRecord(item, fmt.Sprintf("first100[%d]", index))
			if err != nil {
				return nil, err
			}
			message, err := chatAPIForWhatsappQueuedMessage(record)
			if err != nil {
				return nil, err
			}
			queued = append(queued, message)
		}

		return map[string]any{"totalMessages": total, "first100": queued}, nil
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
}

// QueryIdentity reads the instance status to prove the token and instance ID work.
func (e *chatAPIForWhatsappExecutor) QueryIdentity(ctx context.Context, credentials string) (string, error) {
	credential, err := readChatAPIForWhatsappCredential(credentials)
	if err != nil {
		return "", err
	}
	if _, err := e.getStatus(ctx, credential, e.instanceBaseURL(credential.InstanceID), true); err != nil {
		return "", err
	}

	return "chat_api_for_whatsapp:instance:" + credential.InstanceID, nil
}

func (e *chatAPIForWhatsappExecutor) instanceBaseURL(instanceID string) string {
	return strings.TrimRight(e.baseURL, "/") + "/instance" + url.PathEscape(instanceID) + "/"
}

func (e *chatAPIForWhatsappExecutor) getStatus(ctx context.Context, credential chatAPIForWhatsappCredential, baseURL string, validate bool) (map[string]any, error) {
	payload, err := e.request(ctx, credential, baseURL, http.MethodGet, "/status", nil, nil, validate)
	if err != nil {
		return nil, err
	}
	root, err := chatAPIForWhatsappRecord(payload, "status")
	if err != nil {
		return nil, err
	}
	accountStatus, err := chatAPIForWhatsappRawString(root["accountStatus"], "accountStatus")
	if err != nil {
		return nil, err
	}
	out := map[string]any{"accountStatus": accountStatus, "raw": root}
	if qrCode, ok := root["qrCode"].(string); ok {
		out["qrCode"] = qrCode
	}

	return out, nil
}

func (e *chatAPIForWhatsappExecutor) request(ctx context.Context, credential chatAPIForWhatsappCredential, baseURL, method, path string, query url.Values, body map[string]any, validate bool) (any, error) {
	target := strings.TrimRight(baseURL, "/") + "/" + strings.TrimPrefix(path, "/")
	values := url.Values{}
	for name, entries := range query {
		for _, entry := range entries {
			values.Add(name, entry)
		}
	}
	values.Set(credential.Auth.QueryName, credential.Auth.QueryValue)
	target += "?" + values.Encode()

	call := providers.ProviderCall{
		Method:  method,
		URL:     target,
		Headers: map[string]string{"accept": "application/json"},
	}
	if body != nil {
		call.Body = body
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, call)
	if err != nil {
		return nil, providers.ProviderRedactError(err, credential.Secret)
	}
	payload, parseErr := providers.ProviderJSONValue(raw)
	if status < 200 || status >= 300 {
		message := chatAPIForWhatsappErrorMessage(payload, raw)
		if validate && (status == http.StatusUnauthorized || status == http.StatusForbidden) {
			return nil, contract.Errorf(contract.ErrCredentialInvalid, "%s", providers.ProviderRedactKey(message, credential.Secret))
		}

		return nil, providers.ProviderStatusError(chatAPIForWhatsappErrorStatus(status), providers.ProviderRedactKey(message, credential.Secret))
	}
	if parseErr != nil || payload == nil {
		return nil, contract.Errorf(contract.ErrProviderRequest, "empty Chat API response body")
	}

	return payload, nil
}

func chatAPIForWhatsappErrorStatus(status int) int {
	switch status {
	case http.StatusPaymentRequired, http.StatusTooManyRequests:
		return http.StatusTooManyRequests
	case http.StatusBadRequest, http.StatusForbidden, http.StatusNotFound:
		return http.StatusBadRequest
	default:
		return status
	}
}

func chatAPIForWhatsappErrorMessage(payload any, raw []byte) string {
	if text, ok := payload.(string); ok && strings.TrimSpace(text) != "" {
		return strings.TrimSpace(text)
	}
	if record, ok := payload.(map[string]any); ok {
		for _, name := range []string{"error", "message"} {
			if text, ok := record[name].(string); ok && strings.TrimSpace(text) != "" {
				return strings.TrimSpace(text)
			}
		}
	}
	if text := strings.TrimSpace(string(raw)); text != "" {
		return text
	}

	return "Chat API request failed"
}

func readChatAPIForWhatsappCredential(credentials string) (chatAPIForWhatsappCredential, error) {
	auth, secret, err := providers.ResolveAPIKeySecret(credentials, "Chat API for WhatsApp", providers.APIKeyQuery("token"))
	if err != nil {
		return chatAPIForWhatsappCredential{}, err
	}
	var extra struct {
		InstanceID string `json:"instanceId"`
	}
	if err := json.Unmarshal([]byte(credentials), &extra); err != nil {
		return chatAPIForWhatsappCredential{}, contract.Errorf(contract.ErrCredentialInvalid, "The Chat API for WhatsApp Connection credential must be JSON with an apiKey.")
	}
	instanceID := strings.TrimSpace(extra.InstanceID)
	if instanceID == "" {
		return chatAPIForWhatsappCredential{}, contract.Errorf(contract.ErrCredentialInvalid, "The Chat API for WhatsApp Connection credential needs instanceId.")
	}
	numeric, err := strconv.Atoi(instanceID)
	if err != nil || numeric <= 0 {
		return chatAPIForWhatsappCredential{}, contract.Errorf(contract.ErrCredentialInvalid, "The Chat API for WhatsApp Connection instanceId must be a positive integer.")
	}

	return chatAPIForWhatsappCredential{Auth: auth, Secret: secret, InstanceID: instanceID}, nil
}

func chatAPIForWhatsappRecord(value any, label string) (map[string]any, error) {
	record, ok := value.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Chat API response is invalid: %s must be an object", label)
	}

	return record, nil
}

func chatAPIForWhatsappArray(value any, label string) ([]any, error) {
	items, ok := value.([]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Chat API response is invalid: %s is required", label)
	}

	return items, nil
}

func chatAPIForWhatsappRawString(value any, label string) (string, error) {
	text, ok := value.(string)
	if !ok {
		return "", contract.Errorf(contract.ErrProviderRequest, "Chat API response is invalid: %s must be a string", label)
	}

	return text, nil
}

func chatAPIForWhatsappOptionalRawString(value any) any {
	if text, ok := value.(string); ok {
		return text
	}

	return nil
}

func chatAPIForWhatsappOptionalBoolOrNil(value any) any {
	if flag, ok := value.(bool); ok {
		return flag
	}

	return nil
}

func chatAPIForWhatsappOptionalString(value any) string {
	text, ok := value.(string)
	if !ok {
		return ""
	}

	return strings.TrimSpace(text)
}

func chatAPIForWhatsappInteger(value any, label string) (int64, error) {
	switch number := value.(type) {
	case float64:
		if number == float64(int64(number)) {
			return int64(number), nil
		}
	case int:
		return int64(number), nil
	case int64:
		return number, nil
	case string:
		if parsed, err := strconv.ParseInt(strings.TrimSpace(number), 10, 64); err == nil {
			return parsed, nil
		}
	}

	return 0, contract.Errorf(contract.ErrProviderRequest, "Chat API response is invalid: %s must be an integer", label)
}

func chatAPIForWhatsappOptionalInteger(value any) (int64, bool) {
	if value == nil || value == "" {
		return 0, false
	}
	parsed, err := chatAPIForWhatsappInteger(value, "value")
	if err != nil {
		return 0, false
	}

	return parsed, true
}

func chatAPIForWhatsappChat(record map[string]any) (map[string]any, error) {
	id, err := chatAPIForWhatsappRawString(record["id"], "id")
	if err != nil {
		return nil, err
	}
	name, err := chatAPIForWhatsappRawString(record["name"], "name")
	if err != nil {
		return nil, err
	}
	out := map[string]any{"id": id, "name": name, "raw": record}
	if image, ok := record["image"].(string); ok {
		out["image"] = image
	}

	return out, nil
}

func chatAPIForWhatsappMessage(record map[string]any) (map[string]any, error) {
	id, err := chatAPIForWhatsappRawString(record["id"], "id")
	if err != nil {
		return nil, err
	}
	body, err := chatAPIForWhatsappRawString(record["body"], "body")
	if err != nil {
		return nil, err
	}
	messageType, err := chatAPIForWhatsappRawString(record["type"], "type")
	if err != nil {
		return nil, err
	}
	fromMe, ok := record["fromMe"].(bool)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Chat API response is invalid: fromMe must be a boolean")
	}
	time, err := chatAPIForWhatsappInteger(record["time"], "time")
	if err != nil {
		return nil, err
	}
	chatID, err := chatAPIForWhatsappRawString(record["chatId"], "chatId")
	if err != nil {
		return nil, err
	}
	messageNumber, err := chatAPIForWhatsappInteger(record["messageNumber"], "messageNumber")
	if err != nil {
		return nil, err
	}
	out := map[string]any{
		"id":            id,
		"body":          body,
		"type":          messageType,
		"fromMe":        fromMe,
		"time":          time,
		"chatId":        chatID,
		"messageNumber": messageNumber,
		"raw":           record,
	}
	if senderName, ok := record["senderName"].(string); ok {
		out["senderName"] = senderName
	}
	if author, ok := record["author"].(string); ok {
		out["author"] = author
	}

	return out, nil
}

func chatAPIForWhatsappQueuedMessage(record map[string]any) (map[string]any, error) {
	id, err := chatAPIForWhatsappInteger(record["id"], "id")
	if err != nil {
		return nil, err
	}
	body, err := chatAPIForWhatsappRawString(record["body"], "body")
	if err != nil {
		return nil, err
	}
	messageType, err := chatAPIForWhatsappRawString(record["type"], "type")
	if err != nil {
		return nil, err
	}
	metadata, ok := record["metadata"].(map[string]any)
	if !ok {
		metadata = map[string]any{}
	}
	out := map[string]any{"id": id, "body": body, "type": messageType, "metadata": metadata, "raw": record}
	if lastTry, ok := chatAPIForWhatsappOptionalInteger(record["last_try"]); ok {
		out["lastTry"] = lastTry
	}

	return out, nil
}

func chatAPIForWhatsappSendStatus(payload any) (map[string]any, error) {
	root, err := chatAPIForWhatsappRecord(payload, "send response")
	if err != nil {
		return nil, err
	}
	sent, ok := root["sent"].(bool)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Chat API response is invalid: sent must be a boolean")
	}
	out := map[string]any{"sent": sent, "raw": root}
	if id, ok := root["id"].(string); ok {
		out["id"] = id
	}
	if message, ok := root["message"].(string); ok {
		out["message"] = message
	}

	return out, nil
}

func chatAPIForWhatsappDestination(input map[string]any) error {
	chatID := chatAPIForWhatsappOptionalString(input["chatId"])
	phone := chatAPIForWhatsappOptionalString(input["phone"])
	if (chatID != "" && phone != "") || (chatID == "" && phone == "") {
		return contract.Errorf(contract.ErrInvalidInput, "exactly one of chatId or phone is required")
	}

	return nil
}

func chatAPIForWhatsappDestinationBody(input map[string]any) map[string]any {
	body := map[string]any{}
	if chatID := chatAPIForWhatsappOptionalString(input["chatId"]); chatID != "" {
		body["chatId"] = chatID
	}
	if phone := chatAPIForWhatsappOptionalString(input["phone"]); phone != "" {
		body["phone"] = phone
	}

	return body
}

type chatAPIForWhatsappProxy struct {
	executor *chatAPIForWhatsappExecutor
}

func NewChatApiForWhatsappProxy() *chatAPIForWhatsappProxy {
	return &chatAPIForWhatsappProxy{executor: NewChatApiForWhatsappExecutor()}
}

// Proxy forwards a caller request to the instance API with the token query parameter.
func (p *chatAPIForWhatsappProxy) Proxy(ctx context.Context, req contract.ProxyRequest) (*contract.ProxyResponse, error) {
	credential, err := readChatAPIForWhatsappCredential(req.Credentials)
	if err != nil {
		return nil, err
	}
	if req.Query == nil {
		req.Query = map[string][]string{}
	}
	req.Query[credential.Auth.QueryName] = []string{credential.Auth.QueryValue}
	forwarded, err := json.Marshal(map[string]string{
		"baseUrl": p.executor.instanceBaseURL(credential.InstanceID),
		"apiKey":  credential.Secret,
	})
	if err != nil {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The Chat API for WhatsApp Connection credential is invalid.")
	}
	req.Credentials = string(forwarded)
	forward := &providers.HTTPProxyExecutor{
		MaxResponseBytes: contract.DefaultProxyMaxResponseBytes,
		Headers:          func(string) map[string]string { return nil },
	}

	return forward.Proxy(ctx, req)
}
