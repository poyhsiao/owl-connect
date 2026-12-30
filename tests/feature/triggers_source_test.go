package feature_test

import (
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"go.laravel.com/db"
	"go.laravel.com/laraveltest"
	"go.laravel.com/model"
	"go.laravel.com/webtest"

	"app/database/factories"
	"app/jobs"
	"app/models"
	"app/services/runtime"
	"app/tests"
)

// BDD trigger-subscriptions.feature scenarios 7
func TestTriggerPermissionsEndpointReturnsProviderGuidance(t *testing.T) {
	client := tests.New(t)
	ws := client.Create(factories.Workspace)
	_, token := triggerToken(t, client, ws, []string{"*"})

	resp := client.WithToken(token).Get("/v1/providers/slackbot/trigger-permissions")
	resp.AssertStatus(200)
	for _, want := range []string{`"id":"slackbot.on_event"`, `"requiredScopes"`, `"app_mentions:read"`, `"instructions"`} {
		if !strings.Contains(resp.Body, want) {
			t.Fatalf("body = %s, want %s", resp.Body, want)
		}
	}

	unauthorized := client.Get("/v1/providers/slackbot/trigger-permissions")
	unauthorized.AssertStatus(401)

	missing := client.WithToken(token).Get("/v1/providers/does_not_exist/trigger-permissions")
	missing.AssertStatus(404)
	if !strings.Contains(missing.Body, "service_not_found") {
		t.Fatalf("missing provider body = %s", missing.Body)
	}
}

func feishuConnection(t *testing.T, client *laraveltest.Client, ws models.Workspace) models.Connection {
	t.Helper()
	return client.Create(factories.Connection, func(c *models.Connection) {
		c.WorkspaceID = ws.ID
		c.Provider = "feishu_app_bot"
		c.Name = "default"
		c.AuthType = models.AuthCustomCredential
		c.Status = models.ConnectionActive
		account := "cli_verified"
		c.ProviderAccountID = &account
		c.SetCredentials(`{"appId":"cli_verified","appSecret":"secret"}`)
	})
}

// BDD trigger-subscriptions.feature scenarios 8
func TestProviderTriggerExecuteRequiresGrantAndConnection(t *testing.T) {
	client := tests.New(t)
	ws := client.Create(factories.Workspace)
	feishuConnection(t, client, ws)
	_, token := triggerToken(t, client, ws, []string{"feishu_app_bot.on_event"})

	body := map[string]any{
		"operation": "source",
		"request": map[string]any{
			"action": "initialize",
			"input": map[string]any{
				"kind": "feishu", "version": 1, "name": "Source", "connectionId": "conn",
				"teamId": nil, "verificationToken": "verify", "encryptKey": "encrypt",
				"eventTypes": []string{"im.message.receive_v1"}, "manageSubscriptions": false,
			},
		},
	}
	resp := client.WithToken(token).PostJSON("/v1/providers/feishu_app_bot/triggers/feishu_app_bot.on_event/execute", body)
	resp.AssertStatus(200)
	if !strings.Contains(resp.Body, `"identity":"cli_verified"`) || !strings.Contains(resp.Body, `"projection"`) {
		t.Fatalf("body = %s", resp.Body)
	}
	if strings.Contains(resp.Body, `"secrets"`) || strings.Contains(resp.Body, `"verificationToken":"verify"`) || strings.Contains(resp.Body, `"encryptKey":"encrypt"`) {
		t.Fatalf("source response leaked secrets: %s", resp.Body)
	}

	_, deniedToken := triggerToken(t, client, ws, []string{})
	denied := client.WithToken(deniedToken).PostJSON("/v1/providers/feishu_app_bot/triggers/feishu_app_bot.on_event/execute", body)
	denied.AssertStatus(403)
	if !strings.Contains(denied.Body, "policy_denied") {
		t.Fatalf("denied body = %s", denied.Body)
	}

	wrongService := client.WithToken(token).PostJSON("/v1/providers/slackbot/triggers/feishu_app_bot.on_event/execute", body)
	wrongService.AssertStatus(404)

	// Another Workspace cannot reach this Workspace's Connection.
	wsB := client.Create(factories.Workspace)
	_, tokenB := triggerToken(t, client, wsB, []string{"*"})
	foreign := client.WithToken(tokenB).PostJSON("/v1/providers/feishu_app_bot/triggers/feishu_app_bot.on_event/execute", body)
	foreign.AssertStatus(404)
}

