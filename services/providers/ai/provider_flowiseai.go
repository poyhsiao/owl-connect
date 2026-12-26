package ai

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

type flowiseaiCredential struct {
	BaseURL     string `json:"baseUrl"`
	ChatflowID  string `json:"chatflowId"`
	MetadataRaw struct {
		ChatflowID string `json:"chatflowId"`
	} `json:"metadata"`
}

type flowiseaiExecutor struct {
	client              *http.Client
	allowPrivateNetwork bool
	baseURL             string
}

func NewFlowiseAIExecutor() *flowiseaiExecutor {
	return &flowiseaiExecutor{client: http.DefaultClient, allowPrivateNetwork: providers.AllowPrivateNetwork()}
}

func (e *flowiseaiExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	_, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "FlowiseAI", providers.APIKeyHeader("Authorization", "Bearer "))
	if err != nil {
		return nil, err
	}
	var credential flowiseaiCredential
	if err := json.Unmarshal([]byte(req.Credentials), &credential); err != nil {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The FlowiseAI Connection credential must be JSON with baseUrl.")
	}
	baseURL, err := flowiseaiBaseURL(credential.BaseURL, e.allowPrivateNetwork)
	if err != nil {
		return nil, err
	}
	if e.baseURL != "" {
		baseURL = e.baseURL
	}
	chatflowID := credential.ChatflowID
	if chatflowID == "" {
		chatflowID = credential.MetadataRaw.ChatflowID
	}

	switch req.ActionID {
	case "flowiseai.get_chatflow":
		payload, err := e.request(ctx, baseURL, "/chatflows/apikey/"+providers.JSEncode(secret), secret, http.MethodGet, nil)
		if err != nil {
			return nil, err
		}
		object, ok := payload.(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "FlowiseAI returned an invalid chatflow response.")
		}
		return map[string]any{"chatflow": flowiseaiNormalizeChatflow(object)}, nil
	case "flowiseai.send_message":
		body, err := flowiseaiSendMessageBody(req.Input)
		if err != nil {
			return nil, err
		}
		if chatflowID == "" {
			payload, err := e.request(ctx, baseURL, "/chatflows/apikey/"+providers.JSEncode(secret), secret, http.MethodGet, nil)
			if err != nil {
				return nil, err
			}
			if object, ok := payload.(map[string]any); ok {
				if id, ok := object["id"].(string); ok {
					chatflowID = id
				}
			}
		}
		if chatflowID == "" {
			return nil, contract.Errorf(contract.ErrCredentialInvalid, "The FlowiseAI Connection credential needs a chatflowId or baseUrl validation metadata.")
		}
		payload, err := e.request(ctx, baseURL, "/prediction/"+providers.JSEncode(chatflowID), secret, http.MethodPost, body)
		if err != nil {
			return nil, err
		}
		object, ok := payload.(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "FlowiseAI returned an invalid prediction response.")
		}
		return flowiseaiNormalizePrediction(object), nil
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
}

