package productivity

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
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

func pandadocTestSignature(secret string, body []byte) string {
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write(body)
	return hex.EncodeToString(mac.Sum(nil))
}

func pandadocTestContext(t *testing.T) context.Context {
	t.Helper()
	cfg := config.FromEnv(config.NewEnv(map[string]string{
		"APP_KEY": "base64:AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA=",
	}))
	return laraveltest.New(t, laravel.Options{Config: cfg}).Context()
}

func TestPandadocTriggerReconcileLifecycle(t *testing.T) {
	var mu sync.Mutex
	items := []any{}
	created := map[string]any{}
	aligned := map[string]any{}
	deleted := false
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("authorization") != "API-Key pd-key" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		w.Header().Set("content-type", "application/json")
		mu.Lock()
		defer mu.Unlock()
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/public/v1/webhook-subscriptions":
			_ = json.NewEncoder(w).Encode(map[string]any{"items": items})
		case r.Method == http.MethodPost && r.URL.Path == "/public/v1/webhook-subscriptions":
			created = map[string]any{}
			_ = json.NewDecoder(r.Body).Decode(&created)
			items = append(items, map[string]any{"uuid": "wh1", "shared_key": "shared-1", "url": created["url"]})
			_, _ = w.Write([]byte(`{"uuid":"wh1","shared_key":"shared-1"}`))
		case r.Method == http.MethodPatch && r.URL.Path == "/public/v1/webhook-subscriptions/wh1":
			aligned = map[string]any{}
			_ = json.NewDecoder(r.Body).Decode(&aligned)
			_, _ = w.Write([]byte(`{"uuid":"wh1","shared_key":"shared-1"}`))
		case r.Method == http.MethodDelete && r.URL.Path == "/public/v1/webhook-subscriptions/wh1":
			deleted = true
			w.WriteHeader(http.StatusNoContent)
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	ctx := pandadocTestContext(t)
	executor := NewPandadocTriggerExecutor()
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
			TriggerID: "pandadoc.on_document_event", Operation: models.TriggerReconcile,
			Credentials: `{"apiKey":"pd-key"}`,
			Input: map[string]any{
				"config":         map[string]any{"completedOnly": true},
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
	if created["name"] != "OOMOL document status" || created["url"] != "https://flow.example/hook" || created["active"] != true {
		t.Fatalf("create body = %+v", created)
	}
	if aligned["url"] != "https://flow.example/hook" || aligned["active"] != true {
		t.Fatalf("align body = %+v", aligned)
	}
	mu.Unlock()
	if subscription["hookId"] != "wh1" {
		t.Fatalf("subscription = %+v", subscription)
	}
	encrypted, _ := subscription["secret"].(string)
	if encrypted == "" || encrypted == "shared-1" {
		t.Fatalf("secret must be ciphertext at rest: %+v", subscription)
	}
	decrypted, err := crypt.DecryptString(ctx, encrypted)
	if err != nil || decrypted != "shared-1" {
		t.Fatalf("secret round-trip = %q err=%v", decrypted, err)
	}

	if _, err := executor.Execute(ctx, base(false)); err != nil {
		t.Fatalf("deactivate: %v", err)
	}
	if !deleted || len(subscription) != 0 {
		t.Fatalf("deleted = %v subscription = %+v", deleted, subscription)
	}
}

func TestPandadocTriggerReceiveVerifiesSignature(t *testing.T) {
	executor := NewPandadocTriggerExecutor()
	ctx := pandadocTestContext(t)
	encryptedSecret, err := crypt.EncryptString(ctx, "shared-1")
	if err != nil {
		t.Fatalf("encrypt secret: %v", err)
	}
	payload := []any{
		map[string]any{"event": "document_state_changed", "data": map[string]any{
			"id": "doc-1", "status": "document.completed", "date_modified": "2026-01-01T00:00:00Z",
		}},
		map[string]any{"event": "document_state_changed", "data": map[string]any{
			"id": "doc-2", "status": "document.draft", "date_modified": "2026-01-01T00:00:00Z",
		}},
	}
	raw, _ := json.Marshal(payload)
	base := contract.TriggerExecuteRequest{
		TriggerID: "pandadoc.on_document_event", Operation: models.TriggerReceive,
		Input: map[string]any{
			"config":  map[string]any{"completedOnly": true},
			"rawBody": string(raw),
			"payload": payload,
			"query":   map[string]string{"signature": pandadocTestSignature("shared-1", raw)},
		},
		State: &contract.TriggerState{Subscription: map[string]any{"secret": encryptedSecret}},
	}
	out, err := executor.Execute(ctx, base)
	if err != nil {
		t.Fatalf("receive: %v", err)
	}
	record := out.(map[string]any)
	events := record["outputs"].(map[string]any)["events"].([]any)
	if record["outcome"] != "event" || len(events) != 1 {
		t.Fatalf("receive = %+v", out)
	}
	digestInput, _ := json.Marshal([]string{`["doc-1","document.completed","2026-01-01T00:00:00Z"]`})
	digest := sha256.Sum256(digestInput)
	if record["dedupeKey"] != hex.EncodeToString(digest[:]) {
		t.Fatalf("dedupeKey = %v, want signed-identity digest", record["dedupeKey"])
	}

	// Legacy plaintext secrets must keep verifying deliveries until reconcile
	// rewrites them as ciphertext.
	legacy := base
	legacy.State = &contract.TriggerState{Subscription: map[string]any{"secret": "shared-1"}}
	if out, err := executor.Execute(ctx, legacy); err != nil || out.(map[string]any)["outcome"] != "event" {
		t.Fatalf("legacy plaintext secret = %+v err=%v, want event", out, err)
	}

	bad := base
	bad.Input = map[string]any{}
	for key, value := range base.Input {
		bad.Input[key] = value
	}
	bad.Input["query"] = map[string]string{"signature": "deadbeef"}
	if out, _ := executor.Execute(ctx, bad); out.(map[string]any)["status"] != 401 {
		t.Fatalf("bad signature = %+v, want 401", out)
	}

	notArray := base
	notArray.Input = map[string]any{}
	for key, value := range base.Input {
		notArray.Input[key] = value
	}
	notArray.Input["payload"] = map[string]any{"event": "document_state_changed"}
	if out, _ := executor.Execute(ctx, notArray); out.(map[string]any)["status"] != 400 {
		t.Fatalf("non-array payload = %+v, want 400", out)
	}

	noSecret := base
	noSecret.State = &contract.TriggerState{Subscription: map[string]any{}}
	if out, _ := executor.Execute(ctx, noSecret); out.(map[string]any)["status"] != 503 {
		t.Fatalf("missing secret = %+v, want 503", out)
	}
	foreign, err := crypt.New("base64:AQEBAQEBAQEBAQEBAQEBAQEBAQEBAQEBAQEBAQEBAQE=", crypt.AES256CBC)
	if err != nil {
		t.Fatalf("foreign encrypter: %v", err)
	}
	badCiphertext := base
	badCiphertext.State = &contract.TriggerState{Subscription: map[string]any{"secret": foreign.EncryptString("shared-1")}}
	if out, _ := executor.Execute(ctx, badCiphertext); out.(map[string]any)["status"] != 503 {
		t.Fatalf("undecryptable stored secret = %+v, want 503", out)
	}
}
