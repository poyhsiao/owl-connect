package comms

import (
	"context"
	"net/http"
	"strings"
	"unicode"

	"app/services/contract"
	"app/services/providers"
)

const telegramBaseURL = "https://api.telegram.org"

type telegramExecutor struct {
	client  *http.Client
	baseURL string
}

func NewTelegramExecutor() *telegramExecutor {
	return &telegramExecutor{client: http.DefaultClient, baseURL: telegramBaseURL}
}

// Telegram Bot API actions map 1:1 to lowerCamelCase method names; camelCase
// input fields map to snake_case JSON parameters.
var telegramActions = map[string][]string{
	"telegram.answer_callback_query":     {"callbackQueryId"},
	"telegram.approve_chat_join_request": {"chatId", "userId"},
	"telegram.ban_chat_member":           {"chatId", "userId"},
	"telegram.copy_message":              {"chatId", "fromChatId", "messageId"},
	"telegram.copy_messages":             {"chatId", "fromChatId", "messageIds"},
	"telegram.create_chat_invite_link":   {"chatId"},
	"telegram.decline_chat_join_request": {"chatId", "userId"},
	"telegram.delete_business_messages":  {"businessConnectionId", "messageIds"},
	"telegram.delete_message":            {"chatId", "messageId"},
	"telegram.delete_messages":           {"chatId", "messageIds"},
	"telegram.delete_webhook":            {},
	"telegram.edit_chat_invite_link":     {"chatId", "inviteLink"},
	"telegram.edit_message_text":         {"text"},
	"telegram.export_chat_invite_link":   {"chatId"},
	"telegram.forward_message":           {"chatId", "fromChatId", "messageId"},
	"telegram.forward_messages":          {"chatId", "fromChatId", "messageIds"},
	"telegram.get_business_connection":   {"businessConnectionId"},
	"telegram.get_chat":                  {"chatId"},
	"telegram.get_chat_administrators":   {"chatId"},
	"telegram.get_chat_member":           {"chatId", "userId"},
	"telegram.get_chat_members_count":    {"chatId"},
	"telegram.get_me":                    {},
	"telegram.get_updates":               {},
	"telegram.get_webhook_info":          {},
	"telegram.pin_chat_message":          {"chatId", "messageId"},
	"telegram.promote_chat_member":       {"chatId", "userId"},
	"telegram.read_business_message":     {"businessConnectionId", "chatId", "messageId"},
	"telegram.restrict_chat_member":      {"chatId", "userId", "permissions"},
	"telegram.revoke_chat_invite_link":   {"chatId", "inviteLink"},
	"telegram.send_animation":            {"chatId", "animation"},
	"telegram.send_audio":                {"chatId", "audio"},
	"telegram.send_chat_action":          {"chatId", "action"},
	"telegram.send_contact":              {"chatId", "phoneNumber", "firstName"},
	"telegram.send_dice":                 {"chatId"},
	"telegram.send_document":             {"chatId", "document"},
	"telegram.send_location":             {"chatId", "latitude", "longitude"},
	"telegram.send_media_group":          {"chatId", "media"},
	"telegram.send_message":              {"chatId", "text"},
	"telegram.send_photo":                {"chatId", "photo"},
	"telegram.send_poll":                 {"chatId", "question", "options"},
	"telegram.send_venue":                {"chatId", "latitude", "longitude", "title", "address"},
	"telegram.send_video":                {"chatId", "video"},
	"telegram.send_voice":                {"chatId", "voice"},
	"telegram.set_chat_permissions":      {"chatId", "permissions"},
	"telegram.set_message_reaction":      {"chatId", "messageId"},
	"telegram.set_my_commands":           {"commands"},
	"telegram.set_webhook":               {"url"},
	"telegram.unban_chat_member":         {"chatId", "userId"},
	"telegram.unpin_all_chat_messages":   {"chatId"},
	"telegram.unpin_chat_message":        {"chatId"},
}

var telegramSuccessActions = map[string]bool{
	"telegram.answer_callback_query": true, "telegram.approve_chat_join_request": true,
	"telegram.ban_chat_member": true, "telegram.decline_chat_join_request": true,
	"telegram.delete_business_messages": true, "telegram.delete_message": true,
	"telegram.delete_messages": true, "telegram.delete_webhook": true,
	"telegram.pin_chat_message": true, "telegram.promote_chat_member": true,
	"telegram.read_business_message": true, "telegram.restrict_chat_member": true,
	"telegram.send_chat_action": true, "telegram.set_chat_permissions": true,
	"telegram.set_message_reaction": true, "telegram.set_my_commands": true,
	"telegram.set_webhook": true, "telegram.unban_chat_member": true,
	"telegram.unpin_all_chat_messages": true, "telegram.unpin_chat_message": true,
}