func (e *flowiseaiExecutor) request(ctx context.Context, baseURL, path, secret, method string, body any) (any, error) {
	client := *e.client
	previousRedirect := client.CheckRedirect
	client.CheckRedirect = func(request *http.Request, via []*http.Request) error {
		if len(via) >= 10 {
			return errors.New("stopped after 10 redirects")
		}
		if previousRedirect != nil {
			if err := previousRedirect(request, via); err != nil {
				return err
			}
		}
		if !e.allowPrivateNetwork {
			return providers.CheckPublicProviderTarget(request.URL.Hostname())
		}

		return nil
	}

	raw, status, err := providers.DoProviderCall(ctx, &client, providers.ProviderCall{
		Method:  method,
		URL:     strings.TrimRight(baseURL, "/") + path,
		Headers: map[string]string{"Authorization": "Bearer " + secret},
		Body:    body,
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	payload, decodeErr := providers.ProviderJSONValue(raw)
	if status < 200 || status >= 300 {
		message := flowiseaiErrorMessage(payload)
		if message == "" {
			message = "FlowiseAI request failed with status " + strconv.Itoa(status)
		}
		return nil, providers.ProviderStatusError(status, providers.ProviderRedactKey(message, secret))
	}
	if decodeErr != nil {
		return nil, providers.ProviderRedactError(decodeErr, secret)
	}
	if payload == nil {
		return map[string]any{}, nil
	}

	return payload, nil
}

func flowiseaiBaseURL(raw string, allowPrivateNetwork bool) (string, error) {
	value := strings.TrimSpace(raw)
	if value == "" {
		return "", contract.Errorf(contract.ErrInvalidInput, "baseUrl is required.")
	}
	parsed, err := url.Parse(value)
	if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" {
		return "", contract.Errorf(contract.ErrInvalidInput, "baseUrl must be an absolute HTTP or HTTPS URL.")
	}
	if parsed.User != nil || parsed.RawQuery != "" || parsed.Fragment != "" {
		return "", contract.Errorf(contract.ErrInvalidInput, "baseUrl must be a clean API root URL.")
	}
	if !allowPrivateNetwork {
		if err := providers.CheckPublicProviderTarget(parsed.Hostname()); err != nil {
			return "", contract.Errorf(contract.ErrInvalidInput, "baseUrl must not target a private address.")
		}
	}
	parsed.Path = strings.TrimRight(parsed.Path, "/")

	return parsed.String(), nil
}

func flowiseaiSendMessageBody(input map[string]any) (map[string]any, error) {
	if input["question"] == nil && input["form"] == nil && input["humanInput"] == nil {
		return nil, contract.Errorf(contract.ErrInvalidInput, "Provide at least one of question, form, or humanInput.")
	}
	body := map[string]any{}
	if question, ok := input["question"].(string); ok && question != "" {
		body["question"] = question
	}
	if form, ok := input["form"].(map[string]any); ok {
		body["form"] = form
	}
	if config, ok := input["overrideConfig"].(map[string]any); ok {
		body["overrideConfig"] = config
	}
	if history, ok := input["history"].([]any); ok {
		items := make([]map[string]any, 0, len(history))
		for _, entry := range history {
			object, ok := entry.(map[string]any)
			if !ok {
				return nil, contract.Errorf(contract.ErrInvalidInput, "history entries must be objects.")
			}
			role, _ := object["role"].(string)
			if role != "apiMessage" && role != "userMessage" {
				return nil, contract.Errorf(contract.ErrInvalidInput, "history role must be apiMessage or userMessage.")
			}
			content, _ := object["content"].(string)
			items = append(items, map[string]any{"role": role, "content": content})
		}
		body["history"] = items
	}
	if human, ok := input["humanInput"].(map[string]any); ok {
		kind, _ := human["type"].(string)
		if kind != "proceed" && kind != "reject" {
			return nil, contract.Errorf(contract.ErrInvalidInput, "humanInput.type must be proceed or reject.")
		}
		entry := map[string]any{"type": kind}
		if feedback, ok := human["feedback"].(string); ok && feedback != "" {
			entry["feedback"] = feedback
		}
		body["humanInput"] = entry
	}

	return body, nil
}

func flowiseaiNormalizeChatflow(record map[string]any) map[string]any {
	out := map[string]any{}
	strFields := []string{"id", "name", "flowData", "chatbotConfig", "apiConfig", "analytic", "speechToText", "createdDate", "updatedDate"}
	for _, key := range strFields {
		if value, ok := record[key].(string); ok {
			out[key] = value
		}
	}
	for _, key := range []string{"deployed", "isPublic"} {
		if value, ok := record[key].(bool); ok {
			out[key] = value
		}
	}
	if value, ok := record["apikeyid"]; ok && value != nil {
		if text, ok := value.(string); ok && text != "" {
			out["apiKeyId"] = text
		} else {
			out["apiKeyId"] = nil
		}
	}
	if value, ok := record["category"]; ok && value != nil {
		out["category"] = value
	}
	if kind, ok := record["type"].(string); ok && (kind == "CHATFLOW" || kind == "MULTIAGENT") {
		out["type"] = kind
	}

	return out
}

func flowiseaiNormalizePrediction(record map[string]any) map[string]any {
	out := map[string]any{"text": "", "json": nil, "question": nil, "chatId": nil, "chatMessageId": nil, "sessionId": nil, "memoryType": nil, "sourceDocuments": nil, "usedTools": nil}
	if text, ok := record["text"].(string); ok {
		out["text"] = text
	}
	if jsonValue, ok := record["json"].(map[string]any); ok {
		out["json"] = jsonValue
	}
	for _, key := range []string{"question", "chatId", "chatMessageId", "sessionId", "memoryType"} {
		if value, ok := record[key].(string); ok && strings.TrimSpace(value) != "" {
			out[key] = strings.TrimSpace(value)
		}
	}
	if list, ok := record["sourceDocuments"].([]any); ok {
		docs := make([]any, 0, len(list))
		for _, item := range list {
			object, ok := item.(map[string]any)
			if !ok {
				docs = append(docs, map[string]any{"pageContent": "", "metadata": map[string]any{}})
				continue
			}
			metadata := map[string]string{}
			if raw, ok := object["metadata"].(map[string]any); ok {
				for key, value := range raw {
					metadata[key] = fmt.Sprint(value)
				}
			}
			page, _ := object["pageContent"].(string)
			docs = append(docs, map[string]any{"pageContent": page, "metadata": metadata})
		}
		out["sourceDocuments"] = docs
	}
	if list, ok := record["usedTools"].([]any); ok {
		tools := make([]any, 0, len(list))
		for _, item := range list {
			object, ok := item.(map[string]any)
			if !ok {
				object = map[string]any{}
			}
			tool, _ := object["tool"].(string)
			toolInput, _ := object["toolInput"].(map[string]any)
			if toolInput == nil {
				toolInput = map[string]any{}
			}
			toolOutput, _ := object["toolOutput"].(string)
			tools = append(tools, map[string]any{"tool": tool, "toolInput": toolInput, "toolOutput": toolOutput})
		}
		out["usedTools"] = tools
	}

	return out
}

func flowiseaiErrorMessage(payload any) string {
	object, ok := payload.(map[string]any)
	if !ok {
		return ""
	}
	for _, key := range []string{"error", "message", "errorMessage"} {
		if value, ok := object[key].(string); ok && value != "" {
			return value
		}
	}

	return ""
}
