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

const dingtalkBotBaseURL = "https://oapi.dingtalk.com"

type dingtalkBotExecutor struct {
	client  *http.Client
	baseURL string
}

func NewDingtalkBotExecutor() *dingtalkBotExecutor {
	return &dingtalkBotExecutor{}
}

type dingtalkBotCredential struct {
	APIKey        string `json:"apiKey"`
	SigningSecret string `json:"signingSecret"`
}

func (e *dingtalkBotExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	switch req.ActionID {
	case "dingtalk_bot.send_text_message", "dingtalk_bot.send_link_message",
		"dingtalk_bot.send_markdown_message", "dingtalk_bot.send_action_card_message",
		"dingtalk_bot.send_feed_card_message":
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	var credential dingtalkBotCredential
	if err := json.Unmarshal([]byte(req.Credentials), &credential); err != nil {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The DingTalk Bot Connection credential must be JSON with an apiKey.")
	}
	token, err := dingtalkBotToken(credential.APIKey)
	if err != nil {
		return nil, err
	}
	payload, err := dingtalkBotPayload(req.ActionID, req.Input)
	if err != nil {
		return nil, err
	}

	base := e.baseURL
	if base == "" {
		base = dingtalkBotBaseURL
	}
	query := url.Values{"access_token": {token}}
	if credential.SigningSecret != "" {
		timestamp := strconv.FormatInt(time.Now().UnixMilli(), 10)
		mac := hmac.New(sha256.New, []byte(credential.SigningSecret))
		_, _ = mac.Write([]byte(timestamp + "\n" + credential.SigningSecret))
		query.Set("timestamp", timestamp)
		query.Set("sign", base64.StdEncoding.EncodeToString(mac.Sum(nil)))
	}
	client := e.client
	if client == nil {
		client = http.DefaultClient
	}
	raw, status, err := providers.DoProviderCall(ctx, client, providers.ProviderCall{
		Method:  http.MethodPost,
		URL:     providers.ProviderURL(base, "/robot/send", query),
		Body:    payload,
		Headers: map[string]string{"content-type": "application/json"},
	})
	redact := func(err error) error {
		return providers.ProviderRedactError(providers.ProviderRedactError(err, token), credential.SigningSecret)
	}
	if err != nil {
		return nil, redact(err)
	}
	envelope := map[string]any{}
	if len(raw) > 0 {
		if err := json.Unmarshal(raw, &envelope); err != nil {
			return nil, redact(contract.Errorf(contract.ErrProviderRequest, "DingTalk Bot returned invalid JSON."))
		}
	}
	errcode, _, _ := providers.ProviderOptionalNumber(envelope, "errcode")
	if status < 200 || status >= 300 {
		return nil, redact(providers.ProviderError("DingTalk Bot", "", status, envelope))
	}
	if errcode != 0 {
		return nil, redact(dingtalkBotStatusError(status, errcode, providers.ProviderOptionalString(envelope, "errmsg")))
	}
	message, _ := envelope["errmsg"].(string)
	if message == "" {
		message = "ok"
	}

	return map[string]any{"errcode": errcode, "errmsg": message}, nil
}

func dingtalkBotStatusError(status int, errcode float64, message string) error {
	if message == "" {
		message = "DingTalk Bot request failed."
	}
	switch errcode {
	case 410100:
		return providers.ProviderStatusError(http.StatusTooManyRequests, message)
	case 310000, 40035, 400105:
		return providers.ProviderStatusError(http.StatusUnprocessableEntity, message)
	case 400013, 400101, 400102, 400106:
		return providers.ProviderStatusError(http.StatusUnauthorized, message)
	default:
		if status >= 400 {
			return providers.ProviderStatusError(status, message)
		}

		return providers.ProviderStatusError(http.StatusBadGateway, message)
	}
}

func dingtalkBotToken(value string) (string, error) {
	trimmed := strings.TrimSpace(value)
	if trimmed == "" {
		return "", contract.Errorf(contract.ErrCredentialInvalid, "The DingTalk Bot Connection credential needs an apiKey.")
	}
	if !strings.Contains(trimmed, "://") {
		return trimmed, nil
	}
	parsed, err := url.Parse(trimmed)
	if err != nil || parsed.Scheme != "https" || parsed.User != nil ||
		parsed.Host != "oapi.dingtalk.com" || parsed.Path != "/robot/send" {
		return "", contract.Errorf(contract.ErrCredentialInvalid, "The DingTalk Bot Connection credential needs an access token or DingTalk webhook URL.")
	}
	token := strings.TrimSpace(parsed.Query().Get("access_token"))
	if token == "" {
		return "", contract.Errorf(contract.ErrCredentialInvalid, "The DingTalk webhook URL must include access_token.")
	}

	return token, nil
}

func dingtalkBotPayload(action string, input map[string]any) (map[string]any, error) {
	payload := map[string]any{}
	if uuid := providers.ProviderOptionalString(input, "msgUuid"); uuid != "" {
		payload["msgUuid"] = uuid
	}
	switch action {
	case "dingtalk_bot.send_text_message":
		content, err := providers.ProviderInputString(input, "content")
		if err != nil {
			return nil, err
		}
		payload["text"] = map[string]any{"content": content}
		if at := dingtalkBotAt(input); at != nil {
			payload["at"] = at
		}
	case "dingtalk_bot.send_link_message":
		title, err := providers.ProviderInputString(input, "title")
		if err != nil {
			return nil, err
		}
		text, err := providers.ProviderInputString(input, "text")
		if err != nil {
			return nil, err
		}
		messageURL, err := providers.ProviderInputString(input, "messageUrl")
		if err != nil {
			return nil, err
		}
		link := map[string]any{"title": title, "text": text, "messageUrl": messageURL}
		if picURL := providers.ProviderOptionalString(input, "picUrl"); picURL != "" {
			link["picUrl"] = picURL
		}
		payload["link"] = link
	case "dingtalk_bot.send_markdown_message":
		title, err := providers.ProviderInputString(input, "title")
		if err != nil {
			return nil, err
		}
		text, err := providers.ProviderInputString(input, "text")
		if err != nil {
			return nil, err
		}
		payload["markdown"] = map[string]any{"title": title, "text": text}
		if at := dingtalkBotAt(input); at != nil {
			payload["at"] = at
		}
	case "dingtalk_bot.send_action_card_message":
		title, err := providers.ProviderInputString(input, "title")
		if err != nil {
			return nil, err
		}
		text, err := providers.ProviderInputString(input, "text")
		if err != nil {
			return nil, err
		}
		card := map[string]any{"title": title, "text": text}
		if orientation := providers.ProviderOptionalString(input, "buttonOrientation"); orientation == "vertical" {
			card["btnOrientation"] = "0"
		} else if orientation == "horizontal" {
			card["btnOrientation"] = "1"
		}
		if providers.ProviderOptionalString(input, "cardMode") == "single" {
			singleTitle, err := providers.ProviderInputString(input, "singleTitle")
			if err != nil {
				return nil, err
			}
			singleURL, err := providers.ProviderInputString(input, "singleUrl")
			if err != nil {
				return nil, err
			}
			card["singleTitle"] = singleTitle
			card["singleURL"] = singleURL
		} else {
			buttons, ok, err := providers.ProviderOptionalList(input, "buttons")
			if err != nil || !ok || len(buttons) == 0 {
				return nil, contract.Errorf(contract.ErrInvalidInput, "buttons must be a non-empty array.")
			}
			parsed := make([]any, 0, len(buttons))
			for _, item := range buttons {
				button, ok := item.(map[string]any)
				if !ok {
					return nil, contract.Errorf(contract.ErrInvalidInput, "buttons must contain objects.")
				}
				buttonTitle, err := providers.ProviderInputString(button, "title")
				if err != nil {
					return nil, err
				}
				actionURL, err := providers.ProviderInputString(button, "actionUrl")
				if err != nil {
					return nil, err
				}
				parsed = append(parsed, map[string]any{"title": buttonTitle, "actionURL": actionURL})
			}
			card["btns"] = parsed
		}
		payload["actionCard"] = card
	default:
		links, ok, err := providers.ProviderOptionalList(input, "links")
		if err != nil || !ok || len(links) == 0 {
			return nil, contract.Errorf(contract.ErrInvalidInput, "links must be a non-empty array.")
		}
		parsed := make([]any, 0, len(links))
		for _, item := range links {
			link, ok := item.(map[string]any)
			if !ok {
				return nil, contract.Errorf(contract.ErrInvalidInput, "links must contain objects.")
			}
			title, err := providers.ProviderInputString(link, "title")
			if err != nil {
				return nil, err
			}
			messageURL, err := providers.ProviderInputString(link, "messageUrl")
			if err != nil {
				return nil, err
			}
			picURL, err := providers.ProviderInputString(link, "picUrl")
			if err != nil {
				return nil, err
			}
			parsed = append(parsed, map[string]any{"title": title, "messageURL": messageURL, "picURL": picURL})
		}
		payload["feedCard"] = map[string]any{"links": parsed}
	}

	// msgtype must mirror the action name, not a user-supplied string.
	payload["msgtype"] = map[string]string{
		"dingtalk_bot.send_text_message":        "text",
		"dingtalk_bot.send_link_message":        "link",
		"dingtalk_bot.send_markdown_message":    "markdown",
		"dingtalk_bot.send_action_card_message": "actionCard",
		"dingtalk_bot.send_feed_card_message":   "feedCard",
	}[action]

	return payload, nil
}

func dingtalkBotAt(input map[string]any) map[string]any {
	at := map[string]any{}
	if mobiles, ok, err := providers.ProviderOptionalStrings(input, "atMobiles"); err == nil && ok {
		at["atMobiles"] = mobiles
	}
	if userIDs, ok, err := providers.ProviderOptionalStrings(input, "atUserIds"); err == nil && ok {
		at["atUserIds"] = userIDs
	}
	if isAtAll, ok, err := providers.ProviderOptionalBool(input, "isAtAll"); err == nil && ok {
		at["isAtAll"] = isAtAll
	}
	if len(at) == 0 {
		return nil
	}

	return at
}

func NewDingtalkBotProxy() *providers.PinnedProxy {
	return providers.NewPinnedProxy("DingTalk Bot", dingtalkBotBaseURL, nil)
}
