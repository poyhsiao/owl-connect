package comms

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/url"
	"reflect"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

func feishuCustomBotTestExecutor(t *testing.T, handler http.HandlerFunc) *feishuCustomBotExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	parsed, err := url.Parse(server.URL)
	if err != nil {
		t.Fatalf("parse server URL: %v", err)
	}
	executor := NewFeishuCustomBotExecutor()
	executor.client, executor.baseURL, executor.allowedHost = server.Client(), server.URL, parsed.Host

	return executor
}

func feishuCustomBotExecute(executor *feishuCustomBotExecutor, action string, input map[string]any, credentials string) (any, error) {
	return executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    action,
		Input:       input,
		Credentials: credentials,
	})
}

func TestFeishuCustomBotExecutorActions(t *testing.T) {
	t.Parallel()

	cases := []struct {
		action  string
		input   map[string]any
		msgType string
		content map[string]any
		card    map[string]any
	}{
		{"feishu_custom_bot.send_text_message", map[string]any{"text": "hello"}, "text", map[string]any{"text": "hello"}, nil},
		{"feishu_custom_bot.send_post_message", map[string]any{"post": map[string]any{"zh_cn": map[string]any{"title": "t"}}}, "post", map[string]any{"post": map[string]any{"zh_cn": map[string]any{"title": "t"}}}, nil},
		{"feishu_custom_bot.send_image_message", map[string]any{"imageKey": "img_1"}, "image", map[string]any{"image_key": "img_1"}, nil},
		{"feishu_custom_bot.send_share_chat_message", map[string]any{"shareChatId": "oc_1"}, "share_chat", map[string]any{"share_chat_id": "oc_1"}, nil},
		{"feishu_custom_bot.send_interactive_message", map[string]any{"card": map[string]any{"type": "card"}}, "interactive", nil, map[string]any{"type": "card"}},
	}

	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			var method, path, contentType string
			var body map[string]any
			executor := feishuCustomBotTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				method, path, contentType = r.Method, r.URL.Path, r.Header.Get("Content-Type")
				if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
					t.Errorf("decode body: %v", err)
				}
				w.Header().Set("Content-Type", "application/json")
				_, _ = w.Write([]byte(`{"code":0,"msg":"success","data":{}}`))
			})

			out, err := feishuCustomBotExecute(executor, tc.action, tc.input, `{"apiKey":"hooktoken"}`)
			if err != nil {
				t.Fatalf("execute: %v", err)
			}
			if method != http.MethodPost || path != "/open-apis/bot/v2/hook/hooktoken" || contentType != "application/json" {
				t.Fatalf("request = %s %s %q", method, path, contentType)
			}
			if body["msg_type"] != tc.msgType {
				t.Fatalf("msg_type = %#v, want %q", body["msg_type"], tc.msgType)
			}
			if tc.content != nil {
				got, ok := body["content"].(map[string]any)
				if !ok {
					t.Fatalf("content = %#v", body["content"])
				}
				for k, want := range tc.content {
					if value, ok := got[k]; !ok || !reflect.DeepEqual(value, want) {
						t.Fatalf("content %s = %#v, want %#v", k, value, want)
					}
				}
			}
			if tc.card != nil && body["card"] == nil {
				t.Fatalf("card missing: %#v", body)
			}
			if record, ok := out.(map[string]any); !ok || record["code"] != 0 {
				t.Fatalf("output = %#v", out)
			}
		})
	}
}

func TestFeishuCustomBotExecutorSigningSecret(t *testing.T) {
	t.Parallel()

	var body map[string]any
	executor := feishuCustomBotTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Errorf("decode body: %v", err)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"code":0,"msg":"success"}`))
	})
	_, err := feishuCustomBotExecute(executor, "feishu_custom_bot.send_text_message", map[string]any{"text": "hi"},
		`{"apiKey":"hooktoken","signingSecret":"signsecret"}`)
	if err != nil {
		t.Fatalf("execute: %v", err)
	}
	ts, _ := body["timestamp"].(string)
	sign, _ := body["sign"].(string)
	if ts == "" || sign == "" {
		t.Fatalf("missing signature fields: %#v", body)
	}
	mac := hmac.New(sha256.New, []byte(ts+"\nsignsecret"))
	want := base64.StdEncoding.EncodeToString(mac.Sum(nil))
	if sign != want {
		t.Fatalf("sign = %q, want %q", sign, want)
	}
}

func TestFeishuCustomBotExecutorInputValidation(t *testing.T) {
	t.Parallel()

	executor := feishuCustomBotTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Error("upstream must not be called")
	})
	cases := []struct {
		action      string
		input       map[string]any
		credentials string
		code        string
	}{
		{"feishu_custom_bot.unknown", nil, `{"apiKey":"hooktoken"}`, contract.ErrActionNotFound.Code},
		{"feishu_custom_bot.send_text_message", nil, `{"apiKey":"hooktoken"}`, contract.ErrInvalidInput.Code},
		{"feishu_custom_bot.send_post_message", map[string]any{"post": "bad"}, `{"apiKey":"hooktoken"}`, contract.ErrInvalidInput.Code},
		{"feishu_custom_bot.send_image_message", nil, `{"apiKey":"hooktoken"}`, contract.ErrInvalidInput.Code},
		{"feishu_custom_bot.send_share_chat_message", nil, `{"apiKey":"hooktoken"}`, contract.ErrInvalidInput.Code},
		{"feishu_custom_bot.send_interactive_message", map[string]any{"card": []any{}}, `{"apiKey":"hooktoken"}`, contract.ErrInvalidInput.Code},
		{"feishu_custom_bot.send_text_message", map[string]any{"text": "hi"}, `{"apiKey":"a/b"}`, contract.ErrCredentialInvalid.Code},
		{"feishu_custom_bot.send_text_message", map[string]any{"text": "hi"}, `{"apiKey":"https://evil.example/open-apis/bot/v2/hook/tok"}`, contract.ErrCredentialInvalid.Code},
	}
	for _, tc := range cases {
		_, err := feishuCustomBotExecute(executor, tc.action, tc.input, tc.credentials)
		providertest.AssertRuntimeCode(t, err, tc.code)
	}
}

func TestFeishuCustomBotExecutorUpstreamErrorsAndRedaction(t *testing.T) {
	t.Parallel()

	executor := feishuCustomBotTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"code":19021,"msg":"bad hooktoken signsecret"}`))
	})
	_, err := feishuCustomBotExecute(executor, "feishu_custom_bot.send_text_message", map[string]any{"text": "hi"},
		`{"apiKey":"hooktoken","signingSecret":"signsecret"}`)
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadRequest)
	if strings.Contains(err.Error(), "hooktoken") || strings.Contains(err.Error(), "signsecret") {
		t.Fatalf("secret leaked: %v", err)
	}

	rateLimited := feishuCustomBotTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"code":11232,"msg":"too many requests"}`))
	})
	_, err = feishuCustomBotExecute(rateLimited, "feishu_custom_bot.send_text_message", map[string]any{"text": "hi"},
		`{"apiKey":"hooktoken"}`)
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)
}