type jiraSubscriptionFake struct {
	mu    sync.Mutex
	hooks []map[string]any
	next  int64
	exp   string
}

func (f *jiraSubscriptionFake) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("content-type", "application/json")
	if r.Header.Get("authorization") != "Bearer jira-token" {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	switch {
	case r.Method == http.MethodGet && strings.HasSuffix(r.URL.Path, "/webhook"):
		values := make([]any, 0, len(f.hooks))
		for _, hook := range f.hooks {
			values = append(values, hook)
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"values": values, "isLast": true})
	case r.Method == http.MethodPost && strings.HasSuffix(r.URL.Path, "/webhook"):
		raw, _ := io.ReadAll(r.Body)
		var body map[string]any
		_ = json.Unmarshal(raw, &body)
		for _, item := range body["webhooks"].([]any) {
			hook := item.(map[string]any)
			f.hooks = append(f.hooks, map[string]any{
				"id": f.next, "url": body["url"], "jqlFilter": hook["jqlFilter"],
				"events": hook["events"], "expirationDate": f.exp,
			})
			f.next++
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"webhookRegistrationResult": []any{map[string]any{"createdWebhookId": f.next - 1}},
		})
	case r.Method == http.MethodDelete && strings.HasSuffix(r.URL.Path, "/webhook"):
		f.hooks = nil
		_, _ = w.Write([]byte(`{}`))
	case r.Method == http.MethodPut && strings.HasSuffix(r.URL.Path, "/webhook/refresh"):
		_, _ = w.Write([]byte(`{}`))
	default:
		http.NotFound(w, r)
	}
}

func jiraConnection(t *testing.T, client *laraveltest.Client, ws models.Workspace) models.Connection {
	t.Helper()
	return client.Create(factories.Connection, func(c *models.Connection) {
		c.WorkspaceID = ws.ID
		c.Provider = "jira"
		c.Name = "default"
		c.AuthType = models.AuthOAuth2
		c.Status = models.ConnectionActive
		account := "jira:cloud1"
		c.ProviderAccountID = &account
		c.SetCredentials(`{"accessToken":"jira-token","tokenType":"Bearer","clientSecret":"client-secret"}`)
	})
}

