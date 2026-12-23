package comms

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

func newChatAPIForWhatsappTestExecutor(t *testing.T, handler http.HandlerFunc) *chatAPIForWhatsappExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)

	return &chatAPIForWhatsappExecutor{client: server.Client(), baseURL: server.URL}
}

func TestChatAPIForWhatsappActions(t *testing.T) {
	t.Parallel()

	var lastPath, lastQuery string
	var lastBody map[string]any
	executor := newChatAPIForWhatsappTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		lastPath, lastQuery = r.URL.Path, r.URL.RawQuery
		lastBody = nil
		_ = json.NewDecoder(r.Body).Decode(&lastBody)
		if r.URL.Query().Get("token") != "secret" {
			t.Errorf("token = %q", r.URL.Query().Get("token"))
		}
		switch r.URL.Path {
		case "/instance123/status":
			_, _ = io.WriteString(w, `{"accountStatus":"authenticated","qrCode":"base64","extra":true}`)
		case "/instance123/settings":
			_, _ = io.WriteString(w, `{"webhookUrl":"https://hook","ackNotificationsOn":true,"proxy":"socks5://p"}`)
		case "/instance123/dialogs":
			_, _ = io.WriteString(w, `{"dialogs":[{"id":"1@c.us","name":"Alice","image":"https://img"}]}`)
		case "/instance123/messages":
			_, _ = io.WriteString(w, `{"messages":[{"id":"m1","body":"hi","type":"chat","fromMe":false,"time":1700000000,"chatId":"1@c.us","messageNumber":7,"senderName":"Alice"}],"lastMessageNumber":7}`)
		case "/instance123/sendMessage":
			_, _ = io.WriteString(w, `{"sent":true,"id":"m2","message":"queued"}`)
		case "/instance123/sendFile":
			_, _ = io.WriteString(w, `{"sent":true}`)
		case "/instance123/showMessagesQueue":
			_, _ = io.WriteString(w, `{"totalMessages":1,"first100":[{"id":3,"body":"queued","type":"chat","last_try":1700000000000,"metadata":{"a":1}}]}`)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	})
	ctx := context.Background()
	credentials := `{"apiKey":"secret","instanceId":"123"}`

	out, err := executor.Execute(ctx, contract.ExecuteRequest{ActionID: "chat_api_for_whatsapp.get_status", Credentials: credentials})
	if err != nil {
		t.Fatalf("get_status: %v", err)
	}
	if lastPath != "/instance123/status" {
		t.Fatalf("status path = %q", lastPath)
	}
	status := out.(map[string]any)
	if status["accountStatus"] != "authenticated" || status["qrCode"] != "base64" {
		t.Fatalf("status = %#v", status)
	}
	if status["raw"].(map[string]any)["extra"] != true {
		t.Fatalf("status raw = %#v", status["raw"])
	}

	out, err = executor.Execute(ctx, contract.ExecuteRequest{ActionID: "chat_api_for_whatsapp.get_settings", Credentials: credentials})
	if err != nil {
		t.Fatalf("get_settings: %v", err)
	}
	settings := out.(map[string]any)
	if settings["webhookUrl"] != "https://hook" || settings["ackNotificationsOn"] != true || settings["proxy"] != "socks5://p" {
		t.Fatalf("settings = %#v", settings)
	}
	if settings["chatUpdateOn"] != nil || settings["videoUploadOn"] != nil {
		t.Fatalf("missing settings should be null = %#v", settings)
	}

	out, err = executor.Execute(ctx, contract.ExecuteRequest{ActionID: "chat_api_for_whatsapp.list_chats", Credentials: credentials})
	if err != nil {
		t.Fatalf("list_chats: %v", err)
	}
	chat := out.(map[string]any)["chats"].([]any)[0].(map[string]any)
	if chat["id"] != "1@c.us" || chat["name"] != "Alice" || chat["image"] != "https://img" {
		t.Fatalf("chat = %#v", chat)
	}

	out, err = executor.Execute(ctx, contract.ExecuteRequest{
		ActionID:    "chat_api_for_whatsapp.list_messages",
		Input:       map[string]any{"lastMessageNumber": float64(7), "last": true, "chatId": "1@c.us"},
		Credentials: credentials,
	})
	if err != nil {
		t.Fatalf("list_messages: %v", err)
	}
	if lastQuery != "chatId=1%40c.us&last=true&lastMessageNumber=7&token=secret" {
		t.Fatalf("messages query = %q", lastQuery)
	}
	message := out.(map[string]any)["messages"].([]any)[0].(map[string]any)
	if message["id"] != "m1" || message["fromMe"] != false || message["messageNumber"] != int64(7) || message["time"] != int64(1700000000) {
		t.Fatalf("message = %#v", message)
	}
	if out.(map[string]any)["lastMessageNumber"] != int64(7) {
		t.Fatalf("lastMessageNumber = %#v", out)
	}

	out, err = executor.Execute(ctx, contract.ExecuteRequest{
		ActionID:    "chat_api_for_whatsapp.send_text_message",
		Input:       map[string]any{"phone": "15551234567", "text": "hello"},
		Credentials: credentials,
	})
	if err != nil {
		t.Fatalf("send_text: %v", err)
	}
	if lastPath != "/instance123/sendMessage" || lastBody["phone"] != "15551234567" || lastBody["body"] != "hello" {
		t.Fatalf("send text = %s %#v", lastPath, lastBody)
	}
	if out.(map[string]any)["sent"] != true || out.(map[string]any)["id"] != "m2" {
		t.Fatalf("send status = %#v", out)
	}

	if _, err := executor.Execute(ctx, contract.ExecuteRequest{
		ActionID:    "chat_api_for_whatsapp.send_file_by_url",
		Input:       map[string]any{"chatId": "1@c.us", "fileUrl": "https://file", "filename": "invoice.pdf", "caption": "cap"},
		Credentials: credentials,
	}); err != nil {
		t.Fatalf("send file: %v", err)
	}
	if lastPath != "/instance123/sendFile" || lastBody["body"] != "https://file" || lastBody["filename"] != "invoice.pdf" || lastBody["caption"] != "cap" {
		t.Fatalf("send file = %s %#v", lastPath, lastBody)
	}

	out, err = executor.Execute(ctx, contract.ExecuteRequest{ActionID: "chat_api_for_whatsapp.list_messages_queue", Credentials: credentials})
	if err != nil {
		t.Fatalf("queue: %v", err)
	}
	queue := out.(map[string]any)
	if queue["totalMessages"] != int64(1) {
		t.Fatalf("queue = %#v", queue)
	}
	queued := queue["first100"].([]any)[0].(map[string]any)
	if queued["id"] != int64(3) || queued["lastTry"] != int64(1700000000000) || queued["metadata"].(map[string]any)["a"] != float64(1) {
		t.Fatalf("queued = %#v", queued)
	}
}

