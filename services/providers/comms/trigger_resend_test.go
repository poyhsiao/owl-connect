package comms

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	laravel "go.laravel.com"
	"go.laravel.com/config"
	"go.laravel.com/crypt"
	"go.laravel.com/laraveltest"

	"app/models"
	"app/services/contract"
)

func resendTestSecret() string {
	return "whsec_" + base64.StdEncoding.EncodeToString([]byte("resend-signing-secret"))
}

func resendSignature(secret, id, timestamp string, body []byte) string {
	key, _ := base64.StdEncoding.DecodeString(strings.TrimPrefix(secret, "whsec_"))
	mac := hmac.New(sha256.New, key)
	mac.Write([]byte(id + "." + timestamp + "."))
	mac.Write(body)
	return "v1," + base64.StdEncoding.EncodeToString(mac.Sum(nil))
}

func resendTestContext(t *testing.T) context.Context {
	t.Helper()
	cfg := config.FromEnv(config.NewEnv(map[string]string{
		"APP_KEY": "base64:AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA=",
	}))
	return laraveltest.New(t, laravel.Options{Config: cfg}).Context()
}

func TestResendTriggerReconcileLifecycle(t *testing.T) {
	var mu sync.Mutex
	webhooks := []map[string]any{}
	created := map[string]any{}
	aligned := map[string]any{}
	deleted := false
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("authorization") != "Bearer re-key" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		w.Header().Set("content-type", "application/json")
		mu.Lock()
		defer mu.Unlock()
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/webhooks":
			_ = json.NewEncoder(w).Encode(map[string]any{"data": webhooks, "has_more": false})
		case r.Method == http.MethodPost && r.URL.Path == "/webhooks":
			created = map[string]any{}
			_ = json.NewDecoder(r.Body).Decode(&created)
			webhooks = append(webhooks, map[string]any{"id": "wh_1", "endpoint": created["endpoint"]})
			_ = json.NewEncoder(w).Encode(map[string]any{"id": "wh_1", "signing_secret": resendTestSecret()})
		case r.Method == http.MethodGet && r.URL.Path == "/webhooks/wh_1":
			_ = json.NewEncoder(w).Encode(map[string]any{"id": "wh_1", "signing_secret": resendTestSecret()})
		case r.Method == http.MethodPatch && r.URL.Path == "/webhooks/wh_1":
			aligned = map[string]any{}
			_ = json.NewDecoder(r.Body).Decode(&aligned)
			_, _ = w.Write([]byte(`{"id":"wh_1"}`))
		case r.Method == http.MethodDelete && r.URL.Path == "/webhooks/wh_1":
			deleted = true
			w.WriteHeader(http.StatusNoContent)
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	ctx := resendTestContext(t)
	executor := NewResendTriggerExecutor()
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
	base := func(active bool) contract.TriggerExecuteRequest {
		return contract.TriggerExecuteRequest{
			TriggerID: "resend.on_email_event", Operation: models.TriggerReconcile,
			Credentials: `{"apiKey":"re-key"}`,
			Input: map[string]any{
				"config":         map[string]any{"eventTypes": []any{"email.received", "email.bounced"}},
				"endpointUrl":    "https://flow.example/hook",
				"callbackSecret": "cb-secret",
				"requestKey":     "key-1",
				"active":         active,
			},
			State: state,
		}
	}

	out, err := executor.Execute(ctx, base(true))
	if err != nil || out.(map[string]any)["outcome"] != "ready" {
		t.Fatalf("create = %+v err=%v", out, err)
	}
	mu.Lock()
	events, _ := created["events"].([]any)
	if created["endpoint"] != "https://flow.example/hook" || len(events) != 2 || aligned["status"] != "enabled" {
		t.Fatalf("create = %+v align = %+v", created, aligned)
	}
	mu.Unlock()
	if subscription["hookId"] != "wh_1" {
		t.Fatalf("subscription = %+v", subscription)
	}
	encrypted, _ := subscription["secret"].(string)
	if encrypted == "" || encrypted == resendTestSecret() {
		t.Fatalf("secret must be ciphertext at rest: %+v", subscription)
	}
	decrypted, err := crypt.DecryptString(ctx, encrypted)
	if err != nil || decrypted != resendTestSecret() {
		t.Fatalf("secret round-trip = %q err=%v", decrypted, err)
	}

	if out, err := executor.Execute(ctx, base(false)); err != nil || out.(map[string]any)["outcome"] != "ready" {
		t.Fatalf("deactivate = %+v err=%v", out, err)
	}
	mu.Lock()
	if !deleted || len(subscription) != 0 {
		t.Fatalf("deleted = %v subscription = %+v", deleted, subscription)
	}
	mu.Unlock()
}