// BDD trigger-subscriptions.feature scenarios 10-12
func TestTriggerSubscriptionLifecycleListCancelAbandonAndMaintenance(t *testing.T) {
	client := tests.New(t)
	ws := client.Create(factories.Workspace)
	jiraConnection(t, client, ws)
	token, plain := triggerToken(t, client, ws, []string{"jira.on_issue_event"})
	fake := &jiraSubscriptionFake{next: 42, exp: time.Now().Add(30 * 24 * time.Hour).UTC().Format(time.RFC3339)}
	server := httptest.NewServer(fake)
	t.Cleanup(server.Close)
	routeDefaultClient(t, server)
	execute := func(requestKey string, active bool) *webtest.Response {
		return client.WithToken(plain).PostJSON("/v1/providers/jira/triggers/jira.on_issue_event/execute", map[string]any{
			"operation":   "reconcile",
			"config":      map[string]any{"projectId": "100"},
			"endpointUrl": "https://example.com/hook/" + requestKey,
			"requestKey":  requestKey,
			"active":      active,
		})
	}

	created := execute("key-1", true)
	created.AssertStatus(200)
	if !strings.Contains(created.Body, `"outcome":"ready"`) {
		t.Fatalf("created body = %s", created.Body)
	}
	rows, err := model.Query[models.Trigger]().Scope(models.TriggerForWorkspace(ws.ID)).Get(client.Context())
	if err != nil || len(rows) != 1 {
		t.Fatalf("subscription rows = %+v err=%v", rows, err)
	}
	sub := rows[0]
	if sub.Status != models.TriggerActive || sub.Mode != models.TriggerModeResource || sub.RequestKey == nil || *sub.RequestKey != "key-1" {
		t.Fatalf("subscription = %+v", sub)
	}
	if sub.CallbackSecret == nil || sub.DecryptedCallbackSecret() == "" || sub.DecryptedCallbackSecret() == *sub.CallbackNonce {
		t.Fatalf("callback secret not stored: %+v", sub)
	}
	var cipher string
	if err := db.From(client.Context()).SelectOneInto(client.Context(), &cipher, "SELECT callback_secret FROM triggers WHERE id = ?", sub.ID); err != nil {
		t.Fatalf("raw callback secret select: %v", err)
	}
	if cipher == "" || strings.Contains(cipher, sub.DecryptedCallbackSecret()) {
		t.Fatal("callback_secret must be ciphertext at rest")
	}
	switch webhookID := sub.Subscription.V["webhookId"].(type) {
	case float64:
		if webhookID < 42 {
			t.Fatalf("subscription state = %+v", sub.Subscription.V)
		}
	case int64:
		if webhookID < 42 {
			t.Fatalf("subscription state = %+v", sub.Subscription.V)
		}
	default:
		t.Fatalf("subscription state = %+v", sub.Subscription.V)
	}

	// Repeating the same request key is idempotent and does not create another
	// remote webhook.
	repeated := execute("key-1", true)
	repeated.AssertStatus(200)
	fake.mu.Lock()
	if len(fake.hooks) != 1 {
		t.Fatalf("remote hooks = %+v", fake.hooks)
	}
	if sub.CallbackNonce == nil || !strings.Contains(fmt.Sprint(fake.hooks[0]["url"]), "connector_subscription="+*sub.CallbackNonce) {
		t.Fatalf("remote hook url = %+v, want connector_subscription nonce", fake.hooks[0])
	}
	fake.mu.Unlock()

	list := client.WithToken(plain).Get("/api/trigger-subscriptions")
	list.AssertStatus(200)
	if !strings.Contains(list.Body, `"requestKey":"key-1"`) || strings.Contains(list.Body, "client-secret") || strings.Contains(list.Body, "callbackSecret") {
		t.Fatalf("list body = %s", list.Body)
	}

	// Another token in the same Workspace cannot list or cancel it.
	_, otherPlain := triggerToken(t, client, ws, []string{"jira.on_issue_event"})
	otherList := client.WithToken(otherPlain).Get("/api/trigger-subscriptions")
	otherList.AssertStatus(200)
	if strings.Contains(otherList.Body, `"requestKey":"key-1"`) {
		t.Fatalf("other token saw subscription: %s", otherList.Body)
	}
	otherCancel := client.WithToken(otherPlain).PostJSON(fmt.Sprintf("/api/trigger-subscriptions/%d/cancel", sub.ID), map[string]any{})
	otherCancel.AssertStatus(404)

	// Another Workspace cannot cancel it either.
	wsB := client.Create(factories.Workspace)
	_, plainB := triggerToken(t, client, wsB, []string{"*"})
	foreignCancel := client.WithToken(plainB).PostJSON(fmt.Sprintf("/api/trigger-subscriptions/%d/cancel", sub.ID), map[string]any{})
	foreignCancel.AssertStatus(404)
	foreignAbandon := client.WithToken(plainB).PostJSON(fmt.Sprintf("/api/trigger-subscriptions/%d/abandon", sub.ID), map[string]any{})
	foreignAbandon.AssertStatus(404)
	foreignList := client.WithToken(plainB).Get("/api/trigger-subscriptions")
	foreignList.AssertStatus(200)
	if strings.Contains(foreignList.Body, `"requestKey":"key-1"`) {
		t.Fatalf("foreign workspace saw subscription: %s", foreignList.Body)
	}

	// A held lease makes cancellation fail with 409 until it is released.
	if _, err := model.Query[models.Trigger]().WhereEq("id", sub.ID).Update(client.Context(), db.Values{
		"lease_owner": "owner-a", "lease_until": time.Now().Add(time.Minute),
	}); err != nil {
		t.Fatalf("set lease: %v", err)
	}
	busy := client.WithToken(plain).PostJSON(fmt.Sprintf("/api/trigger-subscriptions/%d/cancel", sub.ID), map[string]any{})
	busy.AssertStatus(409)
	if _, err := model.Query[models.Trigger]().WhereEq("id", sub.ID).Update(client.Context(), db.Values{
		"lease_owner": nil, "lease_until": nil,
	}); err != nil {
		t.Fatalf("release lease: %v", err)
	}

	cancelled := client.WithToken(plain).PostJSON(fmt.Sprintf("/api/trigger-subscriptions/%d/cancel", sub.ID), map[string]any{})
	cancelled.AssertStatus(200)
	reloaded, err := model.Find[models.Trigger](client.Context(), sub.ID)
	if err != nil || reloaded.Status != models.TriggerDeleted {
		t.Fatalf("cancelled subscription = %+v err=%v", reloaded, err)
	}
	fake.mu.Lock()
	if len(fake.hooks) != 0 {
		t.Fatalf("cleanup left remote hooks: %+v", fake.hooks)
	}
	fake.mu.Unlock()

	// Abandon retains the remote hook and rejects reactivation with the same
	// request key.
	second := execute("key-2", true)
	second.AssertStatus(200)
	rows, err = model.Query[models.Trigger]().Scope(models.TriggerForWorkspace(ws.ID)).WhereNe("status", models.TriggerDeleted).Get(client.Context())
	if err != nil || len(rows) != 1 {
		t.Fatalf("second subscription rows = %+v err=%v", rows, err)
	}
	secondID := rows[0].ID
	abandoned := client.WithToken(plain).PostJSON(fmt.Sprintf("/api/trigger-subscriptions/%d/abandon", secondID), map[string]any{})
	abandoned.AssertStatus(200)
	reloaded, err = model.Find[models.Trigger](client.Context(), secondID)
	if err != nil || reloaded.Status != models.TriggerAbandoned {
		t.Fatalf("abandoned subscription = %+v err=%v", reloaded, err)
	}
	reactivate := execute("key-2", true)
	reactivate.AssertStatus(409)
	if !strings.Contains(reactivate.Body, "trigger_abandoned") {
		t.Fatalf("reactivate body = %s", reactivate.Body)
	}

	// Revoking the owner token makes maintenance clean up remaining active
	// subscriptions.
	client.WithToken(plain).PostJSON("/v1/providers/jira/triggers/jira.on_issue_event/execute", map[string]any{
		"operation": "reconcile", "config": map[string]any{"projectId": "100"},
		"endpointUrl": "https://example.com/hook/key-3", "requestKey": "key-3", "active": true,
	}).AssertStatus(200)
	rows, err = model.Query[models.Trigger]().Scope(models.TriggerForWorkspace(ws.ID)).WhereEq("status", models.TriggerActive).Get(client.Context())
	if err != nil || len(rows) != 1 {
		t.Fatalf("active subscription rows = %+v err=%v", rows, err)
	}
	thirdID := rows[0].ID
	if err := runtime.RevokeRuntimeToken(client.Context(), ws.ID, token.ID); err != nil {
		t.Fatalf("revoke: %v", err)
	}
	client.Attempt(jobs.MaintainTriggerSubscriptions{SubscriptionID: thirdID}).AssertSucceeded()
	reloaded, err = model.Find[models.Trigger](client.Context(), thirdID)
	if err != nil || reloaded.Status != models.TriggerDeleted {
		t.Fatalf("maintained subscription = %+v err=%v", reloaded, err)
	}
}