var telegramResultKeys = map[string]string{
	"telegram.copy_message":            "messageId",
	"telegram.copy_messages":           "messageIds",
	"telegram.forward_messages":        "messageIds",
	"telegram.get_chat_administrators": "administrators",
	"telegram.get_chat_members_count":  "memberCount",
	"telegram.get_updates":             "updates",
	"telegram.send_media_group":        "messages",
	"telegram.export_chat_invite_link": "inviteLink",
}

func (e *telegramExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	required, ok := telegramActions[req.ActionID]
	if !ok {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	injection := providers.APIKeyHeader("", "")
	routes := map[string]providers.RESTRoute{
		req.ActionID: {Method: http.MethodPost, Path: "/" + telegramMethodName(req.ActionID), ForwardInput: true},
	}
	spec := providers.RESTSpec{
		Label:   "Telegram Bot",
		Auth:    injection,
		Headers: map[string]string{"content-type": "application/json"},
		Resolver: func(credentials string) (string, providers.APIKeyAuth, string, error) {
			_, secret, err := providers.ResolveAPIKeySecret(credentials, "Telegram Bot", injection)
			if err != nil {
				return "", providers.APIKeyAuth{}, "", err
			}
			if strings.ContainsAny(secret, "/?# \t\r\n") {
				return "", providers.APIKeyAuth{}, "", contract.Errorf(contract.ErrCredentialInvalid, "The Telegram Bot Connection bot token is malformed.")
			}
			return strings.TrimRight(e.baseURL, "/") + "/bot" + secret, providers.APIKeyAuth{}, secret, nil
		},
		StatusError: func(status int, message string) error {
			if status == http.StatusTooManyRequests {
				return providers.ProviderStatusError(status, message)
			}
			if status == http.StatusUnauthorized || status == http.StatusForbidden {
				return contract.Errorf(contract.ErrCredentialInvalid, "%s", message)
			}
			if status >= 400 && status < 500 {
				return contract.Errorf(contract.ErrInvalidInput, "%s", message)
			}
			return providers.ProviderStatusError(http.StatusBadGateway, message)
		},
		Message: func(payload any, status int) string {
			if record, ok := payload.(map[string]any); ok {
				if description, ok := record["description"].(string); ok && description != "" {
					return description
				}
			}
			return "Telegram Bot request failed with HTTP " + http.StatusText(status)
		},
		Validate: func(_ string, input map[string]any) error {
			for _, name := range required {
				if value, ok := input[name]; !ok || value == nil {
					return contract.Errorf(contract.ErrInvalidInput, "%s is required.", name)
				}
			}
			return nil
		},
		Prepare: func(_ string, input map[string]any) (map[string]any, error) {
			body := make(map[string]any, len(input))
			for key, value := range input {
				if value == nil {
					continue
				}
				switch key {
				case "replyToMessageId":
					body["reply_parameters"] = map[string]any{"message_id": value}
				case "disableWebPagePreview":
					if value == true {
						body["link_preview_options"] = map[string]any{"is_disabled": true}
					}
				default:
					body[telegramSnakeCase(key)] = value
				}
			}
			return body, nil
		},
		Transform: func(action string, payload any, _ http.Header, _ map[string]any) (any, error) {
			record, ok := payload.(map[string]any)
			if !ok {
				return nil, contract.Errorf(contract.ErrProviderRequest, "Telegram Bot response must be an object.")
			}
			if okValue, exists := record["ok"]; exists && okValue != true {
				message := providers.ProviderOptionalString(record, "description")
				if message == "" {
					message = "Telegram Bot request failed"
				}
				return nil, contract.Errorf(contract.ErrProviderRequest, "%s", message)
			}
			result := record["result"]
			if telegramSuccessActions[action] {
				return map[string]any{"success": true}, nil
			}
			if key := telegramResultKeys[action]; key != "" {
				return map[string]any{key: result}, nil
			}
			if action == "telegram.edit_message_text" {
				out := map[string]any{"edited": true, "message": result}
				if text, ok := result.(string); ok {
					out["message"] = map[string]any{"text": text}
				}
				return out, nil
			}
			if object, ok := result.(map[string]any); ok {
				return object, nil
			}
			return map[string]any{"result": result}, nil
		},
		Routes: routes,
	}
	return providers.ExecuteREST(ctx, e.client, spec, req)
}

func telegramMethodName(action string) string {
	name := strings.TrimPrefix(action, "telegram.")
	parts := strings.Split(name, "_")
	var b strings.Builder
	for i, part := range parts {
		if part == "" {
			continue
		}
		if i == 0 {
			b.WriteString(part)
			continue
		}
		runes := []rune(part)
		runes[0] = unicode.ToUpper(runes[0])
		b.WriteString(string(runes))
	}
	return b.String()
}

func telegramSnakeCase(key string) string {
	var b strings.Builder
	for _, r := range key {
		if unicode.IsUpper(r) {
			b.WriteByte('_')
			b.WriteRune(unicode.ToLower(r))
			continue
		}
		b.WriteRune(r)
	}
	return b.String()
}
