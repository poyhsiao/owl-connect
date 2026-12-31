package comms

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"app/models"
	"app/services/contract"
)

func zendeskTriggerSignature(secret, timestamp string, body []byte) string {
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte(timestamp))
	mac.Write(body)
	return base64.StdEncoding.EncodeToString(mac.Sum(nil))
}

func TestZendeskTriggerReconcileAndReceive(t *testing.T) {
	var created, updated map[string]any
	deleted := false
	sawBasicAuth := false
	hooks := []any{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		authorization := r.Header.Get("authorization")
		if authorization == "Basic "+base64.StdEncoding.EncodeToString([]byte("agent@example.com/token:zd-api-token")) {
			sawBasicAuth = true
		} else if authorization != "Bearer zd-token" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		w.Header().Set("content-type", "application/json")
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/api/v2/webhooks":
			_ = json.NewEncoder(w).Encode(map[string]any{"webhooks": hooks, "meta": map[string]any{"has_more": false}})
		case r.Method == http.MethodPost && r.URL.Path == "/api/v2/webhooks":
			created = map[string]any{}
			_ = json.NewDecoder(r.Body).Decode(&created)
			webhook, _ := created["webhook"].(map[string]any)
			hooks = append(hooks, map[string]any{"id": "wh1", "endpoint": webhook["endpoint"]})
			_, _ = w.Write([]byte(`{"webhook":{"id":"wh1"}}`))
		case r.Method == http.MethodPut && r.URL.Path == "/api/v2/webhooks/wh1":
			updated = map[string]any{}
			_ = json.NewDecoder(r.Body).Decode(&updated)
			_, _ = w.Write([]byte(`{"webhook":{"id":"wh1"}}`))
		case r.Method == http.MethodGet && r.URL.Path == "/api/v2/webhooks/wh1/signing_secret":
			_, _ = w.Write([]byte(`{"signing_secret":{"secret":"zd-secret"}}`))
		case r.Method == http.MethodDelete && r.URL.Path == "/api/v2/webhooks/wh1":
			deleted = true
			hooks = nil
			_, _ = w.Write([]byte(`{"deleted":true}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	executor := NewZendeskTriggerExecutor()
	executor.client = server.Client()
	executor.baseURL = server.URL
	subscription := map[string]any{}
	var state *contract.TriggerState
	state = &contract.TriggerState{
		Subscription: subscription,
		SaveSubscription: func(value map[string]any, _ time.Time) error {
			subscription = value
			state.Subscription = value
			return nil
		},
	}
	ctx := resendTestContext(t)
	events := []any{"zen:event-type:ticket.created"}
	reconcile := func(active bool) (any, error) {
		return executor.Execute(ctx, contract.TriggerExecuteRequest{
			TriggerID: "zendesk.on_event", Operation: models.TriggerReconcile,
			Credentials: `{"accessToken":"zd-token"}`,
			Input: map[string]any{
				"config":      map[string]any{"events": events},
				"endpointUrl": "https://flow.example/hook",
				"active":      active,
			},
			State: state,
		})
	}
	out, err := reconcile(true)
	if err != nil || out.(map[string]any)["outcome"] != "ready" {
		t.Fatalf("reconcile = %+v err=%v", out, err)
	}
	if subscription["webhookId"] != "wh1" || subscription["secret"] == "zd-secret" || subscription["secret"] == nil {
		t.Fatalf("subscription = %+v", subscription)
	}
	webhook, _ := created["webhook"].(map[string]any)
	if webhook["name"] != "open-flow-hook" || webhook["endpoint"] != "https://flow.example/hook" || webhook["http_method"] != "POST" {
		t.Fatalf("created = %+v", created)
	}
	// A second active reconcile updates the known webhook instead of creating another.
	out, err = reconcile(true)
	if err != nil || out.(map[string]any)["outcome"] != "ready" || updated == nil || len(hooks) != 1 {
		t.Fatalf("second reconcile = %+v err=%v updated=%+v hooks=%+v", out, err, updated, hooks)
	}

	body := []byte(`{"id":"d1","type":"zen:event-type:ticket.created","subject":"Help"}`)
	var payload map[string]any
	_ = json.Unmarshal(body, &payload)
	now := time.Now().UTC()
	receive := func(signature, timestamp string, p map[string]any) (any, error) {
		return executor.Execute(ctx, contract.TriggerExecuteRequest{
			TriggerID: "zendesk.on_event", Operation: models.TriggerReceive, Now: now,
			Input: map[string]any{
				"config":  map[string]any{"events": events},
				"headers": map[string]string{"x-zendesk-webhook-signature-timestamp": timestamp, "x-zendesk-webhook-signature": signature},
				"rawBody": string(body),
				"payload": p,
			},
			State: state,
		})
	}
	timestamp := now.Format(time.RFC3339)
	valid, err := receive(zendeskTriggerSignature("zd-secret", timestamp, body), timestamp, payload)
	if err != nil {
		t.Fatalf("receive err = %v", err)
	}
	result := valid.(map[string]any)
	if result["outcome"] != "event" || result["dedupeKey"] != "d1" {
		t.Fatalf("receive = %+v", result)
	}
	outputs := result["outputs"].(map[string]any)
	if outputs["deliveryId"] != "d1" || outputs["event"] != "zen:event-type:ticket.created" || outputs["subject"] != "Help" {
		t.Fatalf("outputs = %+v", outputs)
	}
	badSignature, err := receive(zendeskTriggerSignature("wrong", timestamp, body), timestamp, payload)
	if err != nil || badSignature.(map[string]any)["status"] != http.StatusNotFound {
		t.Fatalf("bad signature = %+v err=%v", badSignature, err)
	}
	staleTS := now.Add(-time.Hour).Format(time.RFC3339)
	stale, err := receive(zendeskTriggerSignature("zd-secret", staleTS, body), staleTS, payload)
	if err != nil || stale.(map[string]any)["status"] != http.StatusNotFound {
		t.Fatalf("stale = %+v err=%v", stale, err)
	}
	other := map[string]any{"id": "d2", "type": "zen:event-type:user.created"}
	if out, err := receive(zendeskTriggerSignature("zd-secret", timestamp, body), timestamp, other); err != nil || out.(map[string]any)["outcome"] != "ignored" {
		t.Fatalf("other event = %+v err=%v", out, err)
	}

	out, err = reconcile(false)
	if err != nil || out.(map[string]any)["outcome"] != "ready" || !deleted {
		t.Fatalf("deactivate = %+v err=%v deleted=%v", out, err, deleted)
	}
	if len(subscription) != 0 {
		t.Fatalf("subscription after deactivate = %+v", subscription)
	}

	// API-token connections authenticate with Basic <email>/token.
	out, err = executor.Execute(ctx, contract.TriggerExecuteRequest{
		TriggerID: "zendesk.on_event", Operation: models.TriggerReconcile,
		Credentials: `{"apiKey":"zd-api-token","email":"agent@example.com"}`,
		Input: map[string]any{
			"config":      map[string]any{"events": events},
			"endpointUrl": "https://flow.example/hook",
			"active":      true,
		},
		State: state,
	})
	if err != nil || out.(map[string]any)["outcome"] != "ready" || !sawBasicAuth {
		t.Fatalf("api-token reconcile = %+v err=%v sawBasicAuth=%v", out, err, sawBasicAuth)
	}
}
