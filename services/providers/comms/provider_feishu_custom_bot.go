package comms

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"app/services/contract"
	"app/services/providers"
)

const (
	feishuCustomBotDefaultBaseURL  = "https://open.feishu.cn"
	feishuCustomBotWebhookPath     = "/open-apis/bot/v2/hook/"
	feishuCustomBotDefaultHost     = "open.feishu.cn"
	feishuCustomBotMaxPayloadBytes = 20 * 1024
	feishuCustomBotRateLimitedCode = 11232
)

type feishuCustomBotExecutor struct {
	client      *http.Client
	baseURL     string
	allowedHost string
}

func NewFeishuCustomBotExecutor() *feishuCustomBotExecutor {
	return &feishuCustomBotExecutor{
		client:      http.DefaultClient,
		baseURL:     feishuCustomBotDefaultBaseURL,
		allowedHost: feishuCustomBotDefaultHost,
	}
}

func (e *feishuCustomBotExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	var credential struct {
		APIKey        string `json:"apiKey"`
		SigningSecret string `json:"signingSecret"`
	}
	if err := json.Unmarshal([]byte(req.Credentials), &credential); err != nil {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The Feishu Custom Bot Connection credential must be JSON with an apiKey.")
	}
	apiKey := strings.TrimSpace(credential.APIKey)
	if apiKey == "" {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The Feishu Custom Bot Connection credential needs an apiKey.")
	}

	webhook, token, err := e.resolveWebhook(apiKey)
	if err != nil {
		return nil, feishuCustomBotRedact(contract.Errorf(contract.ErrCredentialInvalid, "%s", err.Error()), apiKey, credential.SigningSecret)
	}

	var payload map[string]any
	switch req.ActionID {
	case "feishu_custom_bot.send_text_message":
		text, err := providers.ProviderInputString(req.Input, "text")
		if err != nil {
			return nil, err
		}
		payload = map[string]any{"msg_type": "text", "content": map[string]any{"text": text}}
	case "feishu_custom_bot.send_post_message":
		post, ok := req.Input["post"].(map[string]any)
		if !ok || len(post) == 0 {
			return nil, contract.Errorf(contract.ErrInvalidInput, "post must be a non-empty object.")
		}
		payload = map[string]any{"msg_type": "post", "content": map[string]any{"post": post}}
	case "feishu_custom_bot.send_image_message":
		imageKey, err := providers.ProviderInputString(req.Input, "imageKey")
		if err != nil {
			return nil, err
		}
		payload = map[string]any{"msg_type": "image", "content": map[string]any{"image_key": imageKey}}
	case "feishu_custom_bot.send_share_chat_message":
		chatID, err := providers.ProviderInputString(req.Input, "shareChatId")
		if err != nil {
			return nil, err
		}
		payload = map[string]any{"msg_type": "share_chat", "content": map[string]any{"share_chat_id": chatID}}
	case "feishu_custom_bot.send_interactive_message":
		card, ok := req.Input["card"].(map[string]any)
		if !ok || len(card) == 0 {
			return nil, contract.Errorf(contract.ErrInvalidInput, "card must be a non-empty object.")
		}
		payload = map[string]any{"msg_type": "interactive", "card": card}
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	signature := ""
	if strings.TrimSpace(credential.SigningSecret) != "" {
		timestamp := strconv.FormatInt(time.Now().Unix(), 10)
		mac := hmac.New(sha256.New, []byte(timestamp+"\n"+credential.SigningSecret))
		signature = base64.StdEncoding.EncodeToString(mac.Sum(nil))
		payload["timestamp"] = timestamp
		payload["sign"] = signature
	}
	rawBody, err := json.Marshal(payload)
	if err != nil {
		return nil, contract.Errorf(contract.ErrInvalidInput, "The Feishu message is not JSON serializable.")
	}
	if len(rawBody) > feishuCustomBotMaxPayloadBytes {
		return nil, contract.Errorf(contract.ErrInvalidInput, "Feishu custom bot request body must not exceed 20 KB.")
	}

	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  http.MethodPost,
		URL:     webhook,
		RawBody: string(rawBody),
		Headers: map[string]string{"Content-Type": "application/json"},
	})
	if err != nil {
		return nil, feishuCustomBotRedact(err, apiKey, token, credential.SigningSecret, signature)
	}
	value, err := providers.ProviderJSONValue(raw)
	if err != nil {
		return nil, feishuCustomBotRedact(err, apiKey, token, credential.SigningSecret)
	}
	record, _ := value.(map[string]any)
	code, hasCode := feishuCustomBotInt(record["code"])

	if status < 200 || status >= 300 || !hasCode || code != 0 {
		message := feishuCustomBotErrorMessage(record, raw)
		if code == feishuCustomBotRateLimitedCode || status == http.StatusTooManyRequests {
			return nil, feishuCustomBotRedact(&contract.RuntimeError{
				Code: "rate_limited", Status: http.StatusTooManyRequests, Message: message,
			}, apiKey, token, credential.SigningSecret)
		}
		if status >= 500 {
			return nil, feishuCustomBotRedact(providers.ProviderStatusError(status, message), apiKey, token, credential.SigningSecret)
		}
		return nil, feishuCustomBotRedact(providers.ProviderStatusError(http.StatusBadRequest, message), apiKey, token, credential.SigningSecret)
	}

	out := map[string]any{"code": code, "msg": "success"}
	if msg, ok := record["msg"].(string); ok {
		out["msg"] = msg
	}
	if data, ok := record["data"]; ok {
		out["data"] = data
	}
	if statusCode, ok := feishuCustomBotInt(record["StatusCode"]); ok {
		out["statusCode"] = statusCode
	}
	if statusMessage, ok := record["StatusMessage"].(string); ok {
		out["statusMessage"] = statusMessage
	}

	return out, nil
}

