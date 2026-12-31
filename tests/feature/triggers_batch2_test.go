package feature_test

import (
	"crypto/hmac"
	"crypto/sha1"
	"crypto/sha256"
	"encoding/base64"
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

	"go.laravel.com/laraveltest"
	"go.laravel.com/model"
	"go.laravel.com/webtest"

	"app/database/factories"
	"app/models"
	"app/tests"
)

func batch2Connection(t *testing.T, client *laraveltest.Client, ws models.Workspace, provider string, auth models.ConnectionAuthType, credentials string) {
	t.Helper()
	client.Create(factories.Connection, func(c *models.Connection) {
		c.WorkspaceID = ws.ID
		c.Provider = provider
		c.Name = "default"
		c.AuthType = auth
		c.Status = models.ConnectionActive
		c.SetCredentials(credentials)
	})
}

func batch2Execute(client *laraveltest.Client, plain, service, triggerID string, body map[string]any) *webtest.Response {
	return client.WithToken(plain).PostJSON("/v1/providers/"+service+"/triggers/"+triggerID+"/execute", body)
}

func batch2Subscription(t *testing.T, client *laraveltest.Client, ws models.Workspace, triggerID string) *models.Trigger {
	t.Helper()
	rows, err := model.Query[models.Trigger]().Scope(models.TriggerForWorkspace(ws.ID)).WhereEq("trigger_id", triggerID).Get(client.Context())
	if err != nil || len(rows) != 1 {
		t.Fatalf("subscriptions for %s = %+v err=%v", triggerID, rows, err)
	}
	return &rows[0]
}

func batch2Base64HMAC(secret string, body []byte) string {
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write(body)
	return base64.StdEncoding.EncodeToString(mac.Sum(nil))
}

func batch2HexHMAC(secret string, body []byte, useSHA1 bool) string {
	if useSHA1 {
		mac := hmac.New(sha1.New, []byte(secret))
		mac.Write(body)
		return hex.EncodeToString(mac.Sum(nil))
	}
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write(body)
	return hex.EncodeToString(mac.Sum(nil))
}

