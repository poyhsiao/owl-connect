package feature_test

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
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

func batch3Connection(t *testing.T, client *laraveltest.Client, ws models.Workspace, provider string, auth models.ConnectionAuthType, credentials string) {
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

func batch3Execute(client *laraveltest.Client, plain, service, triggerID string, body map[string]any) *webtest.Response {
	return client.WithToken(plain).PostJSON("/v1/providers/"+service+"/triggers/"+triggerID+"/execute", body)
}

func batch3Subscription(t *testing.T, client *laraveltest.Client, ws models.Workspace, triggerID string) *models.Trigger {
	t.Helper()
	rows, err := model.Query[models.Trigger]().Scope(models.TriggerForWorkspace(ws.ID)).WhereEq("trigger_id", triggerID).Get(client.Context())
	if err != nil || len(rows) != 1 {
		t.Fatalf("subscriptions for %s = %+v err=%v", triggerID, rows, err)
	}
	return &rows[0]
}

func batch3HexHMAC(secret string, body []byte) string {
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write(body)
	return hex.EncodeToString(mac.Sum(nil))
}

func batch3Base64HMAC(secret string, body []byte) string {
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write(body)
	return base64.StdEncoding.EncodeToString(mac.Sum(nil))
}

// BDD trigger-subscriptions.feature: managed webhook reconcile and signed
// receive for clickup.on_task_event.
func TestClickUpOnTaskEventTriggerReconcileAndReceive(t *testing.T) {
	client := tests.New(t)
	ws := client.Create(factories.Workspace)
	batch3Connection(t, client, ws, "clickup", models.AuthAPIKey, `{"apiKey":"clickup_batch3"}`)
	_, plain := triggerToken(t, client, ws, []string{"clickup.on_task_event"})

	var mu sync.Mutex
	var created map[string]any
	hooks := []any{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("authorization") != "clickup_batch3" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		w.Header().Set("content-type", "application/json")
		mu.Lock()
		defer mu.Unlock()
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/api/v2/team/123/webhook":
			_ = json.NewEncoder(w).Encode(map[string]any{"webhooks": hooks})
		case r.Method == http.MethodPost && r.URL.Path == "/api/v2/team/123/webhook":
			created = map[string]any{}
			_ = json.NewDecoder(r.Body).Decode(&created)
			hooks = append(hooks, map[string]any{"id": "wh1", "secret": "cu_batch3", "endpoint": created["endpoint"], "list_id": 456})
			_, _ = w.Write([]byte(`{"webhook":{"id":"wh1","secret":"cu_batch3"}}`))
		case r.Method == http.MethodPut && r.URL.Path == "/api/v2/webhook/wh1":
			_, _ = w.Write([]byte(`{"webhook":{"id":"wh1","secret":"cu_batch3"}}`))
		case r.Method == http.MethodDelete && r.URL.Path == "/api/v2/webhook/wh1":
			hooks = nil
			w.WriteHeader(http.StatusNoContent)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(server.Close)
	routeDefaultClient(t, server)

	config := map[string]any{"workspaceId": "123", "listId": "456", "eventTypes": []any{"taskCreated", "taskStatusUpdated"}}
	out := batch3Execute(client, plain, "clickup", "clickup.on_task_event", map[string]any{
		"operation": "reconcile", "config": config,
		"endpointUrl": "https://flow.example/hook", "requestKey": "clickup-b3-1", "active": true,
	})
	out.AssertStatus(200)
	if !strings.Contains(out.Body, `"outcome":"ready"`) || created["list_id"] != float64(456) {
		t.Fatalf("reconcile = %s created = %+v", out.Body, created)
	}
	subscription := batch3Subscription(t, client, ws, "clickup.on_task_event")
	if strings.Contains(subscription.Subscription.V["secret"].(string), "cu_batch3") {
		t.Fatalf("secret stored in plaintext: %+v", subscription.Subscription.V)
	}
	body := []byte(`{"webhook_id":"wh1","event":"taskCreated","task_id":"t1","history_items":[{"id":"h1"}]}`)
	var payload map[string]any
	_ = json.Unmarshal(body, &payload)
	receive := func(sig string) *webtest.Response {
		return batch3Execute(client, plain, "clickup", "clickup.on_task_event", map[string]any{
			"operation": "receive", "subscriptionId": subscription.ID, "config": config,
			"headers": map[string]string{"x-signature": sig},
			"query":   map[string]string{"connector_subscription": *subscription.CallbackNonce},
			"rawBody": base64.StdEncoding.EncodeToString(body),
			"payload": payload,
			"admit":   true, "current": true,
		})
	}
	valid := receive(batch3HexHMAC("cu_batch3", body))
	valid.AssertStatus(200)
	if !strings.Contains(valid.Body, `"outcome":"event"`) || !strings.Contains(valid.Body, `"taskId":"t1"`) {
		t.Fatalf("receive = %s", valid.Body)
	}
	invalid := receive(batch3HexHMAC("wrong", body))
	invalid.AssertStatus(200)
	if !strings.Contains(invalid.Body, `"status":401`) {
		t.Fatalf("bad signature = %s", invalid.Body)
	}
}

// BDD trigger-subscriptions.feature: managed webhook reconcile and signed
// receive for typeform.on_form_response.
func TestTypeformOnFormResponseTriggerReconcileAndReceive(t *testing.T) {
	client := tests.New(t)
	ws := client.Create(factories.Workspace)
	batch3Connection(t, client, ws, "typeform", models.AuthOAuth2, `{"accessToken":"tf_batch3"}`)
	_, plain := triggerToken(t, client, ws, []string{"typeform.on_form_response"})

	var mu sync.Mutex
	var putBody map[string]any
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("authorization") != "Bearer tf_batch3" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		w.Header().Set("content-type", "application/json")
		mu.Lock()
		defer mu.Unlock()
		switch {
		case r.Method == http.MethodPut && strings.HasPrefix(r.URL.Path, "/forms/form_1/webhooks/oomol-"):
			putBody = map[string]any{}
			_ = json.NewDecoder(r.Body).Decode(&putBody)
			_, _ = w.Write([]byte(`{"code":"SUCCESS"}`))
		case r.Method == http.MethodDelete && strings.HasPrefix(r.URL.Path, "/forms/form_1/webhooks/oomol-"):
			w.WriteHeader(http.StatusNotFound)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(server.Close)
	routeDefaultClient(t, server)

	config := map[string]any{"formId": "form_1"}
	out := batch3Execute(client, plain, "typeform", "typeform.on_form_response", map[string]any{
		"operation": "reconcile", "config": config,
		"endpointUrl": "https://flow.example/hook", "requestKey": "typeform-b3-1", "active": true,
	})
	out.AssertStatus(200)
	if !strings.Contains(out.Body, `"outcome":"ready"`) || putBody["enabled"] != true {
		t.Fatalf("reconcile = %s putBody = %+v", out.Body, putBody)
	}
	subscription := batch3Subscription(t, client, ws, "typeform.on_form_response")
	secret := subscription.DecryptedCallbackSecret()
	if putBody["secret"] != secret {
		t.Fatalf("putBody secret mismatch: %+v", putBody)
	}
	body := []byte(`{"event_id":"evt_1","event_type":"form_response","form_response":{"form_id":"form_1","token":"tok_1","submitted_at":"2026-01-01T00:00:00Z","answers":[{"type":"text","text":"Ada"}]}}`)
	var payload map[string]any
	_ = json.Unmarshal(body, &payload)
	receive := func(sig string) *webtest.Response {
		return batch3Execute(client, plain, "typeform", "typeform.on_form_response", map[string]any{
			"operation": "receive", "subscriptionId": subscription.ID, "config": config,
			"headers": map[string]string{"typeform-signature": sig},
			"query":   map[string]string{"connector_subscription": *subscription.CallbackNonce},
			"rawBody": base64.StdEncoding.EncodeToString(body),
			"payload": payload,
			"admit":   true, "current": true,
		})
	}
	valid := receive("sha256=" + batch3Base64HMAC(secret, body))
	valid.AssertStatus(200)
	if !strings.Contains(valid.Body, `"outcome":"event"`) || !strings.Contains(valid.Body, `"dedupeKey":"tok_1"`) {
		t.Fatalf("receive = %s", valid.Body)
	}
	invalid := receive("sha256=" + batch3Base64HMAC("wrong", body))
	invalid.AssertStatus(200)
	if !strings.Contains(invalid.Body, `"status":401`) {
		t.Fatalf("bad signature = %s", invalid.Body)
	}
}

// BDD trigger-subscriptions.feature: managed webhook reconcile and signed
// receive for calendly.on_booking_event.
func TestCalendlyOnBookingEventTriggerReconcileAndReceive(t *testing.T) {
	client := tests.New(t)
	ws := client.Create(factories.Workspace)
	batch3Connection(t, client, ws, "calendly", models.AuthAPIKey, `{"apiKey":"cal_batch3"}`)
	_, plain := triggerToken(t, client, ws, []string{"calendly.on_booking_event"})

	var mu sync.Mutex
	var created map[string]any
	hooks := []any{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("authorization") != "Bearer cal_batch3" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		w.Header().Set("content-type", "application/json")
		mu.Lock()
		defer mu.Unlock()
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
			hooks = nil
			w.WriteHeader(http.StatusNoContent)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(server.Close)
	routeDefaultClient(t, server)

	config := map[string]any{"scope": "user", "eventTypes": []any{"invitee.created", "invitee.canceled"}}
	// Reconcile with an omitted config: catalog defaults must be resolved
	// before the webhook is created and stored.
	out := batch3Execute(client, plain, "calendly", "calendly.on_booking_event", map[string]any{
		"operation": "reconcile", "config": map[string]any{},
		"endpointUrl": "https://flow.example/hook", "requestKey": "calendly-b3-1", "active": true,
	})
	out.AssertStatus(200)
	if !strings.Contains(out.Body, `"outcome":"ready"`) {
		t.Fatalf("reconcile = %s created = %+v", out.Body, created)
	}
	if created["scope"] != "user" {
		t.Fatalf("created scope = %+v, want catalog default user (created = %+v)", created["scope"], created)
	}
	createdEvents, _ := created["events"].([]any)
	if len(createdEvents) != 2 {
		t.Fatalf("created events = %+v, want catalog defaults (created = %+v)", created["events"], created)
	}
	subscription := batch3Subscription(t, client, ws, "calendly.on_booking_event")
	secret := subscription.DecryptedCallbackSecret()
	if created["signing_key"] != secret || !strings.HasPrefix(fmt.Sprint(created["url"]), "https://flow.example/hook?connector_subscription=") {
		t.Fatalf("created = %+v", created)
	}
	body := []byte(`{"event":"invitee.created","created_at":"2026-01-01T00:00:00Z","payload":{"uri":"https://api.calendly.com/invitees/I1"}}`)
	var payload map[string]any
	_ = json.Unmarshal(body, &payload)
	timestamp := strconv.FormatInt(time.Now().Unix(), 10)
	signature := func(sec string) string {
		mac := hmac.New(sha256.New, []byte(sec))
		mac.Write([]byte(timestamp + "."))
		mac.Write(body)
		return "t=" + timestamp + ",v1=" + hex.EncodeToString(mac.Sum(nil))
	}
	receive := func(sig string) *webtest.Response {
		return batch3Execute(client, plain, "calendly", "calendly.on_booking_event", map[string]any{
			"operation": "receive", "subscriptionId": subscription.ID, "config": config,
			"headers": map[string]string{"calendly-webhook-signature": sig},
			"query":   map[string]string{"connector_subscription": *subscription.CallbackNonce},
			"rawBody": base64.StdEncoding.EncodeToString(body),
			"payload": payload,
			"admit":   true, "current": true,
		})
	}
	valid := receive(signature(secret))
	valid.AssertStatus(200)
	if !strings.Contains(valid.Body, `"outcome":"event"`) || !strings.Contains(valid.Body, `"inviteeUri":"https://api.calendly.com/invitees/I1"`) {
		t.Fatalf("receive = %s", valid.Body)
	}
	invalid := receive(signature("wrong"))
	invalid.AssertStatus(200)
	if !strings.Contains(invalid.Body, `"status":401`) {
		t.Fatalf("bad signature = %s", invalid.Body)
	}
}

// BDD trigger-subscriptions.feature: managed webhook reconcile and signed
// receive for asana.on_task_event.
func TestAsanaOnTaskEventTriggerReconcileAndReceive(t *testing.T) {
	client := tests.New(t)
	ws := client.Create(factories.Workspace)
	batch3Connection(t, client, ws, "asana", models.AuthOAuth2, `{"accessToken":"asana_batch3"}`)
	_, plain := triggerToken(t, client, ws, []string{"asana.on_task_event"})

	var mu sync.Mutex
	var created map[string]any
	var handshakeBody string
	hooks := []any{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("authorization") != "Bearer asana_batch3" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		w.Header().Set("content-type", "application/json")
		mu.Lock()
		defer mu.Unlock()
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/api/1.0/projects/proj_1":
			_, _ = w.Write([]byte(`{"data":{"gid":"proj_1","workspace":{"gid":"ws_1"}}}`))
		case r.Method == http.MethodGet && r.URL.Path == "/api/1.0/webhooks":
			_ = json.NewEncoder(w).Encode(map[string]any{"data": hooks})
		case r.Method == http.MethodPost && r.URL.Path == "/api/1.0/webhooks":
			created = map[string]any{}
			_ = json.NewDecoder(r.Body).Decode(&created)
			data, _ := created["data"].(map[string]any)
			hooks = append(hooks, map[string]any{"gid": "wh1", "target": data["target"], "resource": map[string]any{"gid": "proj_1"}})
			// Asana sends its creation handshake to the callback before
			// answering this request; the subscription lease is still held
			// and no secret is saved yet.
			if rows, qerr := model.Query[models.Trigger]().WhereEq("trigger_id", "asana.on_task_event").Get(client.Context()); qerr == nil && len(rows) == 1 && rows[0].CallbackNonce != nil {
				resp := batch3Execute(client, plain, "asana", "asana.on_task_event", map[string]any{
					"operation": "receive", "subscriptionId": rows[0].ID,
					"headers": map[string]string{"x-hook-secret": "asana-secret-b3"},
					"query":   map[string]string{"connector_subscription": *rows[0].CallbackNonce},
					"rawBody": base64.StdEncoding.EncodeToString([]byte{}),
					"admit":   false, "current": true,
				})
				handshakeBody = resp.Body
			}
			w.Header().Set("X-Hook-Secret", "asana-secret-b3")
			_, _ = w.Write([]byte(`{"data":{"gid":"wh1"}}`))
		case r.Method == http.MethodDelete && r.URL.Path == "/api/1.0/webhooks/wh1":
			hooks = nil
			w.WriteHeader(http.StatusNoContent)
		case r.Method == http.MethodGet && r.URL.Path == "/api/1.0/tasks/task_1":
			_, _ = w.Write([]byte(`{"data":{"gid":"task_1","name":"Task","completed":true,"memberships":[{"project":{"gid":"proj_1"}}]}}`))
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(server.Close)
	routeDefaultClient(t, server)

	config := map[string]any{"projectId": "proj_1", "eventTypes": []any{"task.added", "task.completed"}}
	out := batch3Execute(client, plain, "asana", "asana.on_task_event", map[string]any{
		"operation": "reconcile", "config": config,
		"endpointUrl": "https://flow.example/hook", "requestKey": "asana-b3-1", "active": true,
	})
	out.AssertStatus(200)
	if !strings.Contains(out.Body, `"outcome":"ready"`) {
		t.Fatalf("reconcile = %s created = %+v handshake = %s", out.Body, created, handshakeBody)
	}
	if !strings.Contains(handshakeBody, `"status":200`) || !strings.Contains(handshakeBody, `"X-Hook-Secret":"asana-secret-b3"`) {
		t.Fatalf("handshake response = %s, want 200 echoing X-Hook-Secret", handshakeBody)
	}
	subscription := batch3Subscription(t, client, ws, "asana.on_task_event")
	if strings.Contains(subscription.Subscription.V["secret"].(string), "asana-secret-b3") {
		t.Fatalf("secret stored in plaintext: %+v", subscription.Subscription.V)
	}
	body := []byte(`{"events":[{"action":"added","created_at":"2026-01-01T00:00:00Z","resource":{"gid":"task_1","resource_type":"task"},"parent":{"gid":"proj_1"}}]}`)
	var payload map[string]any
	_ = json.Unmarshal(body, &payload)
	receive := func(sig string) *webtest.Response {
		return batch3Execute(client, plain, "asana", "asana.on_task_event", map[string]any{
			"operation": "receive", "subscriptionId": subscription.ID, "config": config,
			"headers": map[string]string{"x-hook-signature": sig},
			"query":   map[string]string{"connector_subscription": *subscription.CallbackNonce},
			"rawBody": base64.StdEncoding.EncodeToString(body),
			"payload": payload,
			"admit":   true, "current": true,
		})
	}
	valid := receive(batch3HexHMAC("asana-secret-b3", body))
	valid.AssertStatus(200)
	if !strings.Contains(valid.Body, `"outcome":"event"`) || !strings.Contains(valid.Body, `"projectId":"proj_1"`) || !strings.Contains(valid.Body, `"event":"task.added"`) {
		t.Fatalf("receive = %s", valid.Body)
	}
	invalid := receive(batch3HexHMAC("wrong", body))
	invalid.AssertStatus(200)
	if !strings.Contains(invalid.Body, `"status":401`) {
		t.Fatalf("bad signature = %s", invalid.Body)
	}
}

// BDD trigger-subscriptions.feature: managed webhook reconcile and signed
// receive for zendesk.on_event.
func TestZendeskOnEventTriggerReconcileAndReceive(t *testing.T) {
	client := tests.New(t)
	ws := client.Create(factories.Workspace)
	batch3Connection(t, client, ws, "zendesk", models.AuthOAuth2, `{"accessToken":"zd_batch3"}`)
	_, plain := triggerToken(t, client, ws, []string{"zendesk.on_event"})

	var mu sync.Mutex
	var created map[string]any
	hooks := []any{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("authorization") != "Bearer zd_batch3" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		w.Header().Set("content-type", "application/json")
		mu.Lock()
		defer mu.Unlock()
		raw, _ := io.ReadAll(r.Body)
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/api/v2/webhooks":
			_ = json.NewEncoder(w).Encode(map[string]any{"webhooks": hooks, "meta": map[string]any{"has_more": false}})
		case r.Method == http.MethodPost && r.URL.Path == "/api/v2/webhooks":
			created = map[string]any{}
			_ = json.Unmarshal(raw, &created)
			webhook, _ := created["webhook"].(map[string]any)
			hooks = append(hooks, map[string]any{"id": "wh1", "endpoint": webhook["endpoint"]})
			_, _ = w.Write([]byte(`{"webhook":{"id":"wh1"}}`))
		case r.Method == http.MethodPut && r.URL.Path == "/api/v2/webhooks/wh1":
			_, _ = w.Write([]byte(`{"webhook":{"id":"wh1"}}`))
		case r.Method == http.MethodGet && r.URL.Path == "/api/v2/webhooks/wh1/signing_secret":
			_, _ = w.Write([]byte(`{"signing_secret":{"secret":"zd-secret-b3"}}`))
		case r.Method == http.MethodDelete && r.URL.Path == "/api/v2/webhooks/wh1":
			hooks = nil
			_, _ = w.Write([]byte(`{"deleted":true}`))
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(server.Close)
	routeDefaultClient(t, server)

	config := map[string]any{"events": []any{"zen:event-type:ticket.created"}}
	out := batch3Execute(client, plain, "zendesk", "zendesk.on_event", map[string]any{
		"operation": "reconcile", "config": config,
		"endpointUrl": "https://flow.example/hook", "requestKey": "zendesk-b3-1", "active": true,
	})
	out.AssertStatus(200)
	if !strings.Contains(out.Body, `"outcome":"ready"`) {
		t.Fatalf("reconcile = %s created = %+v", out.Body, created)
	}
	subscription := batch3Subscription(t, client, ws, "zendesk.on_event")
	if strings.Contains(subscription.Subscription.V["secret"].(string), "zd-secret-b3") {
		t.Fatalf("secret stored in plaintext: %+v", subscription.Subscription.V)
	}
	body := []byte(`{"id":"d1","type":"zen:event-type:ticket.created","subject":"Help"}`)
	var payload map[string]any
	_ = json.Unmarshal(body, &payload)
	timestamp := time.Now().UTC().Format(time.RFC3339)
	signature := func(sec string) string {
		mac := hmac.New(sha256.New, []byte(sec))
		mac.Write([]byte(timestamp))
		mac.Write(body)
		return base64.StdEncoding.EncodeToString(mac.Sum(nil))
	}
	receive := func(sig string) *webtest.Response {
		return batch3Execute(client, plain, "zendesk", "zendesk.on_event", map[string]any{
			"operation": "receive", "subscriptionId": subscription.ID, "config": config,
			"headers": map[string]string{
				"x-zendesk-webhook-signature-timestamp": timestamp,
				"x-zendesk-webhook-signature":           sig,
			},
			"query":   map[string]string{"connector_subscription": *subscription.CallbackNonce},
			"rawBody": base64.StdEncoding.EncodeToString(body),
			"payload": payload,
			"admit":   true, "current": true,
		})
	}
	valid := receive(signature("zd-secret-b3"))
	valid.AssertStatus(200)
	if !strings.Contains(valid.Body, `"outcome":"event"`) || !strings.Contains(valid.Body, `"dedupeKey":"d1"`) {
		t.Fatalf("receive = %s", valid.Body)
	}
	invalid := receive(signature("wrong"))
	invalid.AssertStatus(200)
	if !strings.Contains(invalid.Body, `"status":404`) {
		t.Fatalf("bad signature = %s", invalid.Body)
	}
}

func batch3GoogleDriveChannelToken(secret, channelID string) string {
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte("google-drive-channel/v1/" + channelID))
	return base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
}

// BDD trigger-subscriptions.feature: managed webhook reconcile and signed
// receive for googledrive.changes_detected; wake + read for watch_changes.
func TestGoogleDriveTriggersReconcileReceiveAndRead(t *testing.T) {
	client := tests.New(t)
	ws := client.Create(factories.Workspace)
	batch3Connection(t, client, ws, "googledrive", models.AuthOAuth2, `{"accessToken":"gd_batch3"}`)
	_, plain := triggerToken(t, client, ws, []string{"googledrive.changes_detected", "googledrive.watch_changes"})

	var mu sync.Mutex
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("authorization") != "Bearer gd_batch3" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		w.Header().Set("content-type", "application/json")
		mu.Lock()
		defer mu.Unlock()
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/drive/v3/changes/startPageToken":
			_, _ = w.Write([]byte(`{"startPageToken":"page_1"}`))
		case r.Method == http.MethodPost && r.URL.Path == "/drive/v3/changes/watch":
			_, _ = io.ReadAll(r.Body)
			_ = json.NewEncoder(w).Encode(map[string]any{
				"resourceId": "res_1",
				"expiration": fmt.Sprint(time.Now().Add(7 * 24 * time.Hour).UnixMilli()),
			})
		case r.Method == http.MethodPost && r.URL.Path == "/drive/v3/channels/stop":
			_, _ = io.ReadAll(r.Body)
			w.WriteHeader(http.StatusNoContent)
		case r.Method == http.MethodGet && r.URL.Path == "/drive/v3/changes":
			switch r.URL.Query().Get("pageToken") {
			case "page_1":
				_, _ = w.Write([]byte(`{"changes":[{"kind":"drive#change","fileId":"f1","changeType":"created","time":"2026-01-02T00:00:00Z","driveId":"d1","file":{"id":"f1","name":"a.txt"}}],"newStartPageToken":"page_2"}`))
			case "page_2":
				_, _ = w.Write([]byte(`{"changes":[],"newStartPageToken":"page_3"}`))
			default:
				w.WriteHeader(http.StatusBadRequest)
			}
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(server.Close)
	routeDefaultClient(t, server)

	config := map[string]any{
		"includeCorpusRemovals": false, "includeItemsFromAllDrives": true,
		"includeRemoved": true, "pageSize": 100, "restrictToMyDrive": false,
	}
	out := batch3Execute(client, plain, "googledrive", "googledrive.changes_detected", map[string]any{
		"operation": "reconcile", "config": config,
		"endpointUrl": "https://flow.example/hook", "requestKey": "googledrive-b3-1", "active": true,
	})
	out.AssertStatus(200)
	if !strings.Contains(out.Body, `"outcome":"ready"`) {
		t.Fatalf("reconcile = %s", out.Body)
	}
	subscription := batch3Subscription(t, client, ws, "googledrive.changes_detected")
	channels, _ := subscription.Subscription.V["channels"].([]any)
	if len(channels) != 1 {
		t.Fatalf("channels = %+v", subscription.Subscription.V)
	}
	channel, _ := channels[0].(map[string]any)
	channelID, _ := channel["id"].(string)
	secret := subscription.DecryptedCallbackSecret()
	headers := func(token string) map[string]string {
		return map[string]string{
			"x-goog-channel-id":     channelID,
			"x-goog-resource-id":    "res_1",
			"x-goog-resource-state": "change",
			"x-goog-channel-token":  token,
			"x-goog-changed":        "file,drive",
			"x-goog-message-number": "42",
			"x-goog-resource-uri":   "https://www.googleapis.com/drive/v3/changes",
		}
	}
	receive := func(token string) *webtest.Response {
		return batch3Execute(client, plain, "googledrive", "googledrive.changes_detected", map[string]any{
			"operation": "receive", "subscriptionId": subscription.ID, "config": config,
			"headers": headers(token),
			"query":   map[string]string{"connector_subscription": *subscription.CallbackNonce},
			"rawBody": base64.StdEncoding.EncodeToString([]byte{}),
			"admit":   true, "current": true,
		})
	}
	valid := receive(batch3GoogleDriveChannelToken(secret, channelID))
	valid.AssertStatus(200)
	if !strings.Contains(valid.Body, `"outcome":"event"`) || !strings.Contains(valid.Body, `"dedupeKey":"my-drive:page_1"`) ||
		!strings.Contains(valid.Body, `"changeId":"d1:f1:2026-01-02T00:00:00Z:created:present"`) {
		t.Fatalf("receive = %s", valid.Body)
	}
	invalid := receive("bogus")
	invalid.AssertStatus(200)
	if !strings.Contains(invalid.Body, `"status":404`) {
		t.Fatalf("bad token = %s", invalid.Body)
	}

	// watch_changes reuses the same channel lifecycle; receive only wakes and
	// the read operation scans the change stream.
	out = batch3Execute(client, plain, "googledrive", "googledrive.watch_changes", map[string]any{
		"operation": "reconcile", "config": config,
		"endpointUrl": "https://flow.example/hook", "requestKey": "googledrive-b3-2", "active": true,
	})
	out.AssertStatus(200)
	if !strings.Contains(out.Body, `"outcome":"ready"`) {
		t.Fatalf("watch reconcile = %s", out.Body)
	}
	watchSubscription := batch3Subscription(t, client, ws, "googledrive.watch_changes")
	watchChannels, _ := watchSubscription.Subscription.V["channels"].([]any)
	watchChannel, _ := watchChannels[0].(map[string]any)
	watchChannelID, _ := watchChannel["id"].(string)
	watchSecret := watchSubscription.DecryptedCallbackSecret()
	out = batch3Execute(client, plain, "googledrive", "googledrive.watch_changes", map[string]any{
		"operation": "receive", "subscriptionId": watchSubscription.ID, "config": config,
		"headers": map[string]string{
			"x-goog-channel-id":     watchChannelID,
			"x-goog-resource-id":    "res_1",
			"x-goog-resource-state": "change",
			"x-goog-channel-token":  batch3GoogleDriveChannelToken(watchSecret, watchChannelID),
			"x-goog-changed":        "file",
			"x-goog-message-number": "1",
			"x-goog-resource-uri":   "https://www.googleapis.com/drive/v3/changes",
		},
		"query":   map[string]string{"connector_subscription": *watchSubscription.CallbackNonce},
		"rawBody": base64.StdEncoding.EncodeToString([]byte{}),
		"admit":   true, "current": true,
	})
	out.AssertStatus(200)
	if !strings.Contains(out.Body, `"outcome":"wake"`) {
		t.Fatalf("watch receive = %s", out.Body)
	}
	out = batch3Execute(client, plain, "googledrive", "googledrive.watch_changes", map[string]any{
		"operation": "read", "config": config, "checkpoint": map[string]any{"pageToken": "page_1"},
	})
	out.AssertStatus(200)
	if !strings.Contains(out.Body, `"fileId":"f1"`) || !strings.Contains(out.Body, `"pageToken":"page_2"`) {
		t.Fatalf("watch read = %s", out.Body)
	}
}
