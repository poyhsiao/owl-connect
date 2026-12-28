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

const weixinOATestCredential = `{"appId":"wx-app","appSecret":"wx-secret"}`

func newWeixinOATestExecutor(t *testing.T, handler http.HandlerFunc) *weixinOAExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	return &weixinOAExecutor{client: server.Client(), baseURL: server.URL}
}

func TestWeixinOfficialAccountActions(t *testing.T) {
	t.Parallel()

	tokenCalls := 0
	executor := newWeixinOATestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/cgi-bin/stable_token" {
			tokenCalls++
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			if body["appid"] != "wx-app" || body["secret"] != "wx-secret" {
				t.Errorf("token body = %#v", body)
			}
			if tokenCalls == 1 {
				_, _ = w.Write([]byte(`{"errcode":0,"access_token":"token-one","expires_in":7200}`))
			} else {
				_, _ = w.Write([]byte(`{"errcode":0,"access_token":"token-two","expires_in":7200}`))
			}
			return
		}
		token := r.URL.Query().Get("access_token")
		if token != "token-one" && token != "token-two" {
			t.Errorf("access_token = %q", token)
		}
		switch {
		case r.URL.Path == "/cgi-bin/draft/add":
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			articles := body["articles"].([]any)
			article := articles[0].(map[string]any)
			if article["thumb_media_id"] != "M1" || article["content_source_url"] != "https://example.com" {
				t.Errorf("draft article = %#v", article)
			}
			_, _ = w.Write([]byte(`{"errcode":0,"media_id":"draft-1"}`))
		case r.URL.Path == "/cgi-bin/draft/batchget":
			_, _ = w.Write([]byte(`{"errcode":0,"total_count":1,"item_count":1,"item":[{"media_id":"draft-1"}]}`))
		case r.URL.Path == "/cgi-bin/message/custom/send":
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			if body["touser"] != "open-1" || body["msgtype"] != "text" || body["text"].(map[string]any)["content"] != "hi" {
				t.Errorf("custom message = %#v", body)
			}
			if token == "token-one" {
				_, _ = w.Write([]byte(`{"errcode":40001,"errmsg":"access_token expired"}`))
			} else {
				_, _ = w.Write([]byte(`{"errcode":0}`))
			}
		case r.URL.Path == "/datacube/getusersummary":
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			if body["begin_date"] != "2026-01-01" || body["end_date"] != "2026-01-02" {
				t.Errorf("date range = %#v", body)
			}
			_, _ = w.Write([]byte(`{"errcode":0,"list":[{"ref_date":"2026-01-01"}]}`))
		case r.URL.Path == "/cgi-bin/clear_quota":
			_, _ = w.Write([]byte(`{"errcode":0}`))
		case r.URL.Path == "/cgi-bin/get_api_domain_ip":
			_, _ = w.Write([]byte(`{"errcode":0,"ip_list":["1.2.3.4"]}`))
		default:
			t.Errorf("unexpected request %s %s", r.Method, r.URL.String())
			w.WriteHeader(http.StatusNotFound)
		}
	})

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "weixin_official_account.get_api_domain_ip", Credentials: weixinOATestCredential,
	})
	if err != nil || len(out.(map[string]any)["ip_list"].([]any)) != 1 {
		t.Fatalf("get_api_domain_ip = %#v, %v", out, err)
	}
	out, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "weixin_official_account.add_draft", Credentials: weixinOATestCredential,
		Input: map[string]any{"articles": []any{map[string]any{
			"title": "Hello", "thumbMediaId": "M1", "contentSourceUrl": "https://example.com",
		}}},
	})
	if err != nil || out.(map[string]any)["media_id"] != "draft-1" {
		t.Fatalf("add_draft = %#v, %v", out, err)
	}
	out, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "weixin_official_account.send_custom_message", Credentials: weixinOATestCredential,
		Input: map[string]any{"toUser": "open-1", "msgType": "text", "content": map[string]any{"content": "hi"}},
	})
	if err != nil || tokenCalls != 2 || len(out.(map[string]any)) != 0 {
		t.Fatalf("send_custom_message = %#v, %v (tokenCalls=%d)", out, err, tokenCalls)
	}
	out, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "weixin_official_account.get_user_summary", Credentials: weixinOATestCredential,
		Input: map[string]any{"beginDate": "2026-01-01", "endDate": "2026-01-02"},
	})
	if err != nil || len(out.(map[string]any)["list"].([]any)) != 1 {
		t.Fatalf("get_user_summary = %#v, %v", out, err)
	}
	out, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "weixin_official_account.clear_quota", Credentials: weixinOATestCredential,
	})
	if err != nil || out.(map[string]any)["errcode"] != nil {
		t.Fatalf("clear_quota = %#v, %v", out, err)
	}
}

func TestWeixinOfficialAccountErrors(t *testing.T) {
	t.Parallel()

	executor := newWeixinOATestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"errcode":40013,"errmsg":"invalid appid wx-secret"}`))
	})
	for _, credential := range []string{``, `not-json`, `{}`, `{"appId":"wx-app"}`} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "weixin_official_account.get_api_domain_ip", Credentials: credential,
		})
		providertest.RequireRuntimeStatus(t, err, "connection_credential_invalid", 422)
	}
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "weixin_official_account.get_user_summary", Credentials: weixinOATestCredential,
		Input: map[string]any{"beginDate": "2026-01-01", "endDate": "2026-01-10"},
	})
	providertest.AssertRuntimeCode(t, err, "invalid_input")
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "weixin_official_account.get_api_domain_ip", Credentials: weixinOATestCredential,
	})
	providertest.AssertRuntimeCode(t, err, "invalid_input")
	if strings.Contains(err.Error(), "wx-secret") {
		t.Fatalf("credential leaked: %v", err)
	}
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "weixin_official_account.unknown"})
	providertest.AssertRuntimeCode(t, err, "action_not_found")
}
