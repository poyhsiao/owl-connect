package feature_test

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"go.laravel.com/db"
	"go.laravel.com/laraveltest"
	"go.laravel.com/model"
	"go.laravel.com/webtest"

	"app/database/factories"
	"app/models"
	"app/tests"
)

type githubTriggerFake struct {
	mu    sync.Mutex
	hooks []map[string]any
	next  int64
}

func (f *githubTriggerFake) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Header.Get("authorization") != "Bearer gh-token" {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	w.Header().Set("content-type", "application/json")
	f.mu.Lock()
	defer f.mu.Unlock()
	switch {
	case r.Method == http.MethodGet && strings.HasSuffix(r.URL.Path, "/hooks"):
		items := make([]any, 0, len(f.hooks))
		for _, hook := range f.hooks {
			items = append(items, hook)
		}
		_ = json.NewEncoder(w).Encode(items)
	case r.Method == http.MethodPost && strings.HasSuffix(r.URL.Path, "/hooks"):
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		f.next++
		f.hooks = append(f.hooks, map[string]any{"id": f.next, "config": body["config"], "events": body["events"]})
		w.WriteHeader(http.StatusCreated)
		_ = json.NewEncoder(w).Encode(map[string]any{"id": f.next})
	case r.Method == http.MethodPatch && strings.Contains(r.URL.Path, "/hooks/"):
		_, _ = w.Write([]byte(`{"id":1}`))
	case r.Method == http.MethodDelete && strings.Contains(r.URL.Path, "/hooks/"):
		f.hooks = nil
		w.WriteHeader(http.StatusNoContent)
	default:
		http.NotFound(w, r)
	}
}

func githubTriggerConnection(t *testing.T, client *laraveltest.Client, ws models.Workspace) {
	t.Helper()
	client.Create(factories.Connection, func(c *models.Connection) {
		c.WorkspaceID = ws.ID
		c.Provider = "github"
		c.Name = "default"
		c.AuthType = models.AuthAPIKey
		c.Status = models.ConnectionActive
		c.SetCredentials(`{"apiKey":"gh-token"}`)
	})
}

// BDD trigger-subscriptions.feature: a migrated integration trigger creates
// the remote webhook through reconcile, persists the subscription, and
// verifies the callback signature on receive.
func TestGithubRepoEventTriggerReconcileAndReceive(t *testing.T) {
	client := tests.New(t)
	ws := client.Create(factories.Workspace)
	githubTriggerConnection(t, client, ws)
	_, plain := triggerToken(t, client, ws, []string{"github.on_repo_event"})

	fake := &githubTriggerFake{}
	server := httptest.NewServer(fake)
	t.Cleanup(server.Close)
	routeDefaultClient(t, server)

	execute := func(body map[string]any) *webtest.Response {
		return client.WithToken(plain).PostJSON("/v1/providers/github/triggers/github.on_repo_event/execute", body)
	}
	created := execute(map[string]any{
		"operation":   "reconcile",
		"config":      map[string]any{"owner": "acme", "repo": "app", "events": []any{"push"}, "insecureSsl": false},
		"endpointUrl": "https://flow.example/hook",
		"requestKey":  "gh-key-1",
		"active":      true,
	})
	created.AssertStatus(200)
	if !strings.Contains(created.Body, `"outcome":"ready"`) {
		t.Fatalf("reconcile = %s", created.Body)
	}
	fake.mu.Lock()
	if len(fake.hooks) != 1 {
		t.Fatalf("remote hooks = %+v", fake.hooks)
	}
	hookConfig := fake.hooks[0]["config"].(map[string]any)
	hookURL, _ := hookConfig["url"].(string)
	if !strings.HasPrefix(hookURL, "https://flow.example/hook?connector_subscription=") || hookConfig["secret"] == "" {
		t.Fatalf("remote hook config = %+v", hookConfig)
	}
	fake.mu.Unlock()

	rows, err := model.Query[models.Trigger]().Scope(models.TriggerForWorkspace(ws.ID)).Get(client.Context())
	if err != nil || len(rows) != 1 {
		t.Fatalf("subscriptions = %+v err=%v", rows, err)
	}
	subscription := rows[0]
	if subscription.CallbackNonce == nil || subscription.DecryptedCallbackSecret() == "" {
		t.Fatalf("subscription callback identity missing: %+v", subscription)
	}

	body := []byte(`{"ref":"refs/heads/main"}`)
	mac := hmac.New(sha256.New, []byte(subscription.DecryptedCallbackSecret()))
	mac.Write(body)
	receive := func(signature string) *webtest.Response {
		return execute(map[string]any{
			"operation":      "receive",
			"subscriptionId": subscription.ID,
			"method":         "POST",
			"headers": map[string]string{
				"x-hub-signature-256": signature,
				"x-github-event":      "push",
				"x-github-delivery":   "delivery-1",
			},
			"query":   map[string]string{"connector_subscription": *subscription.CallbackNonce},
			"rawBody": base64.StdEncoding.EncodeToString(body),
			"admit":   true,
			"current": true,
		})
	}
	valid := receive("sha256=" + hex.EncodeToString(mac.Sum(nil)))
	valid.AssertStatus(200)
	if !strings.Contains(valid.Body, `"outcome":"event"`) || !strings.Contains(valid.Body, `"deliveryId":"delivery-1"`) {
		t.Fatalf("receive = %s", valid.Body)
	}
	invalid := receive("sha256=" + strings.Repeat("0", 64))
	invalid.AssertStatus(200)
	if !strings.Contains(invalid.Body, `"status":404`) {
		t.Fatalf("bad signature receive = %s", invalid.Body)
	}
}

