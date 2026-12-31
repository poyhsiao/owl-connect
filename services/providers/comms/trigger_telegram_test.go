package comms

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"app/models"
	"app/services/contract"
)

func TestTelegramTriggerReconcileAndReceive(t *testing.T) {
	var mu sync.Mutex
	currentURL := ""
	setWebhook := map[string]any{}
	deleted := false
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasPrefix(r.URL.Path, "/bottest-token/") {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("content-type", "application/json")
		mu.Lock()
		defer mu.Unlock()
		switch strings.TrimPrefix(r.URL.Path, "/bottest-token/") {
		case "getWebhookInfo":
			_, _ = w.Write([]byte(`{"ok":true,"result":{"url":"` + currentURL + `"}}`))
		case "setWebhook":
			setWebhook = map[string]any{}
			_ = json.NewDecoder(r.Body).Decode(&setWebhook)
			currentURL, _ = setWebhook["url"].(string)
			_, _ = w.Write([]byte(`{"ok":true,"result":true}`))
		case "deleteWebhook":
			deleted = true
			currentURL = ""
			_, _ = w.Write([]byte(`{"ok":true,"result":true}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	executor := NewTelegramTriggerExecutor()
	executor.client = server.Client()
	executor.baseURL = server.URL
	ctx := resendTestContext(t)
	config := map[string]any{"updates": []any{"message"}, "chatIds": []any{"42"}, "userIds": []any{}, "dropPendingUpdates": true}
	base := func(active bool) contract.TriggerExecuteRequest {
		return contract.TriggerExecuteRequest{
			TriggerID: "telegram.on_update", Operation: models.TriggerReconcile,
			Credentials: `{"apiKey":"test-token"}`,
			Input: map[string]any{
				"config":         config,
				"endpointUrl":    "https://flow.example/hook",
				"callbackSecret": "cb-secret",
				"active":         active,
			},
		}
	}

	out, err := executor.Execute(ctx, base(true))
	if err != nil || out.(map[string]any)["outcome"] != "ready" {
		t.Fatalf("reconcile = %+v err=%v", out, err)
	}
	if setWebhook["url"] != "https://flow.example/hook" || setWebhook["secret_token"] != "cb-secret" ||
		setWebhook["drop_pending_updates"] != true {
		t.Fatalf("setWebhook = %+v", setWebhook)
	}
	updates, _ := setWebhook["allowed_updates"].([]any)
	if len(updates) != 1 || updates[0] != "message" {
		t.Fatalf("allowed_updates = %+v", updates)
	}

	payload := map[string]any{
		"update_id": float64(12),
		"message":   map[string]any{"chat": map[string]any{"id": float64(42)}, "from": map[string]any{"id": float64(7)}, "text": "hi"},
	}
	receive := func(token string, p map[string]any) (any, error) {
		return executor.Execute(ctx, contract.TriggerExecuteRequest{
			TriggerID: "telegram.on_update", Operation: models.TriggerReceive,
			Input: map[string]any{
				"config":         config,
				"callbackSecret": "cb-secret",
				"headers":        map[string]string{"x-telegram-bot-api-secret-token": token},
				"payload":        p,
			},
		})
	}
	valid, err := receive("cb-secret", payload)
	if err != nil {
		t.Fatalf("receive err = %v", err)
	}
	result := valid.(map[string]any)
	if result["outcome"] != "event" || result["dedupeKey"] != "12" ||
		result["outputs"].(map[string]any)["event"] != "message" {
		t.Fatalf("receive = %+v", result)
	}
	badSecret, err := receive("wrong", payload)
	if err != nil || badSecret.(map[string]any)["status"] != http.StatusNotFound {
		t.Fatalf("bad secret = %+v err=%v", badSecret, err)
	}
	noSecret, err := executor.Execute(ctx, contract.TriggerExecuteRequest{
		TriggerID: "telegram.on_update", Operation: models.TriggerReceive,
		Input: map[string]any{"config": config, "headers": map[string]string{}, "payload": payload},
	})
	if err != nil || noSecret.(map[string]any)["status"] != http.StatusNotFound {
		t.Fatalf("missing callback secret = %+v err=%v", noSecret, err)
	}
	wrongChat := map[string]any{
		"update_id": float64(13),
		"message":   map[string]any{"chat": map[string]any{"id": float64(99)}},
	}
	ignored, err := receive("cb-secret", wrongChat)
	if err != nil || ignored.(map[string]any)["outcome"] != "ignored" ||
		!strings.Contains(ignored.(map[string]any)["reason"].(string), "chat does not match") {
		t.Fatalf("wrong chat = %+v err=%v", ignored, err)
	}

	// A conflicting remote webhook URL must be rejected without overwriting it.
	mu.Lock()
	currentURL = "https://other.example/hook"
	mu.Unlock()
	if _, err := executor.Execute(ctx, base(true)); err == nil || !strings.Contains(err.Error(), "already sends updates") {
		t.Fatalf("conflict err = %v", err)
	}
	mu.Lock()
	currentURL = "https://flow.example/hook"
	mu.Unlock()

	deactivated, err := executor.Execute(ctx, base(false))
	if err != nil || deactivated.(map[string]any)["outcome"] != "ready" || !deleted {
		t.Fatalf("deactivate = %+v err=%v deleted=%v", deactivated, err, deleted)
	}
}

func TestTelegramTriggerRejectsEmptyCredential(t *testing.T) {
	var mu sync.Mutex
	hit := false
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		hit = true
		mu.Unlock()
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer server.Close()

	executor := NewTelegramTriggerExecutor()
	executor.client = server.Client()
	executor.baseURL = server.URL
	ctx := resendTestContext(t)
	for _, credentials := range []string{"", "   ", `{}`} {
		_, err := executor.Execute(ctx, contract.TriggerExecuteRequest{
			TriggerID: "telegram.on_update", Operation: models.TriggerReconcile,
			Credentials: credentials,
			Input: map[string]any{
				"config":         map[string]any{"updates": []any{"message"}},
				"endpointUrl":    "https://flow.example/hook",
				"callbackSecret": "cb-secret",
				"active":         true,
			},
		})
		if err == nil || !strings.Contains(err.Error(), "Telegram Bot Connection") {
			t.Fatalf("credentials %q err = %v", credentials, err)
		}
	}
	mu.Lock()
	defer mu.Unlock()
	if hit {
		t.Fatal("empty credential triggered a Telegram API request")
	}
}