// BDD trigger-subscriptions.feature: managed webhook reconcile and signed
// receive for stripe.on_event.
func TestStripeOnEventTriggerReconcileAndReceive(t *testing.T) {
	client := tests.New(t)
	ws := client.Create(factories.Workspace)
	batch2Connection(t, client, ws, "stripe", models.AuthAPIKey, `{"apiKey":"sk_batch2"}`)
	_, plain := triggerToken(t, client, ws, []string{"stripe.on_event"})

	var mu sync.Mutex
	endpoints := []map[string]any{}
	created := url.Values{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("authorization") != "Bearer sk_batch2" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		raw, _ := io.ReadAll(r.Body)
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
			created, _ = url.ParseQuery(string(raw))
			endpoints = append(endpoints, map[string]any{"id": "we_b2", "url": created.Get("url")})
			_, _ = w.Write([]byte(`{"id":"we_b2","secret":"whsec_batch2"}`))
		case r.Method == http.MethodPost && r.URL.Path == "/v1/webhook_endpoints/we_b2":
			_, _ = w.Write([]byte(`{"id":"we_b2"}`))
		case r.Method == http.MethodDelete && r.URL.Path == "/v1/webhook_endpoints/we_b2":
			endpoints = nil
			_, _ = w.Write([]byte(`{"deleted":true}`))
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(server.Close)
	routeDefaultClient(t, server)

	createdOut := batch2Execute(client, plain, "stripe", "stripe.on_event", map[string]any{
		"operation": "reconcile",
		"config": map[string]any{
			"events": []any{"payment_intent.succeeded"}, "apiVersion": "", "includeConnectedAccounts": false,
		},
		"endpointUrl": "https://flow.example/hook", "requestKey": "stripe-b2-1", "active": true,
	})
	createdOut.AssertStatus(200)
	if !strings.Contains(createdOut.Body, `"outcome":"ready"`) {
		t.Fatalf("reconcile = %s", createdOut.Body)
	}
	mu.Lock()
	if len(endpoints) != 1 || !strings.HasPrefix(created.Get("url"), "https://flow.example/hook?connector_subscription=") {
		t.Fatalf("endpoints = %+v form = %+v", endpoints, created)
	}
	mu.Unlock()

	subscription := batch2Subscription(t, client, ws, "stripe.on_event")
	if strings.Contains(subscription.Subscription.V["secret"].(string), "whsec_batch2") {
		t.Fatalf("secret stored in plaintext: %+v", subscription.Subscription.V)
	}
	body := []byte(`{"id":"evt_b2","type":"payment_intent.succeeded","livemode":false}`)
	timestamp := strconv.FormatInt(time.Now().Unix(), 10)
	mac := hmac.New(sha256.New, []byte("whsec_batch2"))
	mac.Write([]byte(timestamp + "."))
	mac.Write(body)
	signature := "t=" + timestamp + ",v1=" + hex.EncodeToString(mac.Sum(nil))
	receive := func(sig string) *webtest.Response {
		return batch2Execute(client, plain, "stripe", "stripe.on_event", map[string]any{
			"operation": "receive", "subscriptionId": subscription.ID,
			"config":  map[string]any{"events": []any{"payment_intent.succeeded"}},
			"headers": map[string]string{"stripe-signature": sig},
			"query":   map[string]string{"connector_subscription": *subscription.CallbackNonce},
			"rawBody": base64.StdEncoding.EncodeToString(body),
			"payload": map[string]any{"id": "evt_b2", "type": "payment_intent.succeeded", "livemode": false},
			"admit":   true, "current": true,
		})
	}
	valid := receive(signature)
	valid.AssertStatus(200)
	if !strings.Contains(valid.Body, `"outcome":"event"`) || !strings.Contains(valid.Body, `"dedupeKey":"evt_b2"`) {
		t.Fatalf("receive = %s", valid.Body)
	}
	invalid := receive("t=" + timestamp + ",v1=" + strings.Repeat("0", 64))
	invalid.AssertStatus(200)
	if !strings.Contains(invalid.Body, `"status":404`) {
		t.Fatalf("bad signature = %s", invalid.Body)
	}
}

// BDD trigger-subscriptions.feature: managed webhook reconcile and signed
// receive for tally.on_form_response.
func TestTallyOnFormResponseTriggerReconcileAndReceive(t *testing.T) {
	client := tests.New(t)
	ws := client.Create(factories.Workspace)
	batch2Connection(t, client, ws, "tally", models.AuthAPIKey, `{"apiKey":"tally_batch2"}`)
	_, plain := triggerToken(t, client, ws, []string{"tally.on_form_response"})

	var mu sync.Mutex
	created := map[string]any{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("authorization") != "Bearer tally_batch2" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		w.Header().Set("content-type", "application/json")
		mu.Lock()
		defer mu.Unlock()
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/webhooks":
			_, _ = w.Write([]byte(`{"webhooks":[],"hasMore":false,"page":1}`))
		case r.Method == http.MethodPost && r.URL.Path == "/webhooks":
			created = map[string]any{}
			_ = json.NewDecoder(r.Body).Decode(&created)
			_, _ = w.Write([]byte(`{"id":"wh_b2"}`))
		case r.Method == http.MethodPatch && r.URL.Path == "/webhooks/wh_b2":
			_, _ = w.Write([]byte(`{"id":"wh_b2"}`))
		case r.Method == http.MethodDelete && r.URL.Path == "/webhooks/wh_b2":
			w.WriteHeader(http.StatusNoContent)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(server.Close)
	routeDefaultClient(t, server)

	createdOut := batch2Execute(client, plain, "tally", "tally.on_form_response", map[string]any{
		"operation": "reconcile", "config": map[string]any{"formId": "form_b2"},
		"endpointUrl": "https://flow.example/hook", "requestKey": "tally-b2-1", "active": true,
	})
	createdOut.AssertStatus(200)
	if !strings.Contains(createdOut.Body, `"outcome":"ready"`) {
		t.Fatalf("reconcile = %s", createdOut.Body)
	}
	subscription := batch2Subscription(t, client, ws, "tally.on_form_response")
	secret := subscription.DecryptedCallbackSecret()
	mu.Lock()
	if created["formId"] != "form_b2" || created["signingSecret"] != secret {
		t.Fatalf("created = %+v secret = %q", created, secret)
	}
	mu.Unlock()

	body := []byte(`{"eventType":"FORM_RESPONSE","eventId":"evt_tally","createdAt":"2026-01-01T00:00:00Z","data":{"formId":"form_b2","submissionId":"sub_1","responseId":"res_1","fields":[{"key":"q1","type":"TEXT","label":"Name","value":"Ada"}]}}`)
	var payload map[string]any
	_ = json.Unmarshal(body, &payload)
	receive := func(sig string) *webtest.Response {
		return batch2Execute(client, plain, "tally", "tally.on_form_response", map[string]any{
			"operation": "receive", "subscriptionId": subscription.ID,
			"config":  map[string]any{"formId": "form_b2"},
			"headers": map[string]string{"tally-signature": sig},
			"query":   map[string]string{"connector_subscription": *subscription.CallbackNonce},
			"rawBody": base64.StdEncoding.EncodeToString(body), "payload": payload,
			"admit": true, "current": true,
		})
	}
	valid := receive(batch2Base64HMAC(secret, body))
	valid.AssertStatus(200)
	if !strings.Contains(valid.Body, `"outcome":"event"`) || !strings.Contains(valid.Body, `"dedupeKey":"evt_tally"`) {
		t.Fatalf("receive = %s", valid.Body)
	}
	invalid := receive(batch2Base64HMAC("wrong", body))
	invalid.AssertStatus(200)
	if !strings.Contains(invalid.Body, `"status":401`) {
		t.Fatalf("bad signature = %s", invalid.Body)
	}
}

// BDD trigger-subscriptions.feature: managed webhook reconcile and secret-token
// verification for telegram.on_update.
func TestTelegramOnUpdateTriggerReconcileAndReceive(t *testing.T) {
	client := tests.New(t)
	ws := client.Create(factories.Workspace)
	batch2Connection(t, client, ws, "telegram", models.AuthAPIKey, `{"apiKey":"tg_batch2"}`)
	_, plain := triggerToken(t, client, ws, []string{"telegram.on_update"})

	var mu sync.Mutex
	currentURL := ""
	setWebhook := map[string]any{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasPrefix(r.URL.Path, "/bottg_batch2/") {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("content-type", "application/json")
		mu.Lock()
		defer mu.Unlock()
		switch strings.TrimPrefix(r.URL.Path, "/bottg_batch2/") {
		case "getWebhookInfo":
			_, _ = w.Write([]byte(`{"ok":true,"result":{"url":"` + currentURL + `"}}`))
		case "setWebhook":
			setWebhook = map[string]any{}
			_ = json.NewDecoder(r.Body).Decode(&setWebhook)
			currentURL, _ = setWebhook["url"].(string)
			_, _ = w.Write([]byte(`{"ok":true,"result":true}`))
		case "deleteWebhook":
			currentURL = ""
			_, _ = w.Write([]byte(`{"ok":true,"result":true}`))
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(server.Close)
	routeDefaultClient(t, server)

	config := map[string]any{"updates": []any{"message"}, "chatIds": []any{}, "userIds": []any{}, "dropPendingUpdates": true}
	createdOut := batch2Execute(client, plain, "telegram", "telegram.on_update", map[string]any{
		"operation": "reconcile", "config": config,
		"endpointUrl": "https://flow.example/hook", "requestKey": "tg-b2-1", "active": true,
	})
	createdOut.AssertStatus(200)
	if !strings.Contains(createdOut.Body, `"outcome":"ready"`) {
		t.Fatalf("reconcile = %s", createdOut.Body)
	}
	subscription := batch2Subscription(t, client, ws, "telegram.on_update")
	secret := subscription.DecryptedCallbackSecret()
	mu.Lock()
	if setWebhook["secret_token"] != secret {
		t.Fatalf("setWebhook = %+v secret = %q", setWebhook, secret)
	}
	mu.Unlock()

	payload := map[string]any{"update_id": float64(7), "message": map[string]any{"text": "hello"}}
	receive := func(token string) *webtest.Response {
		return batch2Execute(client, plain, "telegram", "telegram.on_update", map[string]any{
			"operation": "receive", "subscriptionId": subscription.ID,
			"config":  config,
			"headers": map[string]string{"x-telegram-bot-api-secret-token": token},
			"query":   map[string]string{"connector_subscription": *subscription.CallbackNonce},
			"payload": payload, "admit": true, "current": true,
		})
	}
	valid := receive(secret)
	valid.AssertStatus(200)
	if !strings.Contains(valid.Body, `"outcome":"event"`) || !strings.Contains(valid.Body, `"dedupeKey":"7"`) {
		t.Fatalf("receive = %s", valid.Body)
	}
	invalid := receive("wrong")
	invalid.AssertStatus(200)
	if !strings.Contains(invalid.Body, `"status":404`) {
		t.Fatalf("bad secret = %s", invalid.Body)
	}
}

// BDD trigger-subscriptions.feature: managed webhook reconcile and SHA-1 HMAC
// receive for vercel.on_deployment_event.
func TestVercelOnDeploymentEventTriggerReconcileAndReceive(t *testing.T) {
	client := tests.New(t)
	ws := client.Create(factories.Workspace)
	batch2Connection(t, client, ws, "vercel", models.AuthAPIKey, `{"apiKey":"vc_batch2"}`)
	_, plain := triggerToken(t, client, ws, []string{"vercel.on_deployment_event"})

	var mu sync.Mutex
	hooks := []map[string]any{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("authorization") != "Bearer vc_batch2" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		w.Header().Set("content-type", "application/json")
		mu.Lock()
		defer mu.Unlock()
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/v1/webhooks":
			_ = json.NewEncoder(w).Encode(hooks)
		case r.Method == http.MethodPost && r.URL.Path == "/v1/webhooks":
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			hooks = append(hooks, map[string]any{
				"id": "hook_b2", "url": body["url"], "ownerId": "team_b2",
				"projectIds": body["projectIds"], "events": body["events"],
			})
			_, _ = w.Write([]byte(`{"id":"hook_b2","secret":"vc_secret_b2"}`))
		case r.Method == http.MethodDelete && r.URL.Path == "/v1/webhooks/hook_b2":
			hooks = nil
			w.WriteHeader(http.StatusNoContent)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(server.Close)
	routeDefaultClient(t, server)

	config := map[string]any{"teamId": "team_b2", "projectId": "prj_b2", "environment": "production"}
	createdOut := batch2Execute(client, plain, "vercel", "vercel.on_deployment_event", map[string]any{
		"operation": "reconcile", "config": config,
		"endpointUrl": "https://flow.example/hook", "requestKey": "vc-b2-1", "active": true,
	})
	createdOut.AssertStatus(200)
	if !strings.Contains(createdOut.Body, `"outcome":"ready"`) {
		t.Fatalf("reconcile = %s", createdOut.Body)
	}
	subscription := batch2Subscription(t, client, ws, "vercel.on_deployment_event")
	if strings.Contains(subscription.Subscription.V["secret"].(string), "vc_secret_b2") {
		t.Fatal("Vercel signing secret stored in plaintext")
	}

	body := []byte(`{"id":"evt_vc","type":"deployment.ready","payload":{"team":{"id":"team_b2"},"project":{"id":"prj_b2"},"target":"production","deployment":{"id":"dpl_b2"}}}`)
	var payload map[string]any
	_ = json.Unmarshal(body, &payload)
	receive := func(sig string) *webtest.Response {
		return batch2Execute(client, plain, "vercel", "vercel.on_deployment_event", map[string]any{
			"operation": "receive", "subscriptionId": subscription.ID,
			"config":  config,
			"headers": map[string]string{"x-vercel-signature": sig},
			"query":   map[string]string{"connector_subscription": *subscription.CallbackNonce},
			"rawBody": base64.StdEncoding.EncodeToString(body), "payload": payload,
			"admit": true, "current": true,
		})
	}
	valid := receive(batch2HexHMAC("vc_secret_b2", body, true))
	valid.AssertStatus(200)
	if !strings.Contains(valid.Body, `"outcome":"event"`) || !strings.Contains(valid.Body, `"dedupeKey":"evt_vc"`) {
		t.Fatalf("receive = %s", valid.Body)
	}
	invalid := receive(strings.Repeat("0", 40))
	invalid.AssertStatus(200)
	if !strings.Contains(invalid.Body, `"status":401`) {
		t.Fatalf("bad signature = %s", invalid.Body)
	}
}

// BDD trigger-subscriptions.feature: managed webhook reconcile and callback
// secret verification for shopify.on_shop_event.
func TestShopifyOnShopEventTriggerReconcileAndReceive(t *testing.T) {
	client := tests.New(t)
	ws := client.Create(factories.Workspace)
	batch2Connection(t, client, ws, "shopify", models.AuthOAuth2, `{"accessToken":"shp_batch2"}`)
	_, plain := triggerToken(t, client, ws, []string{"shopify.on_shop_event"})

	var mu sync.Mutex
	hooks := []map[string]any{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("authorization") != "Bearer shp_batch2" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		w.Header().Set("content-type", "application/json")
		mu.Lock()
		defer mu.Unlock()
		switch {
		case r.Method == http.MethodGet && strings.HasSuffix(r.URL.Path, "/webhooks.json"):
			_ = json.NewEncoder(w).Encode(map[string]any{"webhooks": hooks})
		case r.Method == http.MethodPost && strings.HasSuffix(r.URL.Path, "/webhooks.json"):
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			hook, _ := body["webhook"].(map[string]any)
			id := len(hooks) + 1
			hooks = append(hooks, map[string]any{"id": id, "address": hook["address"], "topic": hook["topic"]})
			_, _ = w.Write([]byte(`{"webhook":{"id":` + strconv.Itoa(id) + `}}`))
		case r.Method == http.MethodDelete && strings.HasPrefix(r.URL.Path, "/webhooks/") && strings.HasSuffix(r.URL.Path, ".json"):
			w.WriteHeader(http.StatusNoContent)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(server.Close)
	routeDefaultClient(t, server)

	config := map[string]any{"topics": []any{"orders/create"}}
	createdOut := batch2Execute(client, plain, "shopify", "shopify.on_shop_event", map[string]any{
		"operation": "reconcile", "config": config,
		"endpointUrl": "https://flow.example/hook", "requestKey": "shp-b2-1", "active": true,
	})
	createdOut.AssertStatus(200)
	if !strings.Contains(createdOut.Body, `"outcome":"ready"`) {
		t.Fatalf("reconcile = %s", createdOut.Body)
	}
	subscription := batch2Subscription(t, client, ws, "shopify.on_shop_event")
	secret := subscription.DecryptedCallbackSecret()
	mu.Lock()
	if len(hooks) != 1 || !strings.Contains(hooks[0]["address"].(string), "open_flow_callback="+secret) {
		t.Fatalf("hooks = %+v secret = %q", hooks, secret)
	}
	mu.Unlock()

	receive := func(callback string) *webtest.Response {
		return batch2Execute(client, plain, "shopify", "shopify.on_shop_event", map[string]any{
			"operation": "receive", "subscriptionId": subscription.ID,
			"config": config,
			"query":  map[string]string{"open_flow_callback": callback, "connector_subscription": *subscription.CallbackNonce},
			"headers": map[string]string{
				"x-shopify-topic": "orders/create", "x-shopify-webhook-id": "wid_b2",
				"x-shopify-shop-domain": "acme.myshopify.com", "x-shopify-api-version": "2025-01",
			},
			"payload": map[string]any{"id": float64(9)}, "admit": true, "current": true,
		})
	}
	valid := receive(secret)
	valid.AssertStatus(200)
	if !strings.Contains(valid.Body, `"outcome":"event"`) || !strings.Contains(valid.Body, `"dedupeKey":"wid_b2"`) {
		t.Fatalf("receive = %s", valid.Body)
	}
	invalid := receive("wrong")
	invalid.AssertStatus(200)
	if !strings.Contains(invalid.Body, `"status":404`) {
		t.Fatalf("bad callback = %s", invalid.Body)
	}
}

// BDD trigger-subscriptions.feature: managed webhook reconcile and signed
// receive for woocommerce.on_store_event.
func TestWooCommerceOnStoreEventTriggerReconcileAndReceive(t *testing.T) {
	client := tests.New(t)
	ws := client.Create(factories.Workspace)
	batch2Connection(t, client, ws, "woocommerce", models.AuthCustomCredential,
		`{"storeUrl":"https://store.example","consumerKey":"ck_b2","consumerSecret":"cs_b2"}`)
	_, plain := triggerToken(t, client, ws, []string{"woocommerce.on_store_event"})

	var mu sync.Mutex
	hooks := []map[string]any{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		expected := "Basic " + base64.StdEncoding.EncodeToString([]byte("ck_b2:cs_b2"))
		if r.Header.Get("authorization") != expected {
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
			_, _ = w.Write([]byte(`{"id":10}`))
		case r.Method == http.MethodDelete && strings.HasPrefix(r.URL.Path, "/wp-json/wc/v3/webhooks/"):
			w.WriteHeader(http.StatusNoContent)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(server.Close)
	routeDefaultClient(t, server)

	config := map[string]any{"events": []any{"order.created"}, "webhookName": "OOMOL Trigger"}
	createdOut := batch2Execute(client, plain, "woocommerce", "woocommerce.on_store_event", map[string]any{
		"operation": "reconcile", "config": config,
		"endpointUrl": "https://flow.example/hook", "requestKey": "wc-b2-1", "active": true,
	})
	createdOut.AssertStatus(200)
	if !strings.Contains(createdOut.Body, `"outcome":"ready"`) {
		t.Fatalf("reconcile = %s", createdOut.Body)
	}
	subscription := batch2Subscription(t, client, ws, "woocommerce.on_store_event")
	secret := subscription.DecryptedCallbackSecret()

	body := []byte(`{"id":99}`)
	receive := func(sig string) *webtest.Response {
		return batch2Execute(client, plain, "woocommerce", "woocommerce.on_store_event", map[string]any{
			"operation": "receive", "subscriptionId": subscription.ID,
			"config": config,
			"headers": map[string]string{
				"x-wc-webhook-signature": sig, "x-wc-webhook-topic": "order.created",
				"x-wc-webhook-delivery-id": "del_b2", "x-wc-webhook-resource": "order",
			},
			"query":   map[string]string{"connector_subscription": *subscription.CallbackNonce},
			"rawBody": base64.StdEncoding.EncodeToString(body),
			"payload": map[string]any{"id": float64(99)}, "admit": true, "current": true,
		})
	}
	valid := receive(batch2Base64HMAC(secret, body))
	valid.AssertStatus(200)
	if !strings.Contains(valid.Body, `"outcome":"event"`) || !strings.Contains(valid.Body, `"dedupeKey":"del_b2"`) {
		t.Fatalf("receive = %s", valid.Body)
	}
	invalid := receive(batch2Base64HMAC("wrong", body))
	invalid.AssertStatus(200)
	if !strings.Contains(invalid.Body, `"status":404`) {
		t.Fatalf("bad signature = %s", invalid.Body)
	}
}
