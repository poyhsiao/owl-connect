package marketing

import (
	"context"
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
	"go.laravel.com/laraveltest"

	"app/models"
	"app/services/contract"
)

func shopifyTriggerTestContext(t *testing.T) context.Context {
	t.Helper()
	cfg := config.FromEnv(config.NewEnv(map[string]string{
		"APP_KEY": "base64:AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA=",
	}))
	return laraveltest.New(t, laravel.Options{Config: cfg}).Context()
}

func TestShopifyTriggerReconcileAndReceive(t *testing.T) {
	var mu sync.Mutex
	created := []map[string]any{}
	deleted := []string{}
	address := ""
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("x-shopify-access-token") != "shp-token" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		w.Header().Set("content-type", "application/json")
		mu.Lock()
		defer mu.Unlock()
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/webhooks.json":
			address = r.URL.Query().Get("address")
			items := make([]any, 0, len(created))
			for _, hook := range created {
				items = append(items, hook)
			}
			_, _ = w.Write([]byte(`{"webhooks":[` + strings.Join(func() []string {
				out := make([]string, 0, len(items))
				for _, item := range items {
					raw, _ := json.Marshal(item)
					out = append(out, string(raw))
				}
				return out
			}(), ",") + `]}`))
		case r.Method == http.MethodPost && r.URL.Path == "/webhooks.json":
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			hook, _ := body["webhook"].(map[string]any)
			id := len(created) + 1
			created = append(created, map[string]any{"id": id, "address": hook["address"], "topic": hook["topic"]})
			_, _ = w.Write([]byte(`{"webhook":{"id":` + strconv.Itoa(id) + `}}`))
		case r.Method == http.MethodDelete && strings.HasSuffix(r.URL.Path, ".json"):
			deleted = append(deleted, strings.TrimSuffix(strings.TrimPrefix(r.URL.Path, "/webhooks/"), ".json"))
			w.WriteHeader(http.StatusNoContent)
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	ctx := shopifyTriggerTestContext(t)
	executor := NewShopifyTriggerExecutor()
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
	config := map[string]any{"topics": []any{"orders/create", "orders/paid", "orders/create"}}
	base := func(active bool) contract.TriggerExecuteRequest {
		return contract.TriggerExecuteRequest{
			TriggerID: "shopify.on_shop_event", Operation: models.TriggerReconcile,
			Credentials: `{"accessToken":"shp-token","shopDomain":"acme.myshopify.com"}`,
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
	if len(created) != 2 || created[0]["topic"] != "orders/create" || created[1]["topic"] != "orders/paid" {
		t.Fatalf("created = %+v", created)
	}
	if address != "https://flow.example/hook?open_flow_callback=cb-secret" {
		t.Fatalf("callback address = %q", address)
	}
	ids, _ := subscription["webhookIds"].([]any)
	if len(ids) != 2 || ids[0] != "1" || ids[1] != "2" {
		t.Fatalf("webhookIds = %+v", ids)
	}

	receive := func(callback string, topic, webhookID string) (any, error) {
		return executor.Execute(ctx, contract.TriggerExecuteRequest{
			TriggerID: "shopify.on_shop_event", Operation: models.TriggerReceive,
			Input: map[string]any{
				"config":         config,
				"callbackSecret": "cb-secret",
				"query":          map[string]string{"open_flow_callback": callback},
				"headers": map[string]string{
					"x-shopify-topic":        topic,
					"x-shopify-webhook-id":   webhookID,
					"x-shopify-event-id":     "evt-1",
					"x-shopify-api-version":  "2025-01",
					"x-shopify-shop-domain":  "acme.myshopify.com",
					"x-shopify-triggered-at": "2026-01-01T00:00:00Z",
				},
				"payload": map[string]any{"id": float64(9)},
			},
		})
	}
	valid, err := receive("cb-secret", "orders/create", "wid-1")
	if err != nil {
		t.Fatalf("receive err = %v", err)
	}
	result := valid.(map[string]any)
	if result["outcome"] != "event" || result["dedupeKey"] != "evt-1" {
		t.Fatalf("receive = %+v", result)
	}
	outputs := result["outputs"].(map[string]any)
	if outputs["topic"] != "orders/create" || outputs["shopDomain"] != "acme.myshopify.com" || outputs["webhookId"] != "wid-1" {
		t.Fatalf("outputs = %+v", outputs)
	}
	badSecret, err := receive("wrong", "orders/create", "wid-1")
	if err != nil || badSecret.(map[string]any)["status"] != http.StatusNotFound {
		t.Fatalf("bad callback = %+v err=%v", badSecret, err)
	}
	noSecret, err := executor.Execute(ctx, contract.TriggerExecuteRequest{
		TriggerID: "shopify.on_shop_event", Operation: models.TriggerReceive,
		Input: map[string]any{
			"config": config, "query": map[string]string{},
			"headers": map[string]string{"x-shopify-topic": "orders/create"},
		},
	})
	if err != nil || noSecret.(map[string]any)["status"] != http.StatusNotFound {
		t.Fatalf("missing callback secret = %+v err=%v", noSecret, err)
	}
	ignored, err := receive("cb-secret", "products/create", "wid-2")
	if err != nil || ignored.(map[string]any)["outcome"] != "ignored" {
		t.Fatalf("unsubscribed topic = %+v err=%v", ignored, err)
	}
	missingEventID, err := executor.Execute(ctx, contract.TriggerExecuteRequest{
		TriggerID: "shopify.on_shop_event", Operation: models.TriggerReceive,
		Input: map[string]any{
			"config":         config,
			"callbackSecret": "cb-secret",
			"query":          map[string]string{"open_flow_callback": "cb-secret"},
			"headers":        map[string]string{"x-shopify-topic": "orders/create", "x-shopify-webhook-id": "wid-1"},
		},
	})
	if err != nil || missingEventID.(map[string]any)["status"] != http.StatusBadRequest {
		t.Fatalf("missing event id = %+v err=%v", missingEventID, err)
	}

	state.Subscription = map[string]any{}
	deactivated, err := executor.Execute(ctx, base(false))
	if err != nil || deactivated.(map[string]any)["outcome"] != "ready" || len(deleted) != 2 {
		t.Fatalf("deactivate = %+v err=%v deleted=%+v", deactivated, err, deleted)
	}
}
