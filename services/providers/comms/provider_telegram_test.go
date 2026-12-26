package comms

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const telegramTestCredentials = `{"apiKey":"123456:ABCDEF"}`

func newTelegramTestExecutor(t *testing.T, handler http.HandlerFunc) *telegramExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewTelegramExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestTelegramActions(t *testing.T) {
	t.Parallel()
	cases := []struct {
		action   string
		input    map[string]any
		wantPath string
		result   string
	}{
		{action: "telegram.get_me", wantPath: "/bot123456:ABCDEF/getMe", result: `{"id":1,"is_bot":true}`},
		{action: "telegram.get_updates", input: map[string]any{"limit": 10}, wantPath: "/bot123456:ABCDEF/getUpdates", result: `[{"update_id":1}]`},
		{action: "telegram.send_message", input: map[string]any{"chatId": "42", "text": "Hello"}, wantPath: "/bot123456:ABCDEF/sendMessage", result: `{"message_id":7}`},
		{action: "telegram.copy_message", input: map[string]any{"chatId": "42", "fromChatId": "1", "messageId": 3}, wantPath: "/bot123456:ABCDEF/copyMessage", result: `{"message_id":8}`},
		{action: "telegram.delete_message", input: map[string]any{"chatId": "42", "messageId": 7}, wantPath: "/bot123456:ABCDEF/deleteMessage", result: `true`},
		{action: "telegram.set_webhook", input: map[string]any{"url": "https://example.com/hook"}, wantPath: "/bot123456:ABCDEF/setWebhook", result: `true`},
		{action: "telegram.get_chat_members_count", input: map[string]any{"chatId": "42"}, wantPath: "/bot123456:ABCDEF/getChatMembersCount", result: `5`},
		{action: "telegram.get_chat_administrators", input: map[string]any{"chatId": "42"}, wantPath: "/bot123456:ABCDEF/getChatAdministrators", result: `[{"user":{"id":1}}]`},
		{action: "telegram.send_media_group", input: map[string]any{"chatId": "42", "media": []any{map[string]any{"type": "photo", "media": "f1"}}}, wantPath: "/bot123456:ABCDEF/sendMediaGroup", result: `[{"message_id":9}]`},
		{action: "telegram.export_chat_invite_link", input: map[string]any{"chatId": "42"}, wantPath: "/bot123456:ABCDEF/exportChatInviteLink", result: `"https://t.me/+abc"`},
		{action: "telegram.edit_message_text", input: map[string]any{"chatId": "42", "messageId": 7, "text": "Edited"}, wantPath: "/bot123456:ABCDEF/editMessageText", result: `{"message_id":7,"text":"Edited"}`},
		{action: "telegram.set_my_commands", input: map[string]any{"commands": []any{map[string]any{"command": "start", "description": "Start"}}}, wantPath: "/bot123456:ABCDEF/setMyCommands", result: `true`},
	}
	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			t.Parallel()
			executor := newTelegramTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method != http.MethodPost || r.URL.EscapedPath() != tc.wantPath {
					t.Errorf("request = %s %s, want POST %s", r.Method, r.URL.EscapedPath(), tc.wantPath)
				}
				var body map[string]any
				if tc.action == "telegram.send_message" {
					if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
						t.Errorf("decode body: %v", err)
					}
					if body["chat_id"] != "42" || body["text"] != "Hello" {
						t.Errorf("body = %#v", body)
					}
				}
				_, _ = w.Write([]byte(`{"ok":true,"result":` + tc.result + `}`))
			})
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Credentials: telegramTestCredentials, Input: tc.input,
			})
			if err != nil {
				t.Fatalf("Execute: %v", err)
			}
			if _, ok := out.(map[string]any); !ok {
				t.Fatalf("output = %T, want object", out)
			}
		})
	}
}

func TestTelegramValidationAndErrors(t *testing.T) {
	t.Parallel()
	executor := newTelegramTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"ok":false,"description":"123456:ABCDEF rejected"}`))
	})
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "telegram.get_me", Credentials: "bad"})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "telegram.get_me", Credentials: `{"apiKey":"123456:ABCDEF/bad"}`})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "telegram.send_message", Credentials: telegramTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "telegram.get_me", Credentials: telegramTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)
	if !strings.Contains(err.Error(), "[REDACTED]") || strings.Contains(err.Error(), "123456:ABCDEF") {
		t.Fatalf("secret leaked: %v", err)
	}
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "telegram.unknown", Credentials: telegramTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)
}
