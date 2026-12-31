package finance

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

	"app/models"
	"app/services/contract"
)

func woocommerceTriggerTestContext(t *testing.T) context.Context {
	t.Helper()
	return stripeTriggerTestContext(t)
}

func woocommerceTriggerSignature(secret string, body []byte) string {
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write(body)
	return base64.StdEncoding.EncodeToString(mac.Sum(nil))
}

func TestWooCommerceTriggerReconcileAndReceive(t *testing.T) {
	var mu sync.Mutex
	hooks := []map[string]any{}
	deleted := []string{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		expectedAuth := "Basic " + base64.StdEncoding.EncodeToString([]byte("ck_x:cs_y"))
		if r.Header.Get("authorization") != expectedAuth {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		w.Header().Set("content-type", "application/json")
		mu.Lock()
		defer mu.Unlock()
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/wp-json/wc/v3/webhooks":
			_ = json.NewEncoder(w).Encode(hooks)
		case r.Method == http.MethodPost && r.URL.Path == "/wp-json/wc/v3/webhooks":
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			id := len(hooks) + 10
			hooks = append(hooks, map[string]any{"id": id, "delivery_url": body["delivery_url"], "topic": body["topic"]})
			_, _ = w.Write([]byte(`{"id":` + strconv.Itoa(id) + `}`))
		case r.Method == http.MethodPut && strings.HasPrefix(r.URL.Path, "/wp-json/wc/v3/webhooks/"):
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			id := strings.TrimPrefix(r.URL.Path, "/wp-json/wc/v3/webhooks/")
			for _, hook := range hooks {
				if hook["topic"] == body["topic"] {
					hook["delivery_url"] = body["delivery_url"]
				}
			}
			_, _ = w.Write([]byte(`{"id":` + id + `}`))
		case r.Method == http.MethodDelete && strings.HasPrefix(r.URL.Path, "/wp-json/wc/v3/webhooks/"):
			deleted = append(deleted, strings.TrimPrefix(r.URL.Path, "/wp-json/wc/v3/webhooks/"))
			w.WriteHeader(http.StatusNoContent)
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	ctx := woocommerceTriggerTestContext(t)
	executor := NewWooCommerceTriggerExecutor()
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
	config := map[string]any{"events": []any{"order.created", "product.updated"}, "webhookName": "OOMOL Trigger"}
	credentials := `{"storeUrl":"https://store.example","consumerKey":"ck_x","consumerSecret":"cs_y"}`
	base := func(active bool) contract.TriggerExecuteRequest {
		return contract.TriggerExecuteRequest{
			TriggerID: "woocommerce.on_store_event", Operation: models.TriggerReconcile,
			Credentials: credentials,
			Input: map[string]any{
				"config":         config,
				"endpointUrl":    "https://flow.example/hook",
				"callbackSecret": "cb-secret",
				"active":         active,
			},
			State: state,
		}
	}

	out, err := executor.Execute(ctx, base(true))
	if err != nil || out.(map[string]any)["outcome"] != "ready" {
		t.Fatalf("reconcile = %+v err=%v", out, err)
	}
	if len(hooks) != 2 || hooks[0]["topic"] != "order.created" || hooks[1]["topic"] != "product.updated" {
		t.Fatalf("hooks = %+v", hooks)
	}
	ids, _ := subscription["webhookIds"].([]any)
	if len(ids) != 2 || ids[0] != "10" || ids[1] != "11" {
		t.Fatalf("webhookIds = %+v", subscription)
	}

	body := []byte(`{"id":99}`)
	receive := func(signature, topic string) (any, error) {
		return executor.Execute(ctx, contract.TriggerExecuteRequest{
			TriggerID: "woocommerce.on_store_event", Operation: models.TriggerReceive,
			Input: map[string]any{
				"config":         config,
				"callbackSecret": "cb-secret",
				"headers": map[string]string{
					"x-wc-webhook-signature":   signature,
					"x-wc-webhook-topic":       topic,
					"x-wc-webhook-delivery-id": "delivery-1",
					"x-wc-webhook-event":       "created",
					"x-wc-webhook-resource":    "order",
					"x-wc-webhook-source":      "https://store.example",
					"x-wc-webhook-id":          "10",
				},
				"rawBody": string(body),
				"payload": map[string]any{"id": float64(99)},
			},
		})
	}
	valid, err := receive(woocommerceTriggerSignature("cb-secret", body), "order.created")
	if err != nil {
		t.Fatalf("receive err = %v", err)
	}
	result := valid.(map[string]any)
	if result["outcome"] != "event" || result["dedupeKey"] != "delivery-1" {
		t.Fatalf("receive = %+v", result)
	}
	outputs := result["outputs"].(map[string]any)
	if outputs["topic"] != "order.created" || outputs["resource"] != "order" || outputs["webhookId"] != "10" {
		t.Fatalf("outputs = %+v", outputs)
	}
	badSignature, err := receive(woocommerceTriggerSignature("wrong", body), "order.created")
	if err != nil || badSignature.(map[string]any)["status"] != http.StatusNotFound {
		t.Fatalf("bad signature = %+v err=%v", badSignature, err)
	}
	ignored, err := receive(woocommerceTriggerSignature("cb-secret", body), "coupon.created")
	if err != nil || ignored.(map[string]any)["outcome"] != "ignored" {
		t.Fatalf("unsubscribed topic = %+v err=%v", ignored, err)
	}

	state.Subscription = map[string]any{}
	deactivated, err := executor.Execute(ctx, base(false))
	if err != nil || deactivated.(map[string]any)["outcome"] != "ready" || len(deleted) != 2 {
		t.Fatalf("deactivate = %+v err=%v deleted=%+v", deactivated, err, deleted)
	}
}