// BDD trigger-subscriptions.feature scenarios 10-12
func TestFeishuSharedResourceSubscriptionsCleanupAfterFinalConsumer(t *testing.T) {
	client := tests.New(t)
	ws := client.Create(factories.Workspace)
	feishuConnection(t, client, ws)
	tokenA, plainA := triggerToken(t, client, ws, []string{"feishu_app_bot.on_event"})
	tokenB, plainB := triggerToken(t, client, ws, []string{"feishu_app_bot.on_event"})
	_ = tokenA
	_ = tokenB
	var mu sync.Mutex
	subscribes, unsubscribes := 0, 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("content-type", "application/json")
		mu.Lock()
		defer mu.Unlock()
		switch {
		case strings.HasSuffix(r.URL.Path, "/auth/v3/tenant_access_token/internal"):
			_, _ = w.Write([]byte(`{"code":0,"tenant_access_token":"tenant-token"}`))
		case strings.HasSuffix(r.URL.Path, "/subscribe") && r.Method == http.MethodPost:
			subscribes++
			_, _ = w.Write([]byte(`{"code":0,"data":{}}`))
		case strings.HasSuffix(r.URL.Path, "/delete_subscribe") && r.Method == http.MethodDelete:
			unsubscribes++
			_, _ = w.Write([]byte(`{"code":0,"data":{}}`))
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(server.Close)
	routeDefaultClient(t, server)
	config := map[string]any{
		"sourceId":   "source_" + strings.Repeat("a", 32),
		"eventTypes": []any{"drive.file.created"},
		"resource":   map[string]any{"kind": "document", "id": "doc1", "documentType": "docx"},
	}
	run := func(plain, requestKey string, active bool) *webtest.Response {
		return client.WithToken(plain).PostJSON("/v1/providers/feishu_app_bot/triggers/feishu_app_bot.on_event/execute", map[string]any{
			"operation": "resource", "config": config, "requestKey": requestKey, "active": active,
		})
	}
	run(plainA, "rk-1", true).AssertStatus(200)
	run(plainB, "rk-2", true).AssertStatus(200)
	mu.Lock()
	if subscribes != 1 || unsubscribes != 0 {
		t.Fatalf("after two consumers: subscribes=%d unsubscribes=%d", subscribes, unsubscribes)
	}
	mu.Unlock()
	rows, err := model.Query[models.Trigger]().Scope(models.TriggerForWorkspace(ws.ID)).WhereEq("mode", string(models.TriggerModeResource)).Get(client.Context())
	if err != nil || len(rows) != 2 {
		t.Fatalf("consumer rows = %+v err=%v", rows, err)
	}
	run(plainA, "rk-1", false).AssertStatus(200)
	mu.Lock()
	if unsubscribes != 0 {
		t.Fatalf("unsubscribe before final consumer: %d", unsubscribes)
	}
	mu.Unlock()
	// Cancel the second consumer through the lifecycle endpoint.
	consumerB := rows[0]
	if consumerB.TokenID != nil && *consumerB.TokenID != tokenB.ID {
		consumerB = rows[1]
	}
	client.WithToken(plainB).PostJSON(fmt.Sprintf("/api/trigger-subscriptions/%d/cancel", consumerB.ID), map[string]any{}).AssertStatus(200)
	mu.Lock()
	if subscribes != 1 || unsubscribes != 1 {
		t.Fatalf("after final consumer: subscribes=%d unsubscribes=%d", subscribes, unsubscribes)
	}
	mu.Unlock()
	shared, err := model.Query[models.Trigger]().Scope(models.TriggerForWorkspace(ws.ID)).WhereEq("mode", string(models.TriggerModeResourceSet)).First(client.Context())
	if err != nil {
		t.Fatalf("shared resource row: %v", err)
	}
	if shared.Status != models.TriggerActive {
		t.Fatalf("shared status = %s", shared.Status)
	}
}

// BDD triggers-files-mcp.feature scenario 7
func TestProviderTriggerSourceReceiveVerifiesChallengeAtHTTPBoundary(t *testing.T) {
	client := tests.New(t)
	ws := client.Create(factories.Workspace)
	feishuConnection(t, client, ws)
	_, token := triggerToken(t, client, ws, []string{"feishu_app_bot.on_event"})
	// Encrypt a Feishu URL verification challenge with the source encrypt key.
	plain := []byte(`{"type":"url_verification","challenge":"abc","token":"verify"}`)
	key := sha256.Sum256([]byte("encrypt"))
	block, _ := aes.NewCipher(key[:])
	pad := aes.BlockSize - len(plain)%aes.BlockSize
	padded := append(append([]byte{}, plain...), bytes.Repeat([]byte{byte(pad)}, pad)...)
	encrypted := make([]byte, aes.BlockSize+len(padded))
	copy(encrypted, []byte("0123456789abcdef"))
	cipher.NewCBCEncrypter(block, encrypted[:aes.BlockSize]).CryptBlocks(encrypted[aes.BlockSize:], padded)
	body := []byte(`{"encrypt":"` + base64.StdEncoding.EncodeToString(encrypted) + `"}`)
	source := map[string]any{
		"identity": "cli_verified", "eventTypes": []any{"im.message.receive_v1"},
		"config":  map[string]any{"manageSubscriptions": false},
		"secrets": map[string]any{"verificationToken": "verify", "encryptKey": "encrypt"},
		"state":   map[string]any{},
	}
	resp := client.WithToken(token).PostJSON("/v1/providers/feishu_app_bot/triggers/feishu_app_bot.on_event/execute", map[string]any{
		"operation": "source",
		"request": map[string]any{
			"action":  "receive",
			"source":  source,
			"headers": map[string]any{},
			"rawBody": base64.StdEncoding.EncodeToString(body),
		},
	})
	resp.AssertStatus(200)
	if !strings.Contains(resp.Body, `"status":200`) || !strings.Contains(resp.Body, "challenge") {
		t.Fatalf("body = %s", resp.Body)
	}
}