func (e *feishuCustomBotExecutor) resolveWebhook(apiKey string) (string, string, error) {
	if strings.Contains(apiKey, "://") {
		parsed, err := url.Parse(apiKey)
		if err != nil || parsed.Scheme != "https" || parsed.Host != e.allowedHost || !strings.HasPrefix(parsed.Path, feishuCustomBotWebhookPath) {
			return "", "", contract.Errorf(contract.ErrCredentialInvalid, "apiKey must be an official Feishu custom bot webhook URL.")
		}
		token := strings.TrimPrefix(parsed.Path, feishuCustomBotWebhookPath)
		if token == "" || strings.Contains(token, "/") {
			return "", "", contract.Errorf(contract.ErrCredentialInvalid, "apiKey must include a valid Feishu custom bot token.")
		}

		return parsed.String(), token, nil
	}
	if strings.Contains(apiKey, "/") {
		return "", "", contract.Errorf(contract.ErrCredentialInvalid, "apiKey must be a Feishu webhook token or webhook URL.")
	}

	return strings.TrimRight(e.baseURL, "/") + feishuCustomBotWebhookPath + providers.JSEncode(apiKey), apiKey, nil
}

func feishuCustomBotInt(value any) (int, bool) {
	switch v := value.(type) {
	case float64:
		if v == float64(int64(v)) {
			return int(v), true
		}
	case int:
		return v, true
	case string:
		if parsed, err := strconv.Atoi(strings.TrimSpace(v)); err == nil {
			return parsed, true
		}
	}

	return 0, false
}

func feishuCustomBotErrorMessage(record map[string]any, raw []byte) string {
	if record != nil {
		for _, key := range []string{"msg", "StatusMessage"} {
			if message, ok := record[key].(string); ok && strings.TrimSpace(message) != "" {
				return strings.TrimSpace(message)
			}
		}
	}
	if text := strings.TrimSpace(string(raw)); text != "" {
		return text
	}

	return "Feishu custom bot request failed."
}

func feishuCustomBotRedact(err error, secrets ...string) error {
	for _, secret := range secrets {
		if secret != "" {
			err = providers.ProviderRedactError(err, secret)
		}
	}

	return err
}
