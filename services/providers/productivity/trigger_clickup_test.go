package productivity

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"app/models"
	"app/services/contract"
)

func clickupTriggerSignature(secret string, body []byte) string {
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write(body)
	return hex.EncodeToString(mac.Sum(nil))
}

func TestClickUpTriggerReconcileAndReceive(t *testing.T) {
	var created, aligned map[string]any
	deleted := false
	hooks := []any{}
	sawOAuthBearer := false
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Personal tokens are sent bare; OAuth tokens keep the Bearer prefix.
		if auth := r.Header.Get("authorization"); auth == "Bearer cu-oauth" {
			sawOAuthBearer = true
		} else if auth != "clickup-key" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		w.Header().Set("content-type", "application/json")
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/team/123/webhook":
			_ = json.NewEncoder(w).Encode(map[string]any{"webhooks": hooks})
		case r.Method == http.MethodPost && r.URL.Path == "/team/123/webhook":
			created = map[string]any{}
			_ = json.NewDecoder(r.Body).Decode(&created)
			hooks = append(hooks, map[string]any{"id": "wh1", "secret": "cu-secret", "endpoint": "https://flow.example/hook", "list_id": 456})
			_, _ = w.Write([]byte(`{"webhook":{"id":"wh1","secret":"cu-secret","endpoint":"https://flow.example/hook","list_id":456}}`))
		case r.Method == http.MethodPut && r.URL.Path == "/webhook/wh1":
			aligned = map[string]any{}
			_ = json.NewDecoder(r.Body).Decode(&aligned)
			_, _ = w.Write([]byte(`{"webhook":{"id":"wh1","secret":"cu-secret"}}`))
		case r.Method == http.MethodDelete && r.URL.Path == "/webhook/wh1":
			deleted = true
			hooks = []any{}
			w.WriteHeader(http.StatusNoContent)
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	executor := NewClickupTriggerExecutor()
	executor.client = server.Client()
	executor.baseURL = server.URL
	subscription := map[string]any{}
	state := &contract.TriggerState{
		Subscription: subscription,
		SaveSubscription: func(value map[string]any, _ time.Time) error {
			subscription = value
			return nil
		},
	}
	ctx := tallyTriggerTestContext(t)
	reconcile := func(active bool) (any, error) {
		return executor.Execute(ctx, contract.TriggerExecuteRequest{
			TriggerID: "clickup.on_task_event", Operation: models.TriggerReconcile,
			Credentials: `{"apiKey":"clickup-key"}`,
			Input: map[string]any{
				"config":         map[string]any{"workspaceId": "123", "listId": "456", "eventTypes": []any{"taskCreated", "taskStatusUpdated"}},
				"endpointUrl":    "https://flow.example/hook",
				"callbackSecret": "cb-secret",
				"active":         active,
			},
			State: state,
		})
	}
	out, err := reconcile(true)
	if err != nil || out.(map[string]any)["outcome"] != "ready" {
		t.Fatalf("reconcile = %+v err=%v", out, err)
	}
	if subscription["hookId"] != "wh1" || subscription["secret"] == "cu-secret" || subscription["secret"] == nil {
		t.Fatalf("subscription = %+v", subscription)
	}
	if created["endpoint"] != "https://flow.example/hook" || created["list_id"] != float64(456) {
		t.Fatalf("created = %+v", created)
	}
	events, _ := created["events"].([]any)
	if len(events) != 2 || events[0] != "taskCreated" || aligned["status"] != "active" || aligned["list_id"] != float64(456) {
		t.Fatalf("created = %+v aligned = %+v", created, aligned)
	}

	state.Subscription = subscription
	body := []byte(`{"webhook_id":"wh1","event":"taskCreated","task_id":"t1","history_items":[{"id":"h1"}]}`)
	var payload map[string]any
	_ = json.Unmarshal(body, &payload)
	receive := func(signature string, p map[string]any, raw []byte) (any, error) {
		return executor.Execute(ctx, contract.TriggerExecuteRequest{
			TriggerID: "clickup.on_task_event", Operation: models.TriggerReceive,
			Input: map[string]any{
				"config":  map[string]any{"workspaceId": "123", "eventTypes": []any{"taskCreated", "taskStatusUpdated"}},
				"headers": map[string]string{"x-signature": signature},
				"rawBody": string(raw),
				"payload": p,
			},
			State: state,
		})
	}
	valid, err := receive(clickupTriggerSignature("cu-secret", body), payload, body)
	if err != nil {
		t.Fatalf("receive err = %v", err)
	}
	result := valid.(map[string]any)
	if result["outcome"] != "event" || result["dedupeKey"] != `["wh1","taskCreated",["h1"]]` {
		t.Fatalf("receive = %+v", result)
	}
	outputs := result["outputs"].(map[string]any)
	if outputs["event"] != "taskCreated" || outputs["taskId"] != "t1" {
		t.Fatalf("outputs = %+v", outputs)
	}
	badSignature, err := receive(clickupTriggerSignature("wrong", body), payload, body)
	if err != nil || badSignature.(map[string]any)["status"] != http.StatusUnauthorized {
		t.Fatalf("bad signature = %+v err=%v", badSignature, err)
	}
	noHistory := map[string]any{"webhook_id": "wh1", "event": "taskStatusUpdated", "task_id": "t1"}
	if out, err := receive(clickupTriggerSignature("cu-secret", body), noHistory, body); err != nil || out.(map[string]any)["status"] != http.StatusBadRequest {
		t.Fatalf("missing history = %+v err=%v", out, err)
	}
	otherHook := map[string]any{"webhook_id": "wh2", "event": "taskCreated", "task_id": "t1"}
	if out, err := receive(clickupTriggerSignature("cu-secret", body), otherHook, body); err != nil || out.(map[string]any)["outcome"] != "ignored" {
		t.Fatalf("other hook = %+v err=%v", out, err)
	}

	state.Subscription = subscription
	out, err = reconcile(false)
	if err != nil || out.(map[string]any)["outcome"] != "ready" || !deleted {
		t.Fatalf("deactivate = %+v err=%v deleted=%v", out, err, deleted)
	}
	if len(subscription) != 0 {
		t.Fatalf("subscription after deactivate = %+v", subscription)
	}

	// OAuth connections keep the Bearer prefix.
	out, err = executor.Execute(ctx, contract.TriggerExecuteRequest{
		TriggerID: "clickup.on_task_event", Operation: models.TriggerReconcile,
		Credentials: `{"accessToken":"cu-oauth"}`,
		Input: map[string]any{
			"config":         map[string]any{"workspaceId": "123", "listId": "456", "eventTypes": []any{"taskCreated"}},
			"endpointUrl":    "https://flow.example/hook",
			"callbackSecret": "cb-secret",
			"active":         true,
		},
		State: state,
	})
	if err != nil || out.(map[string]any)["outcome"] != "ready" || !sawOAuthBearer {
		t.Fatalf("oauth reconcile = %+v err=%v sawOAuthBearer=%v", out, err, sawOAuthBearer)
	}
}