func TestChatAPIForWhatsappErrors(t *testing.T) {
	t.Parallel()

	status := http.StatusOK
	executor := newChatAPIForWhatsappTestExecutor(t, func(w http.ResponseWriter, _ *http.Request) {
		if status != http.StatusOK {
			w.WriteHeader(status)
			_, _ = io.WriteString(w, `{"error":"upstream said no"}`)
			return
		}
		_, _ = io.WriteString(w, `{"accountStatus":"authenticated"}`)
	})
	ctx := context.Background()
	credentials := `{"apiKey":"secret","instanceId":"123"}`

	for _, test := range []struct {
		action string
		input  map[string]any
	}{
		{"chat_api_for_whatsapp.send_text_message", map[string]any{"text": "hello"}},
		{"chat_api_for_whatsapp.send_text_message", map[string]any{"chatId": "1", "phone": "2", "text": "hello"}},
		{"chat_api_for_whatsapp.send_text_message", map[string]any{"chatId": "1"}},
		{"chat_api_for_whatsapp.send_file_by_url", map[string]any{"chatId": "1", "fileUrl": "https://file"}},
		{"chat_api_for_whatsapp.list_messages", map[string]any{"lastMessageNumber": "x"}},
	} {
		_, err := executor.Execute(ctx, contract.ExecuteRequest{ActionID: test.action, Input: test.input, Credentials: credentials})
		providertest.AssertRuntimeCode(t, err, "invalid_input")
	}

	_, err := executor.Execute(ctx, contract.ExecuteRequest{ActionID: "chat_api_for_whatsapp.unknown", Credentials: credentials})
	providertest.AssertRuntimeCode(t, err, "action_not_found")

	for _, credential := range []string{"", "not-json", `{"apiKey":"secret"}`, `{"apiKey":"secret","instanceId":"abc"}`} {
		_, err := executor.Execute(ctx, contract.ExecuteRequest{ActionID: "chat_api_for_whatsapp.get_status", Credentials: credential})
		providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
	}

	for _, test := range []struct {
		status int
		code   string
	}{
		{http.StatusUnauthorized, "provider_error"},
		{http.StatusForbidden, "provider_error"},
		{http.StatusPaymentRequired, "rate_limited"},
		{http.StatusTooManyRequests, "rate_limited"},
		{http.StatusBadRequest, "provider_error"},
		{http.StatusInternalServerError, "provider_error"},
	} {
		status = test.status
		_, err := executor.Execute(ctx, contract.ExecuteRequest{ActionID: "chat_api_for_whatsapp.get_status", Credentials: credentials})
		providertest.AssertRuntimeCode(t, err, test.code)
	}

	status = http.StatusOK
	executor = newChatAPIForWhatsappTestExecutor(t, func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, `not json`)
	})
	_, err = executor.Execute(ctx, contract.ExecuteRequest{ActionID: "chat_api_for_whatsapp.get_status", Credentials: credentials})
	providertest.AssertRuntimeCode(t, err, "provider_error")
}

func TestChatAPIForWhatsappIdentity(t *testing.T) {
	t.Parallel()

	status := http.StatusOK
	executor := newChatAPIForWhatsappTestExecutor(t, func(w http.ResponseWriter, _ *http.Request) {
		if status != http.StatusOK {
			w.WriteHeader(status)
			return
		}
		_, _ = io.WriteString(w, `{"accountStatus":"authenticated"}`)
	})
	credentials := `{"apiKey":"secret","instanceId":"123"}`

	identity, err := executor.QueryIdentity(context.Background(), credentials)
	if err != nil || identity != "chat_api_for_whatsapp:instance:123" {
		t.Fatalf("identity = %q, %v", identity, err)
	}

	status = http.StatusUnauthorized
	_, err = executor.QueryIdentity(context.Background(), credentials)
	providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
}
