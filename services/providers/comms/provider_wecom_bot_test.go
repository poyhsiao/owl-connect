package comms

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers"
	"app/services/providers/providertest"
)

const wecomBotSmartCredential = `{"botId":"bot-1","secret":"bot-secret"}`

func newWeComBotTestExecutor(t *testing.T, handler http.HandlerFunc) (*wecomBotExecutor, string) {
	t.Helper()

	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)
	return &wecomBotExecutor{client: server.Client(), baseURL: server.URL, allowTestEndpoints: true}, server.URL
}

func TestWeComBotActions(t *testing.T) {
	t.Parallel()

	var serverURL string
	executor, url := newWeComBotTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		switch r.URL.Path {
		case wecomBotWebhook:
			if r.URL.Query().Get("key") != "webhook-key" {
				t.Errorf("webhook key = %q", r.URL.Query().Get("key"))
			}
			if body["msgtype"] != "text" || body["text"].(map[string]any)["content"] != "hello" {
				t.Errorf("webhook body = %#v", body)
			}
			_, _ = w.Write([]byte(`{"errcode":0,"errmsg":"ok"}`))
		case wecomBotConfigPath:
			if body["bot_id"] != "bot-1" || body["signature"] == "" {
				t.Errorf("mcp config body = %#v", body)
			}
			_, _ = w.Write([]byte(`{"errcode":0,"list":[{"biz_type":"todo","url":"` + serverURL + `/mcp/todo"}]}`))
		case "/mcp/todo":
			if body["jsonrpc"] != "2.0" {
				t.Errorf("rpc body = %#v", body)
			}
			params, _ := body["params"].(map[string]any)
			if body["method"] == "tools/call" && params["name"] == "create_todo" {
				args, _ := params["arguments"].(map[string]any)
				if args["content"] != "Buy milk" {
					t.Errorf("todo args = %#v", args)
				}
			}
			_, _ = w.Write([]byte(`{"jsonrpc":"2.0","result":{"structuredContent":{"errcode":0,"errmsg":"ok","todo_id":"T1"}}}`))
		default:
			t.Errorf("unexpected path %s", r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
		}
	})
	serverURL = url

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "wecom_bot.send_text_message", Credentials: "webhook-key",
		Input: map[string]any{"content": "hello"},
	})
	errcode, _ := providers.ProviderInteger(out.(map[string]any)["errcode"])
	if err != nil || errcode != 0 {
		t.Fatalf("send_text_message = %#v, %v", out, err)
	}
	out, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "wecom_bot.send_text_message", Credentials: "https://qyapi.weixin.qq.com/cgi-bin/webhook/send?key=webhook-key",
		Input: map[string]any{"content": "hello"},
	})
	errcode, _ = providers.ProviderInteger(out.(map[string]any)["errcode"])
	if err != nil || errcode != 0 {
		t.Fatalf("full webhook url = %#v, %v", out, err)
	}
	out, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "wecom_bot.create_todo", Credentials: wecomBotSmartCredential,
		Input: map[string]any{"content": "Buy milk"},
	})
	if err != nil || out.(map[string]any)["todo_id"] != "T1" {
		t.Fatalf("create_todo = %#v, %v", out, err)
	}
}

func TestWeComBotErrors(t *testing.T) {
	t.Parallel()

	executor, _ := newWeComBotTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"errcode":93000,"errmsg":"invalid bot-secret"}`))
	})
	for _, credential := range []string{``, `{}`, `{"botId":"bot-1"}`, `{"botId":"bot-1","secret":""}`} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "wecom_bot.get_userlist", Credentials: credential,
		})
		providertest.RequireRuntimeStatus(t, err, "connection_credential_invalid", 422)
	}
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "wecom_bot.get_userlist", Credentials: wecomBotSmartCredential,
	})
	providertest.AssertRuntimeCode(t, err, "invalid_input")
	if strings.Contains(err.Error(), "bot-secret") {
		t.Fatalf("credential leaked: %v", err)
	}
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "wecom_bot.send_text_message", Credentials: "webhook-key",
		Input: map[string]any{"content": ""},
	})
	providertest.AssertRuntimeCode(t, err, "invalid_input")
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "wecom_bot.unknown"})
	providertest.AssertRuntimeCode(t, err, "action_not_found")
}