func TestResendTriggerReceiveVerifiesSvixSignature(t *testing.T) {
	executor := NewResendTriggerExecutor()
	ctx := resendTestContext(t)
	now := time.Unix(1700000000, 0)
	timestamp := strconv.FormatInt(now.Unix(), 10)
	body := []byte(`{"type":"email.received","data":{"email_id":"email-1","created_at":"2026-01-01T00:00:00Z"}}`)
	secret := resendTestSecret()
	encryptedSecret, err := crypt.EncryptString(ctx, secret)
	if err != nil {
		t.Fatalf("encrypt secret: %v", err)
	}
	base := contract.TriggerExecuteRequest{
		TriggerID: "resend.on_email_event", Operation: models.TriggerReceive,
		Input: map[string]any{
			"config":  map[string]any{"eventTypes": []any{"email.received"}},
			"rawBody": string(body),
			"payload": map[string]any{"type": "email.received", "data": map[string]any{
				"email_id": "email-1", "created_at": "2026-01-01T00:00:00Z",
			}},
		},
		State: &contract.TriggerState{Subscription: map[string]any{"hookId": "wh_1", "secret": encryptedSecret}},
		Now:   now,
	}
	withHeaders := func(headers map[string]string) contract.TriggerExecuteRequest {
		req := base
		input := make(map[string]any, len(base.Input))
		for key, value := range base.Input {
			input[key] = value
		}
		input["headers"] = headers
		req.Input = input
		return req
	}

	out, err := executor.Execute(ctx, withHeaders(map[string]string{
		"svix-id":        "msg-1",
		"svix-timestamp": timestamp,
		"svix-signature": resendSignature(secret, "msg-1", timestamp, body),
	}))
	if err != nil {
		t.Fatalf("receive: %v", err)
	}
	record := out.(map[string]any)
	outputs := record["outputs"].(map[string]any)
	if record["outcome"] != "event" || record["dedupeKey"] != "msg-1" ||
		outputs["event"] != "email.received" || outputs["emailId"] != "email-1" || outputs["deliveryId"] != "msg-1" {
		t.Fatalf("receive = %+v", out)
	}

	// Legacy plaintext secrets must keep verifying deliveries until reconcile
	// rewrites them as ciphertext.
	legacy := withHeaders(map[string]string{
		"svix-id":        "msg-legacy",
		"svix-timestamp": timestamp,
		"svix-signature": resendSignature(secret, "msg-legacy", timestamp, body),
	})
	legacy.State = &contract.TriggerState{Subscription: map[string]any{"hookId": "wh_1", "secret": secret}}
	if out, err := executor.Execute(ctx, legacy); err != nil || out.(map[string]any)["outcome"] != "event" {
		t.Fatalf("legacy plaintext secret = %+v err=%v, want event", out, err)
	}

	if out, _ := executor.Execute(ctx, withHeaders(map[string]string{
		"svix-id": "msg-1", "svix-timestamp": timestamp, "svix-signature": "v1,invalid",
	})); out.(map[string]any)["status"] != 401 {
		t.Fatalf("bad signature = %+v, want 401", out)
	}
	stale := strconv.FormatInt(now.Unix()-301, 10)
	if out, _ := executor.Execute(ctx, withHeaders(map[string]string{
		"svix-id": "msg-1", "svix-timestamp": stale,
		"svix-signature": resendSignature(secret, "msg-1", stale, body),
	})); out.(map[string]any)["status"] != 401 {
		t.Fatalf("stale timestamp = %+v, want 401", out)
	}
	unsubscribed := withHeaders(map[string]string{
		"svix-id":        "msg-2",
		"svix-timestamp": timestamp,
		"svix-signature": resendSignature(secret, "msg-2", timestamp, body),
	})
	unsubscribed.Input["config"] = map[string]any{"eventTypes": []any{"email.bounced"}}
	if out, _ := executor.Execute(ctx, unsubscribed); out.(map[string]any)["outcome"] != "ignored" {
		t.Fatalf("unsubscribed = %+v, want ignored", out)
	}
	noSecret := withHeaders(map[string]string{})
	noSecret.State = &contract.TriggerState{Subscription: map[string]any{"hookId": "wh_1"}}
	if out, _ := executor.Execute(ctx, noSecret); out.(map[string]any)["status"] != 503 {
		t.Fatalf("missing secret = %+v, want 503", out)
	}
	foreign, err := crypt.New("base64:AQEBAQEBAQEBAQEBAQEBAQEBAQEBAQEBAQEBAQEBAQE=", crypt.AES256CBC)
	if err != nil {
		t.Fatalf("foreign encrypter: %v", err)
	}
	badCiphertext := withHeaders(map[string]string{})
	badCiphertext.State = &contract.TriggerState{Subscription: map[string]any{"hookId": "wh_1", "secret": foreign.EncryptString(secret)}}
	if out, _ := executor.Execute(ctx, badCiphertext); out.(map[string]any)["status"] != 503 {
		t.Fatalf("undecryptable stored secret = %+v, want 503", out)
	}
}
