package comms

import (
	"context"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"

	"app/models"
	"app/services/contract"
	"app/services/providers/providertest"
)

const weixinBotTestCredential = `{"botToken":"bot-secret","accountId":"acct-1"}`

func newWeixinBotTestExecutor(t *testing.T, handler http.HandlerFunc) *weixinBotExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	upload := func(_ context.Context, _ *models.RuntimeToken, name string, body []byte, mimeType string) (*models.FileRecord, error) {
		return &models.FileRecord{ID: 21, Filename: name, Size: int64(len(body)), Mime: &mimeType}, nil
	}
	return &weixinBotExecutor{
		client: server.Client(), baseURL: server.URL, cdnBaseURL: server.URL + "/c2c", upload: upload,
	}
}

func TestWeixinBotActions(t *testing.T) {
	t.Parallel()

	key := []byte("0123456789abcdef")
	executor := newWeixinBotTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/ilink/") && (r.Header.Get("AuthorizationType") != "ilink_bot_token" || r.Header.Get("authorization") != "Bearer bot-secret") {
			t.Errorf("headers = %v", r.Header)
		}
		switch r.URL.Path {
		case "/ilink/bot/getupdates":
			_, _ = w.Write([]byte(`{"ret":0,"msgs":[{"msg_id":1}],"get_updates_buf":"cursor-2"}`))
		case "/ilink/bot/sendmessage":
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			msg := body["msg"].(map[string]any)
			item := msg["item_list"].([]any)[0].(map[string]any)
			if item["type"] == float64(1) {
				_, _ = w.Write([]byte(`{"ret":0,"message_id":"m-1"}`))
			} else {
				_, _ = w.Write([]byte(`{"ret":0,"message_id":"m-2"}`))
			}
		case "/ilink/bot/getconfig":
			_, _ = w.Write([]byte(`{"ret":0,"typing_ticket":"ticket-1"}`))
		case "/ilink/bot/sendtyping":
			_, _ = w.Write([]byte(`{"ret":0}`))
		case "/ilink/bot/getuploadurl":
			_, _ = w.Write([]byte(`{"ret":0,"upload_full_url":"` + "http://" + r.Host + `/c2c/upload"}`))
		case "/c2c/upload":
			w.Header().Set("x-encrypted-param", "upload-param")
			_, _ = w.Write([]byte(`{}`))
		case "/c2c/download":
			encrypted, err := weixinAESECB(key, []byte("secret-file"), true)
			if err != nil {
				t.Fatalf("encrypt: %v", err)
			}
			w.Header().Set("content-disposition", `filename="book.txt"`)
			_, _ = w.Write(encrypted)
		default:
			t.Errorf("unexpected path %s", r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
		}
	})

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "weixin_bot.get_updates", Credentials: weixinBotTestCredential,
	})
	if err != nil || out.(map[string]any)["nextCursor"] != "cursor-2" {
		t.Fatalf("get_updates = %#v, %v", out, err)
	}
	out, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "weixin_bot.send_message", Credentials: weixinBotTestCredential,
		Input: map[string]any{"toUserId": "u1", "contextToken": "ctx", "text": "hello"},
	})
	if err != nil || out.(map[string]any)["messageId"] != "m-1" {
		t.Fatalf("send_message = %#v, %v", out, err)
	}
	out, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "weixin_bot.send_typing", Credentials: weixinBotTestCredential,
		Input: map[string]any{"userId": "u1", "contextToken": "ctx", "status": "typing"},
	})
	if err != nil || out.(map[string]any)["status"] != "typing" {
		t.Fatalf("send_typing = %#v, %v", out, err)
	}
	out, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "weixin_bot.send_media", Credentials: weixinBotTestCredential,
		Input: map[string]any{
			"toUserId": "u1", "contextToken": "ctx", "mediaType": "file",
			"file": map[string]any{"name": "a.txt", "content_base64": base64.StdEncoding.EncodeToString([]byte("hello"))},
		},
	})
	if err != nil || out.(map[string]any)["messageId"] != "m-2" {
		t.Fatalf("send_media = %#v, %v", out, err)
	}
	out, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "weixin_bot.download_media", Credentials: weixinBotTestCredential,
		Input: map[string]any{"item": map[string]any{
			"type": 4,
			"file_item": map[string]any{
				"file_name": "a.txt",
				"media": map[string]any{
					"encrypt_query_param": "download-param",
					"aes_key":             base64.StdEncoding.EncodeToString([]byte(hex.EncodeToString(key))),
				},
			},
		}},
	})
	if err != nil {
		t.Fatalf("download_media: %v", err)
	}
	file := out.(map[string]any)["file"].(map[string]any)
	if file["name"] != "book.txt" || fmt.Sprint(file["sizeBytes"]) != fmt.Sprint(len("secret-file")) {
		t.Fatalf("download_media file = %#v", file)
	}
}

func TestWeixinBotErrors(t *testing.T) {
	t.Parallel()

	executor := newWeixinBotTestExecutor(t, func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"ret":-14,"errmsg":"token bot-secret expired"}`))
	})
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "weixin_bot.get_updates", Credentials: weixinBotTestCredential,
	})
	providertest.AssertRuntimeCode(t, err, "provider_error")
	if strings.Contains(err.Error(), "bot-secret") {
		t.Fatalf("secret leaked: %v", err)
	}
	for _, credential := range []string{``, `not-json`, `{"botToken":"t"}`, `{}`} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "weixin_bot.get_updates", Credentials: credential,
		})
		providertest.RequireRuntimeStatus(t, err, "connection_credential_invalid", 422)
	}
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "weixin_bot.send_typing", Credentials: weixinBotTestCredential,
		Input: map[string]any{"userId": "u1", "contextToken": "ctx", "status": "stop"},
	})
	providertest.AssertRuntimeCode(t, err, "invalid_input")
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "weixin_bot.unknown"})
	providertest.AssertRuntimeCode(t, err, "action_not_found")
}
