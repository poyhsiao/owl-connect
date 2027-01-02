package productivity

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"app/models"
	"app/services/contract"
)

func jiraJWT(secret string, exp time.Time) string {
	header, _ := json.Marshal(map[string]any{"alg": "HS256", "typ": "JWT"})
	claims, _ := json.Marshal(map[string]any{"exp": exp.Unix(), "sub": "user"})
	signing := base64.RawURLEncoding.EncodeToString(header) + "." + base64.RawURLEncoding.EncodeToString(claims)
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte(signing))
	return signing + "." + base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
}

// BDD trigger-subscriptions.feature scenarios 9, 10
// BDD triggers-files-mcp.feature scenario 7
func TestJiraSourceIdentityAndReconcileLifecycle(t *testing.T) {
	var mu sync.Mutex
	hooks := []map[string]any{}
	nextID := int64(42)
	expiration := time.Now().Add(30 * 24 * time.Hour).UTC().Format(time.RFC3339)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("content-type", "application/json")
		if r.Header.Get("authorization") != "Bearer jira-token" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		switch {
		case r.Method == http.MethodGet && (r.URL.Path == "/project/TEST" || r.URL.Path == "/project/100"):
			_, _ = w.Write([]byte(`{"id":"100","key":"TEST"}`))
		case r.Method == http.MethodGet && r.URL.Path == "/myself":
			_, _ = w.Write([]byte(`{"accountId":"user1"}`))
		case r.Method == http.MethodGet && r.URL.Path == "/serverInfo":
			_, _ = w.Write([]byte(`{"baseUrl":"https://test.atlassian.net"}`))
		case r.Method == http.MethodGet && r.URL.Path == "/webhook":
			mu.Lock()
			values := make([]any, 0, len(hooks))
			for _, hook := range hooks {
				values = append(values, hook)
			}
			mu.Unlock()
			_ = json.NewEncoder(w).Encode(map[string]any{"values": values, "isLast": true})
		case r.Method == http.MethodPost && r.URL.Path == "/webhook":
			raw, _ := io.ReadAll(r.Body)
			var body map[string]any
			_ = json.Unmarshal(raw, &body)
			mu.Lock()
			for _, item := range body["webhooks"].([]any) {
				hook := item.(map[string]any)
				hooks = append(hooks, map[string]any{
					"id":             nextID,
					"url":            body["url"],
					"jqlFilter":      hook["jqlFilter"],
					"events":         hook["events"],
					"expirationDate": expiration,
				})
			}
			mu.Unlock()
			_ = json.NewEncoder(w).Encode(map[string]any{
				"webhookRegistrationResult": []any{map[string]any{"createdWebhookId": nextID}},
			})
		case r.Method == http.MethodDelete && r.URL.Path == "/webhook":
			mu.Lock()
			hooks = nil
			mu.Unlock()
			_, _ = w.Write([]byte(`{}`))
		case r.Method == http.MethodPut && r.URL.Path == "/webhook/refresh":
			_, _ = w.Write([]byte(`{}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	executor := NewJiraTriggerExecutor()
	executor.client = server.Client()
	executor.baseURL = server.URL
	now := time.Unix(1700000000, 0)
	credentials := `{"accessToken":"jira-token","tokenType":"Bearer","clientSecret":"client-secret"}`
	baseRequest := contract.TriggerExecuteRequest{
		TriggerID: "jira.on_issue_event", Credentials: credentials, ProviderAccountID: "jira:cloud1",
		AuthType: models.AuthOAuth2, ConnectionName: "default", Now: now,
	}

	initialized, err := executor.Execute(context.Background(), contract.TriggerExecuteRequest{
		TriggerID: "jira.on_issue_event", Operation: models.TriggerSource,
		Input: map[string]any{
			"action": "initialize",
			"input": map[string]any{
				"kind": "jira", "version": float64(1), "name": "Source", "connectionId": "conn",
				"teamId": nil, "project": "TEST",
				"eventTypes": []any{"jira:issue_created", "jira:issue_updated", "comment_created"},
			},
		},
		ProviderAccountID: "jira:cloud1", Credentials: credentials, AuthType: models.AuthOAuth2, Now: now,
	})
	if err != nil {
		t.Fatalf("initialize: %v", err)
	}
	source := initialized.(map[string]any)["source"].(contract.TriggerSourceConfiguration)
	prepareRequest := baseRequest
	prepareRequest.Operation = models.TriggerSource
	prepareRequest.Input = map[string]any{
		"action": "prepare", "source": source,
		"config":      map[string]any{"eventTypes": []any{"jira:issue_created"}},
		"endpointUrl": "https://example.com/hook",
	}
	prepared, err := executor.Execute(context.Background(), prepareRequest)
	if err != nil {
		t.Fatalf("prepare: %v", err)
	}
	preparedSource := prepared.(map[string]any)["source"].(contract.TriggerSourceConfiguration)
	if preparedSource.Config["projectId"] != "100" || preparedSource.Config["cloudId"] != "cloud1" ||
		preparedSource.Config["siteUrl"] != "https://test.atlassian.net" {
		t.Fatalf("verified source config = %+v", preparedSource.Config)
	}
	subscriptions := prepared.(map[string]any)["subscriptions"].([]contract.TriggerResourceSubscription)
	if len(subscriptions) != 1 || subscriptions[0].Key != "project" {
		t.Fatalf("subscriptions = %+v", subscriptions)
	}

	// Managed webhook reconcile creates the remote webhook and persists state.
	subscription := map[string]any{}
	reconcileRequest := baseRequest
	reconcileRequest.Operation = models.TriggerReconcile
	reconcileRequest.Input = map[string]any{
		"config": map[string]any{"projectId": "100"}, "endpointUrl": "https://example.com/hook",
		"requestKey": "key-1", "active": true,
	}
	reconcileRequest.State = &contract.TriggerState{
		Subscription: subscription,
		SaveSubscription: func(value map[string]any, _ time.Time) error {
			subscription = cloneJSONMap(value)
			return nil
		},
	}
	reconciled, err := executor.Execute(context.Background(), reconcileRequest)
	if err != nil {
		t.Fatalf("reconcile create: %v", err)
	}
	if reconciled.(map[string]any)["outcome"] != "ready" || !equalNumber(subscription["webhookId"], 42) {
		t.Fatalf("reconcile result = %+v subscription=%+v", reconciled, subscription)
	}
	mu.Lock()
	if len(hooks) != 1 {
		t.Fatalf("remote hooks = %+v", hooks)
	}
	mu.Unlock()

	// Removing the subscription deletes the remote webhook and clears state.
	removeRequest := reconcileRequest
	removeRequest.Input = map[string]any{
		"config": map[string]any{"projectId": "100"}, "endpointUrl": "https://example.com/hook",
		"requestKey": "key-1", "active": false,
	}
	removeRequest.State = &contract.TriggerState{
		Subscription: cloneJSONMap(subscription),
		SaveSubscription: func(value map[string]any, _ time.Time) error {
			subscription = cloneJSONMap(value)
			return nil
		},
	}
	removed, err := executor.Execute(context.Background(), removeRequest)
	if err != nil {
		t.Fatalf("reconcile remove: %v", err)
	}
	if removed.(map[string]any)["outcome"] != "ready" {
		t.Fatalf("remove result = %+v", removed)
	}
	mu.Lock()
	if len(hooks) != 0 {
		t.Fatalf("remote hooks after removal = %+v", hooks)
	}
	mu.Unlock()

	// Inbound Jira callbacks require an HS256 bearer token and matching webhook.
	webhookSource := preparedSource
	webhookSource.State = map[string]any{"resourceStatus": "ready", "resource": map[string]any{"webhookId": float64(42)}}
	webhookSource.Config["projectId"] = "100"
	callback := map[string]any{
		"webhookEvent": "jira:issue_created", "matchedWebhookIds": []any{float64(42)},
		"issue": map[string]any{
			"id": "1001", "self": "https://test.atlassian.net/browse/TEST-1",
			"fields": map[string]any{"project": map[string]any{"id": "100"}},
		},
	}
	body, _ := json.Marshal(callback)
	token := jiraJWT("client-secret", now.Add(time.Hour))
	receiveRequest := baseRequest
	receiveRequest.Operation = models.TriggerSource
	receiveRequest.Input = map[string]any{
		"action": "receive", "source": webhookSource,
		"headers": map[string]any{
			"authorization":                  "Bearer " + token,
			"x-atlassian-webhook-identifier": "delivery-1",
		},
		"rawBody": base64.StdEncoding.EncodeToString(body),
	}
	received, err := executor.Execute(context.Background(), receiveRequest)
	if err != nil {
		t.Fatalf("receive: %v", err)
	}
	event := received.(map[string]any)["event"].(map[string]any)
	if event["id"] != "delivery-1" || event["type"] != "jira:issue_created" {
		t.Fatalf("event = %+v", event)
	}
	if payload := event["payload"].(map[string]any); payload["cloudId"] != "cloud1" || payload["issueId"] != "1001" {
		t.Fatalf("payload = %+v", payload)
	}

	expired := jiraJWT("client-secret", now.Add(-time.Hour))
	receiveRequest.Input = map[string]any{
		"action": "receive", "source": webhookSource,
		"headers": map[string]any{
			"authorization":                  "Bearer " + expired,
			"x-atlassian-webhook-identifier": "delivery-1",
		},
		"rawBody": base64.StdEncoding.EncodeToString(body),
	}
	unauthorized, err := executor.Execute(context.Background(), receiveRequest)
	if err != nil {
		t.Fatalf("expired receive: %v", err)
	}
	if response := unauthorized.(map[string]any)["response"].(contract.TriggerSourceResponse); response.Status != 401 {
		t.Fatalf("expired result = %+v", unauthorized)
	}
}

func cloneJSONMap(value map[string]any) map[string]any {
	raw, _ := json.Marshal(value)
	var out map[string]any
	_ = json.Unmarshal(raw, &out)
	return out
}

func equalNumber(value any, want int64) bool {
	switch typed := value.(type) {
	case int64:
		return typed == want
	case float64:
		return int64(typed) == want
	}
	return false
}

func TestJiraSharedReceivePayloadConvention(t *testing.T) {
	executor := NewJiraTriggerExecutor()
	valid := map[string]any{"deliveryId": "d1", "body": map[string]any{"issue": map[string]any{}}}
	result, err := executor.Execute(context.Background(), contract.TriggerExecuteRequest{
		Operation: models.TriggerReceive,
		Input:     map[string]any{"payload": valid},
	})
	if err != nil {
		t.Fatalf("valid receive: %v", err)
	}
	if result.(map[string]any)["dedupeKey"] != "d1" {
		t.Fatalf("outcome = %+v", result)
	}
	_, err = executor.Execute(context.Background(), contract.TriggerExecuteRequest{
		Operation: models.TriggerReceive,
		Input:     map[string]any{"payload": map[string]any{"deliveryId": "d1"}},
	})
	if err == nil || !strings.Contains(err.Error(), "Invalid shared jira event.") {
		t.Fatalf("invalid receive error = %v", err)
	}
}
