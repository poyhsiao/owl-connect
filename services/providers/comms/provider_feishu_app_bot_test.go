package comms

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const feishuAppBotCredentials = `{"appId":"cli_app","appSecret":"feishu-secret-value"}`

func newFeishuAppBotTestExecutor(t *testing.T, handler http.HandlerFunc) *feishuAppBotExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewFeishuAppBotExecutor()
	executor.client, executor.origin = server.Client(), server.URL
	return executor
}

func TestFeishuAppBotActions(t *testing.T) {
	t.Parallel()
	var seen []string
	executor := newFeishuAppBotTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/auth/v3/tenant_access_token/internal" {
			_, _ = w.Write([]byte(`{"code":0,"tenant_access_token":"feishu-access-token","expire":3600}`))
			return
		}
		if r.Header.Get("authorization") != "Bearer feishu-access-token" {
			t.Errorf("authorization = %q", r.Header.Get("authorization"))
		}
		seen = append(seen, r.Method+" "+r.URL.Path+"?"+r.URL.RawQuery)
		_, _ = w.Write([]byte(`{"code":0,"msg":"ok","data":{"ok":true}}`))
	})
	ctx := context.Background()
	for _, tc := range []struct {
		action string
		input  map[string]any
		want   string
	}{
		{"feishu_app_bot.get_app_info", nil, "GET /application/v6/applications/cli_app?lang=zh_cn"},
		{"feishu_app_bot.get_app_permissions", nil, "GET /application/v6/apps/self/scopes"},
		{"feishu_app_bot.create_chat", map[string]any{"name": "team"}, "POST /im/v1/chats"},
		{"feishu_app_bot.get_chat", map[string]any{"chatId": "oc_1"}, "GET /im/v1/chats/oc_1"},
		{"feishu_app_bot.add_chat_members", map[string]any{"chatId": "oc_1", "memberIdType": "open_id", "memberIds": []any{"ou_1"}}, "POST /im/v1/chats/oc_1/members?"},
		{"feishu_app_bot.batch_get_messages", map[string]any{"messageIds": []any{"m1"}}, "POST /im/v1/messages/mget"},
		{"feishu_app_bot.get_message", map[string]any{"messageId": "m1"}, "GET /im/v1/messages/m1"},
		{"feishu_app_bot.create_document", map[string]any{"content": "hello"}, "POST /docx/v1/documents"},
		{"feishu_app_bot.create_task", map[string]any{"summary": "done"}, "POST /task/v2/tasks"},
		{"feishu_app_bot.complete_task", map[string]any{"taskGuid": "t1"}, "PATCH /task/v2/tasks/t1/complete"},
	} {
		out, err := executor.Execute(ctx, contract.ExecuteRequest{ActionID: tc.action, Credentials: feishuAppBotCredentials, Input: tc.input})
		if err != nil {
			t.Fatalf("%s: %v", tc.action, err)
		}
		if out.(map[string]any)["data"].(map[string]any)["ok"] != true {
			t.Fatalf("%s output = %#v", tc.action, out)
		}
		if !strings.Contains(seen[len(seen)-1], tc.want) {
			t.Fatalf("%s request = %q, want %q", tc.action, seen[len(seen)-1], tc.want)
		}
	}
}

func TestFeishuAppBotErrors(t *testing.T) {
	t.Parallel()
	executor := newFeishuAppBotTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/auth/v3/tenant_access_token/internal" {
			_, _ = w.Write([]byte(`{"code":0,"tenant_access_token":"feishu-secret-token"}`))
			return
		}
		_, _ = w.Write([]byte(`{"code":99991663,"msg":"feishu-secret-token rejected"}`))
	})
	ctx := context.Background()
	_, err := executor.Execute(ctx, contract.ExecuteRequest{ActionID: "feishu_app_bot.get_app_info", Credentials: feishuAppBotCredentials})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
	if strings.Contains(err.Error(), "feishu-secret-token") || !strings.Contains(err.Error(), "[REDACTED]") {
		t.Fatalf("secret leaked: %v", err)
	}
	for _, tc := range []struct {
		credentials string
		action      string
		input       map[string]any
		code        string
	}{
		{"", "feishu_app_bot.get_app_info", nil, contract.ErrCredentialInvalid.Code},
		{`{"appId":"a"}`, "feishu_app_bot.get_app_info", nil, contract.ErrCredentialInvalid.Code},
		{feishuAppBotCredentials, "feishu_app_bot.get_chat", map[string]any{}, contract.ErrInvalidInput.Code},
		{feishuAppBotCredentials, "feishu_app_bot.unknown", nil, contract.ErrActionNotFound.Code},
	} {
		_, err := executor.Execute(ctx, contract.ExecuteRequest{ActionID: tc.action, Credentials: tc.credentials, Input: tc.input})
		providertest.AssertRuntimeCode(t, err, tc.code)
	}
}
