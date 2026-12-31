package finance

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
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

func stripeTriggerTestContext(t *testing.T) context.Context {
	t.Helper()
	cfg := config.FromEnv(config.NewEnv(map[string]string{
		"APP_KEY": "base64:AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA=",
	}))
	return laraveltest.New(t, laravel.Options{Config: cfg}).Context()
}

func readForm(r *http.Request) string {
	raw, _ := io.ReadAll(r.Body)
	return string(raw)
}

func stripeTriggerSignature(secret, timestamp string, body []byte) string {
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte(timestamp + "."))
	mac.Write(body)
	return "t=" + timestamp + ",v1=" + hex.EncodeToString(mac.Sum(nil))
}

func TestStripeTriggerReconcileAndReceive(t *testing.T) {
	var mu sync.Mutex
	var createdForm, alignedForm, createdKey string
	endpoints := []map[string]any{}
	deleted := false
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("authorization") != "Bearer sk-test" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		w.Header().Set("content-type", "application/json")
		mu.Lock()
		defer mu.Unlock()
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/v1/webhook_endpoints":
			items := make([]any, 0, len(endpoints))
			for _, endpoint := range endpoints {
				items = append(items, endpoint)
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"data": items, "has_more": false})
		case r.Method == http.MethodPost && r.URL.Path == "/v1/webhook_endpoints":
			createdForm = readForm(r)
			createdKey = r.Header.Get("Idempotency-Key")
			endpoints = append(endpoints, map[string]any{"id": "we_1", "url": "https://flow.example/hook"})
			_, _ = w.Write([]byte(`{"id":"we_1","secret":"whsec_stripe_secret"}`))
		case r.Method == http.MethodPost && r.URL.Path == "/v1/webhook_endpoints/we_1":
			alignedForm = readForm(r)
			_, _ = w.Write([]byte(`{"id":"we_1"}`))
		case r.Method == http.MethodDelete && r.URL.Path == "/v1/webhook_endpoints/we_1":
			deleted = true
			endpoints = nil
			_, _ = w.Write([]byte(`{"deleted":true}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	ctx := stripeTriggerTestContext(t)
	executor := NewStripeTriggerExecutor()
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
			TriggerID: "stripe.on_event", Operation: models.TriggerReconcile,
			Credentials: `{"apiKey":"sk-test"}`,
			Input: map[string]any{
				"config": map[string]any{
					"events":                   []any{"payment_intent.succeeded"},
					"apiVersion":               "2025-01-01.acacia",
					"includeConnectedAccounts": true,
				},
				"endpointUrl":    "https://flow.example/hook",
				"callbackSecret": "cb-secret",
				"requestKey":     "stripe-key-1",
				"idempotencyKey": "stripe-nonce-1",
				"active":         active,
			},
			State: state,
		}
	}

	out, err := executor.Execute(ctx, base(true))
	if err != nil || out.(map[string]any)["outcome"] != "ready" {
		t.Fatalf("reconcile = %+v err=%v", out, err)
	}
	if subscription["endpointId"] != "we_1" {
		t.Fatalf("saved subscription = %+v", subscription)
	}
	stored, _ := subscription["secret"].(string)
	if stored == "" || stored == "whsec_stripe_secret" {
		t.Fatalf("signing secret is not ciphertext: %q", stored)
	}
	secret, err := crypt.DecryptString(ctx, stored)
	if err != nil || secret != "whsec_stripe_secret" {
		t.Fatalf("decrypt secret = %q err=%v", secret, err)
	}
	values, err := url.ParseQuery(createdForm)
	if err != nil || values.Get("url") != "https://flow.example/hook" ||
		values.Get("api_version") != "2025-01-01.acacia" || values.Get("connect") != "true" ||
		values.Get("enabled_events[0]") != "payment_intent.succeeded" || createdKey != "stripe-nonce-1" {
		t.Fatalf("create form = %q key = %q err=%v", createdForm, createdKey, err)
	}
	alignValues, err := url.ParseQuery(alignedForm)
	if err != nil || alignValues.Get("disabled") != "false" || alignValues.Get("enabled_events[0]") != "payment_intent.succeeded" {
		t.Fatalf("align form = %q err=%v", alignedForm, err)
	}

	state.Subscription = subscription
	body := []byte(`{"id":"evt_1","type":"payment_intent.succeeded","livemode":true}`)
	signature := stripeTriggerSignature(secret, "1700000000", body)
	receive := func(sig string) (any, error) {
		return executor.Execute(ctx, contract.TriggerExecuteRequest{
			TriggerID: "stripe.on_event", Operation: models.TriggerReceive,
			Now: time.Unix(1700000000, 0),
			Input: map[string]any{
				"config":         map[string]any{"events": []any{"payment_intent.succeeded"}},
				"headers":        map[string]string{"stripe-signature": sig},
				"rawBody":        string(body),
				"payload":        map[string]any{"id": "evt_1", "type": "payment_intent.succeeded", "livemode": true},
				"callbackSecret": "cb-secret",
			},
			State: state,
		})
	}
	valid, err := receive(signature)
	if err != nil {
		t.Fatalf("receive err = %v", err)
	}
	result := valid.(map[string]any)
	if result["outcome"] != "event" || result["dedupeKey"] != "evt_1" {
		t.Fatalf("receive = %+v", result)
	}
	outputs := result["outputs"].(map[string]any)
	if outputs["event"] != "payment_intent.succeeded" || outputs["livemode"] != true {
		t.Fatalf("outputs = %+v", outputs)
	}
	invalid, err := receive("t=1700000000,v1=" + strings.Repeat("0", 64))
	if err != nil || invalid.(map[string]any)["status"] != http.StatusNotFound {
		t.Fatalf("bad signature = %+v err=%v", invalid, err)
	}

	deactivated, err := executor.Execute(ctx, base(false))
	if err != nil || deactivated.(map[string]any)["outcome"] != "ready" || !deleted {
		t.Fatalf("deactivate = %+v err=%v deleted=%v", deactivated, err, deleted)
	}
	if len(subscription) != 0 {
		t.Fatalf("subscription not cleared: %+v", subscription)
	}
}

func TestStripeTriggerAlignNotFoundUsesFreshCreateKeyOnRetry(t *testing.T) {
	var mu sync.Mutex
	keys := []string{}
	active := map[string]bool{}
	creates := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("authorization") != "Bearer sk-test" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		w.Header().Set("content-type", "application/json")
		mu.Lock()
		defer mu.Unlock()
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/v1/webhook_endpoints":
			items := []any{}
			for id, present := range active {
				if present {
					items = append(items, map[string]any{"id": id, "url": "https://flow.example/hook"})
				}
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"data": items, "has_more": false})
		case r.Method == http.MethodPost && r.URL.Path == "/v1/webhook_endpoints":
			creates++
			id := "we_" + strconv.Itoa(creates)
			keys = append(keys, r.Header.Get("Idempotency-Key"))
			active[id] = true
			_, _ = w.Write([]byte(`{"id":"` + id + `","secret":"whsec_` + id + `"}`))
		case r.Method == http.MethodPost && r.URL.Path == "/v1/webhook_endpoints/we_1":
			// Simulate the endpoint disappearing between creation and alignment.
			delete(active, "we_1")
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte(`{"error":{"message":"No such webhook endpoint"}}`))
		case r.Method == http.MethodPost && r.URL.Path == "/v1/webhook_endpoints/we_2":
			_, _ = w.Write([]byte(`{"id":"we_2"}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	ctx := stripeTriggerTestContext(t)
	executor := NewStripeTriggerExecutor()
	executor.client = server.Client()
	executor.baseURL = server.URL
	now := time.Unix(1700000000, 0)
	subscription := map[string]any{}
	var reconcileAt time.Time
	state := &contract.TriggerState{
		Subscription: subscription,
		SaveSubscription: func(value map[string]any, at time.Time) error {
			subscription = value
			reconcileAt = at
			return nil
		},
	}
	request := func() contract.TriggerExecuteRequest {
		state.Subscription = subscription
		return contract.TriggerExecuteRequest{
			TriggerID: "stripe.on_event", Operation: models.TriggerReconcile, Now: now,
			Credentials: `{"apiKey":"sk-test"}`,
			Input: map[string]any{
				"config":         map[string]any{"events": []any{"payment_intent.succeeded"}},
				"endpointUrl":    "https://flow.example/hook",
				"callbackSecret": "cb-secret",
				"requestKey":     "stripe-key-1",
				"idempotencyKey": "stripe-nonce-1",
				"active":         true,
			},
			State: state,
		}
	}

	out, err := executor.Execute(ctx, request())
	if err != nil || out.(map[string]any)["outcome"] != "pending" {
		t.Fatalf("first reconcile = %+v err=%v", out, err)
	}
	if !reconcileAt.Equal(now.Add(time.Minute)) {
		t.Fatalf("reconcileAt = %v, want %v", reconcileAt, now.Add(time.Minute))
	}
	freshKey, _ := subscription["createKey"].(string)
	if freshKey == "" || freshKey == "stripe-nonce-1" {
		t.Fatalf("saved subscription = %+v", subscription)
	}
	out, err = executor.Execute(ctx, request())
	if err != nil || out.(map[string]any)["outcome"] != "ready" {
		t.Fatalf("retry reconcile = %+v err=%v", out, err)
	}
	if len(keys) != 2 || keys[0] != "stripe-nonce-1" || keys[1] != freshKey {
		t.Fatalf("idempotency keys = %+v fresh=%q", keys, freshKey)
	}
	if subscription["endpointId"] != "we_2" {
		t.Fatalf("subscription = %+v", subscription)
	}
}
