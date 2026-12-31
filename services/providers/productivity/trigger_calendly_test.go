package productivity

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"app/models"
	"app/services/contract"
)

func calendlyTriggerSignature(secret, timestamp string, body []byte) string {
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte(timestamp + "."))
	mac.Write(body)
	return fmt.Sprintf("t=%s,v1=%s", timestamp, hex.EncodeToString(mac.Sum(nil)))
}

func TestCalendlyTriggerReconcileAndReceive(t *testing.T) {
	var created map[string]any
	deleted := false
	hooks := []any{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("authorization") != "Bearer cal-token" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		w.Header().Set("content-type", "application/json")
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/users/me":
			_, _ = w.Write([]byte(`{"resource":{"uri":"https://api.calendly.com/users/U1","current_organization":"https://api.calendly.com/organizations/O1"}}`))
		case r.Method == http.MethodGet && r.URL.Path == "/webhook_subscriptions":
			_ = json.NewEncoder(w).Encode(map[string]any{"collection": hooks, "pagination": map[string]any{"count": len(hooks)}})
		case r.Method == http.MethodPost && r.URL.Path == "/webhook_subscriptions":
			created = map[string]any{}
			_ = json.NewDecoder(r.Body).Decode(&created)
			hooks = append(hooks, map[string]any{
				"uri": "https://api.calendly.com/webhook_subscriptions/W1", "callback_url": created["url"],
				"organization": created["organization"], "scope": created["scope"], "user": created["user"],
				"state": "active", "events": created["events"],
			})
			_, _ = w.Write([]byte(`{"resource":{"uri":"https://api.calendly.com/webhook_subscriptions/W1"}}`))
		case r.Method == http.MethodDelete && r.URL.Path == "/webhook_subscriptions/W1":
			deleted = true
			hooks = nil
			w.WriteHeader(http.StatusNoContent)
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	executor := NewCalendlyTriggerExecutor()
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
	reconcile := func(active bool, authType models.ConnectionAuthType) (any, error) {
		return executor.Execute(ctx, contract.TriggerExecuteRequest{
			TriggerID: "calendly.on_booking_event", Operation: models.TriggerReconcile,
			Credentials: `{"apiKey":"cal-token"}`, AuthType: authType,
			Input: map[string]any{
				"config":         map[string]any{"scope": "user", "eventTypes": []any{"invitee.created", "invitee.canceled"}},
				"endpointUrl":    "https://flow.example/hook",
				"callbackSecret": "cb-secret",
				"active":         active,
			},
			State: state,
		})
	}
	out, err := reconcile(true, models.AuthOAuth2)
	if err == nil {
		t.Fatalf("oauth reconcile = %+v, want permanent error", out)
	}
	out, err = reconcile(true, models.AuthAPIKey)
	if err != nil || out.(map[string]any)["outcome"] != "ready" {
		t.Fatalf("reconcile = %+v err=%v", out, err)
	}
	if subscription["hookId"] != "W1" {
		t.Fatalf("subscription = %+v", subscription)
	}
	if created["signing_key"] != "cb-secret" || created["scope"] != "user" || created["user"] != "https://api.calendly.com/users/U1" {
		t.Fatalf("created = %+v", created)
	}

	body := []byte(`{"event":"invitee.created","created_at":"2026-01-01T00:00:00Z","payload":{"uri":"https://api.calendly.com/invitees/I1","name":"Ada"}}`)
	var payload map[string]any
	_ = json.Unmarshal(body, &payload)
	now := time.Now()
	receive := func(signature string, p map[string]any) (any, error) {
		return executor.Execute(ctx, contract.TriggerExecuteRequest{
			TriggerID: "calendly.on_booking_event", Operation: models.TriggerReceive, Now: now,
			Input: map[string]any{
				"config":         map[string]any{"scope": "user", "eventTypes": []any{"invitee.created", "invitee.canceled"}},
				"callbackSecret": "cb-secret",
				"headers":        map[string]string{"calendly-webhook-signature": signature},
				"rawBody":        string(body),
				"payload":        p,
			},
			State: state,
		})
	}
	ts := fmt.Sprint(now.Unix())
	valid, err := receive(calendlyTriggerSignature("cb-secret", ts, body), payload)
	if err != nil {
		t.Fatalf("receive err = %v", err)
	}
	result := valid.(map[string]any)
	wantDedupe := `["invitee.created","https://api.calendly.com/invitees/I1","2026-01-01T00:00:00Z"]`
	if result["outcome"] != "event" || result["dedupeKey"] != wantDedupe {
		t.Fatalf("receive = %+v", result)
	}
	outputs := result["outputs"].(map[string]any)
	if outputs["inviteeUri"] != "https://api.calendly.com/invitees/I1" || outputs["createdAt"] != "2026-01-01T00:00:00Z" {
		t.Fatalf("outputs = %+v", outputs)
	}
	badSignature, err := receive(calendlyTriggerSignature("wrong", ts, body), payload)
	if err != nil || badSignature.(map[string]any)["status"] != http.StatusUnauthorized {
		t.Fatalf("bad signature = %+v err=%v", badSignature, err)
	}
	staleTS := fmt.Sprint(now.Add(-time.Hour).Unix())
	stale, err := receive(calendlyTriggerSignature("cb-secret", staleTS, body), payload)
	if err != nil || stale.(map[string]any)["status"] != http.StatusUnauthorized {
		t.Fatalf("stale = %+v err=%v", stale, err)
	}
	other := map[string]any{"event": "invitee.no_show", "created_at": "2026-01-01T00:00:00Z", "payload": map[string]any{"uri": "https://api.calendly.com/invitees/I2"}}
	if out, err := receive(calendlyTriggerSignature("cb-secret", ts, body), other); err != nil || out.(map[string]any)["outcome"] != "ignored" {
		t.Fatalf("other event = %+v err=%v", out, err)
	}

	state.Subscription = subscription
	out, err = reconcile(false, models.AuthAPIKey)
	if err != nil || out.(map[string]any)["outcome"] != "ready" || !deleted {
		t.Fatalf("deactivate = %+v err=%v deleted=%v", out, err, deleted)
	}
}
