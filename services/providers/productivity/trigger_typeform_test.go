package productivity

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"app/models"
	"app/services/contract"
)

func typeformTriggerSignature(secret string, body []byte) string {
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write(body)
	return "sha256=" + base64.StdEncoding.EncodeToString(mac.Sum(nil))
}

func TestTypeformTriggerReconcileAndReceive(t *testing.T) {
	var putPath string
	var putBody map[string]any
	deleted := false
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if auth := r.Header.Get("authorization"); auth != "Bearer tf-token" && auth != "Bearer tf-pat" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		w.Header().Set("content-type", "application/json")
		switch {
		case r.Method == http.MethodPut && strings.HasPrefix(r.URL.Path, "/forms/form_1/webhooks/oomol-"):
			putPath = r.URL.Path
			putBody = map[string]any{}
			_ = json.NewDecoder(r.Body).Decode(&putBody)
			_, _ = w.Write([]byte(`{"code":"SUCCESS"}`))
		case r.Method == http.MethodDelete && strings.HasPrefix(r.URL.Path, "/forms/form_1/webhooks/oomol-"):
			deleted = true
			w.WriteHeader(http.StatusNotFound)
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	executor := NewTypeformTriggerExecutor()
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
	reconcile := func(active bool, formID string) (any, error) {
		return executor.Execute(ctx, contract.TriggerExecuteRequest{
			TriggerID: "typeform.on_form_response", Operation: models.TriggerReconcile,
			Credentials: `{"accessToken":"tf-token"}`,
			Input: map[string]any{
				"config":         map[string]any{"formId": formID},
				"endpointUrl":    "https://flow.example/hook",
				"callbackSecret": "cb-secret",
				"active":         active,
			},
			State: state,
		})
	}
	out, err := reconcile(true, "form_1")
	if err != nil || out.(map[string]any)["outcome"] != "ready" {
		t.Fatalf("reconcile = %+v err=%v", out, err)
	}
	if !strings.HasPrefix(putPath, "/forms/form_1/webhooks/oomol-") || len(putPath) != len("/forms/form_1/webhooks/oomol-")+64 {
		t.Fatalf("putPath = %s", putPath)
	}
	if putBody["url"] != "https://flow.example/hook" || putBody["secret"] != "cb-secret" || putBody["enabled"] != true {
		t.Fatalf("putBody = %+v", putBody)
	}
	if subscription["tag"] != strings.TrimPrefix(putPath, "/forms/form_1/webhooks/") {
		t.Fatalf("subscription = %+v putPath = %s", subscription, putPath)
	}
	if _, err := reconcile(true, ""); err == nil {
		t.Fatal("expected permanent error for missing formId")
	}

	state.Subscription = subscription
	body := []byte(`{"event_id":"evt_1","event_type":"form_response","form_response":{"form_id":"form_1","token":"tok_1","submitted_at":"2026-01-01T00:00:00Z","answers":[{"field":{"id":"f1"},"type":"text","text":"Ada"}]}}`)
	var payload map[string]any
	_ = json.Unmarshal(body, &payload)
	receive := func(signature string, p map[string]any) (any, error) {
		return executor.Execute(ctx, contract.TriggerExecuteRequest{
			TriggerID: "typeform.on_form_response", Operation: models.TriggerReceive,
			Input: map[string]any{
				"config":         map[string]any{"formId": "form_1"},
				"callbackSecret": "cb-secret",
				"headers":        map[string]string{"typeform-signature": signature},
				"rawBody":        string(body),
				"payload":        p,
			},
			State: state,
		})
	}
	valid, err := receive(typeformTriggerSignature("cb-secret", body), payload)
	if err != nil {
		t.Fatalf("receive err = %v", err)
	}
	result := valid.(map[string]any)
	if result["outcome"] != "event" || result["dedupeKey"] != "tok_1" {
		t.Fatalf("receive = %+v", result)
	}
	response := result["outputs"].(map[string]any)["response"].(map[string]any)
	if response["eventId"] != "evt_1" || response["token"] != "tok_1" || response["form_id"] != "form_1" {
		t.Fatalf("response = %+v", response)
	}
	badSignature, err := receive(typeformTriggerSignature("wrong", body), payload)
	if err != nil || badSignature.(map[string]any)["status"] != http.StatusUnauthorized {
		t.Fatalf("bad signature = %+v err=%v", badSignature, err)
	}
	partial := map[string]any{"event_id": "evt_2", "event_type": "form_response_partial", "form_response": map[string]any{"form_id": "form_1"}}
	if out, err := receive(typeformTriggerSignature("cb-secret", body), partial); err != nil || out.(map[string]any)["outcome"] != "ignored" {
		t.Fatalf("partial = %+v err=%v", out, err)
	}
	invalid := map[string]any{"event_id": "evt_3", "event_type": "form_response", "form_response": map[string]any{"form_id": "form_1", "token": "tok_3"}}
	if out, err := receive(typeformTriggerSignature("cb-secret", body), invalid); err != nil || out.(map[string]any)["status"] != http.StatusBadRequest {
		t.Fatalf("invalid = %+v err=%v", out, err)
	}

	state.Subscription = subscription
	out, err = reconcile(false, "form_1")
	if err != nil || out.(map[string]any)["outcome"] != "ready" || !deleted {
		t.Fatalf("deactivate = %+v err=%v deleted=%v", out, err, deleted)
	}
	if len(subscription) != 0 {
		t.Fatalf("subscription after deactivate = %+v", subscription)
	}

	// Personal-access-token connections present the apiKey directly.
	out, err = executor.Execute(ctx, contract.TriggerExecuteRequest{
		TriggerID: "typeform.on_form_response", Operation: models.TriggerReconcile,
		Credentials: `{"apiKey":"tf-pat"}`,
		Input: map[string]any{
			"config":         map[string]any{"formId": "form_1"},
			"endpointUrl":    "https://flow.example/hook",
			"callbackSecret": "cb-secret",
			"active":         true,
		},
		State: state,
	})
	if err != nil || out.(map[string]any)["outcome"] != "ready" {
		t.Fatalf("api-token reconcile = %+v err=%v", out, err)
	}
}
