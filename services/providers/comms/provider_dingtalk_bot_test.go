package comms

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const dingtalkBotTestCredentials = `{"apiKey":"dtb-token"}`

func newDingtalkBotTestExecutor(t *testing.T, handler http.HandlerFunc) *dingtalkBotExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	return &dingtalkBotExecutor{client: server.Client(), baseURL: server.URL}
}

func TestDingtalkBotActions(t *testing.T) {
	t.Parallel()

	tests := []struct {
		action   string
		input    map[string]any
		wantBody string
	}{
		{"dingtalk_bot.send_text_message", map[string]any{"content": "hello"}, `"msgtype":"text"`},
		{"dingtalk_bot.send_link_message", map[string]any{"title": "t", "text": "x", "messageUrl": "https://example.com"}, `"msgtype":"link"`},
		{"dingtalk_bot.send_markdown_message", map[string]any{"title": "t", "text": "## hi"}, `"msgtype":"markdown"`},
		{"dingtalk_bot.send_action_card_message", map[string]any{"title": "t", "text": "x", "buttons": []any{map[string]any{"title": "go", "actionUrl": "https://example.com"}}}, `"msgtype":"actionCard"`},
		{"dingtalk_bot.send_feed_card_message", map[string]any{"links": []any{map[string]any{"title": "t", "messageUrl": "https://example.com", "picUrl": "https://example.com/p.png"}}}, `"msgtype":"feedCard"`},
	}
	for _, test := range tests {
		t.Run(test.action, func(t *testing.T) {
			t.Parallel()

			executor := newDingtalkBotTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method != http.MethodPost || r.URL.Path != "/robot/send" {
					t.Errorf("request = %s %s", r.Method, r.URL.Path)
				}
				if got := r.URL.Query().Get("access_token"); got != "dtb-token" {
					t.Errorf("access_token = %q", got)
				}
				body, _ := io.ReadAll(r.Body)
				if !strings.Contains(string(body), test.wantBody) {
					t.Errorf("body = %s, want %q", body, test.wantBody)
				}
				_, _ = io.WriteString(w, `{"errcode":0,"errmsg":"ok"}`)
			})
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: test.action, Credentials: dingtalkBotTestCredentials, Input: test.input,
			})
			if err != nil {
				t.Fatalf("%s: %v", test.action, err)
			}
			if out.(map[string]any)["errcode"] != float64(0) {
				t.Errorf("output = %#v", out)
			}
		})
	}
}

func TestDingtalkBotSigningValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newDingtalkBotTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("sign") == "" || r.URL.Query().Get("timestamp") == "" {
			t.Error("missing HMAC signature")
		}
		_, _ = io.WriteString(w, `{"errcode":310000,"errmsg":"keywords not in content dtb-token"}`)
	})
	secret := `{"apiKey":"dtb-token","signingSecret":"SEC-secret"}`
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "dingtalk_bot.send_text_message", Credentials: secret, Input: map[string]any{"content": "hi"},
	})
	providertest.RequireRuntimeStatus(t, err, "provider_error", 422)
	if strings.Contains(err.Error(), "dtb-token") {
		t.Errorf("secret leaked: %v", err)
	}
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "dingtalk_bot.send_text_message", Credentials: dingtalkBotTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "dingtalk_bot.send_text_message", Credentials: `{"apiKey":"https://evil.example/robot/send?access_token=x"}`,
		Input: map[string]any{"content": "hi"},
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "dingtalk_bot.send_text_message", Credentials: `{}`, Input: map[string]any{"content": "hi"},
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)
}