type pandadocTriggerFake struct {
	mu      sync.Mutex
	created map[string]any
}

func (f *pandadocTriggerFake) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Header.Get("authorization") != "API-Key pd-token" {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	w.Header().Set("content-type", "application/json")
	f.mu.Lock()
	defer f.mu.Unlock()
	switch {
	case r.Method == http.MethodGet && r.URL.Path == "/public/v1/webhook-subscriptions":
		_, _ = w.Write([]byte(`{"items":[]}`))
	case r.Method == http.MethodPost && r.URL.Path == "/public/v1/webhook-subscriptions":
		f.created = map[string]any{}
		_ = json.NewDecoder(r.Body).Decode(&f.created)
		_, _ = w.Write([]byte(`{"uuid":"wh1","shared_key":"shared-secret"}`))
	case r.Method == http.MethodPatch && r.URL.Path == "/public/v1/webhook-subscriptions/wh1":
		_, _ = w.Write([]byte(`{"uuid":"wh1","shared_key":"shared-secret"}`))
	case r.Method == http.MethodDelete && r.URL.Path == "/public/v1/webhook-subscriptions/wh1":
		w.WriteHeader(http.StatusNoContent)
	default:
		http.NotFound(w, r)
	}
}

// BDD credential-security.feature scenario 9: managed webhook signing secrets
// are ciphertext at rest and still verify deliveries after decryption.
func TestPandadocTriggerSecretIsCiphertextAtRest(t *testing.T) {
	client := tests.New(t)
	ws := client.Create(factories.Workspace)
	client.Create(factories.Connection, func(c *models.Connection) {
		c.WorkspaceID = ws.ID
		c.Provider = "pandadoc"
		c.Name = "default"
		c.AuthType = models.AuthAPIKey
		c.Status = models.ConnectionActive
		c.SetCredentials(`{"apiKey":"pd-token"}`)
	})
	_, plain := triggerToken(t, client, ws, []string{"pandadoc.on_document_event"})

	fake := &pandadocTriggerFake{}
	server := httptest.NewServer(fake)
	t.Cleanup(server.Close)
	routeDefaultClient(t, server)

	execute := func(body map[string]any) *webtest.Response {
		return client.WithToken(plain).PostJSON("/v1/providers/pandadoc/triggers/pandadoc.on_document_event/execute", body)
	}
	created := execute(map[string]any{
		"operation":   "reconcile",
		"config":      map[string]any{"completedOnly": true},
		"endpointUrl": "https://flow.example/hook",
		"requestKey":  "pd-key-1",
		"active":      true,
	})
	created.AssertStatus(200)
	if !strings.Contains(created.Body, `"outcome":"ready"`) {
		t.Fatalf("reconcile = %s", created.Body)
	}

	rows, err := model.Query[models.Trigger]().Scope(models.TriggerForWorkspace(ws.ID)).Get(client.Context())
	if err != nil || len(rows) != 1 {
		t.Fatalf("subscriptions = %+v err=%v", rows, err)
	}
	subscription := rows[0]
	raw, err := db.From(client.Context()).SelectOne[string](client.Context(), "SELECT subscription FROM triggers WHERE id = ?", subscription.ID)
	if err != nil {
		t.Fatalf("raw subscription select: %v", err)
	}
	if strings.Contains(raw, "shared-secret") {
		t.Fatal("plaintext webhook signing secret found in triggers.subscription")
	}
	encrypted, _ := subscription.Subscription.V["secret"].(string)
	if encrypted == "" || encrypted == "shared-secret" {
		t.Fatalf("subscription secret is not ciphertext: %+v", subscription.Subscription.V)
	}

	body := []byte(`[{"event":"document_state_changed","data":{"id":"doc-1","status":"document.completed","date_modified":"2026-01-01T00:00:00Z"}}]`)
	mac := hmac.New(sha256.New, []byte("shared-secret"))
	mac.Write(body)
	query := map[string]string{"signature": hex.EncodeToString(mac.Sum(nil))}
	if subscription.CallbackNonce != nil {
		query["connector_subscription"] = *subscription.CallbackNonce
	}
	valid := execute(map[string]any{
		"operation":      "receive",
		"subscriptionId": subscription.ID,
		"method":         "POST",
		"headers":        map[string]string{},
		"query":          query,
		"rawBody":        base64.StdEncoding.EncodeToString(body),
		"admit":          true,
		"current":        true,
	})
	valid.AssertStatus(200)
	if !strings.Contains(valid.Body, `"outcome":"event"`) {
		t.Fatalf("receive = %s", valid.Body)
	}
}
