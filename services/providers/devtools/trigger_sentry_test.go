package devtools

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"app/models"
	"app/services/contract"
)

// BDD trigger-subscriptions.feature scenario 9
// BDD triggers-files-mcp.feature scenario 7
func TestSentrySourceVerifiesSignatureAndInstallation(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Logf("sentry fake: %s %s", r.Method, r.URL.Path)
		w.Header().Set("content-type", "application/json")
		switch r.URL.Path {
		case "/organizations/org1/", "/organizations/999/":
			_, _ = w.Write([]byte(`{"id":"999","slug":"acme"}`))
		case "/organizations/org1/sentry-app-installations/", "/organizations/999/sentry-app-installations/":
			_, _ = w.Write([]byte(`[{"uuid":"inst","app":{"uuid":"app"},"organization":{"slug":"acme"},"status":"installed"}]`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	executor := NewSentryTriggerExecutor()
	executor.client = server.Client()
	executor.baseURL = server.URL
	now := time.Unix(1700000000, 0)
	credentials := `{"accessToken":"sentry-token","tokenType":"Bearer"}`

	initialized, err := executor.Execute(context.Background(), contract.TriggerExecuteRequest{
		TriggerID: "sentry.on_issue_alert", Operation: models.TriggerSource,
		Input: map[string]any{
			"action": "initialize",
			"input": map[string]any{
				"kind": "sentry", "version": float64(1), "name": "Source", "connectionId": "conn",
				"teamId": nil, "appId": "app", "installationId": "inst", "organizationId": "org1",
				"signingSecret": "secret", "eventTypes": []any{"issue.alert"},
			},
		},
		ProviderAccountID: "org-acc", Credentials: credentials, Now: now,
	})
	if err != nil {
		t.Fatalf("initialize: %v", err)
	}
	source := initialized.(map[string]any)["source"].(contract.TriggerSourceConfiguration)
	source.Secrets = map[string]any{"signingSecret": "secret"}
	source.State["verifiedAt"] = now.UnixMilli()
	prepared, err := executor.Execute(context.Background(), contract.TriggerExecuteRequest{
		TriggerID: "sentry.on_issue_alert", Operation: models.TriggerSource,
		Input: map[string]any{
			"action": "prepare", "source": source,
			"config": map[string]any{"eventTypes": []any{"issue.alert"}},
		},
		ProviderAccountID: "org-acc", Credentials: credentials, Now: now,
	})
	if err != nil {
		t.Fatalf("prepare: %v", err)
	}
	preparedSource := prepared.(map[string]any)["source"].(contract.TriggerSourceConfiguration)
	if preparedSource.Config["organizationSlug"] != "acme" {
		t.Fatalf("verified source config = %+v", preparedSource.Config)
	}

	body := []byte(`{"installation":{"uuid":"inst"},"action":"triggered","data":{"triggered_rule":"High errors","event":{"event_id":"e1","issue_id":"i1","project":"42"}}}`)
	mac := hmac.New(sha256.New, []byte("secret"))
	mac.Write(body)
	signature := hex.EncodeToString(mac.Sum(nil))
	received, err := executor.Execute(context.Background(), contract.TriggerExecuteRequest{
		TriggerID: "sentry.on_issue_alert", Operation: models.TriggerSource,
		Input: map[string]any{
			"action": "receive", "source": source,
			"headers": map[string]any{"sentry-hook-signature": signature, "sentry-hook-resource": "event_alert"},
			"rawBody": base64.StdEncoding.EncodeToString(body),
		},
		ProviderAccountID: "org-acc", Credentials: credentials, Now: now,
	})
	if err != nil {
		t.Fatalf("receive: %v", err)
	}
	event := received.(map[string]any)["event"].(map[string]any)
	if event["type"] != "issue.alert" {
		t.Fatalf("event = %+v", event)
	}
	payload := event["payload"].(map[string]any)
	if payload["issueId"] != "i1" || payload["organizationId"] != "999" || !strings.Contains(payload["deliveryId"].(string), "e1") {
		t.Fatalf("payload = %+v", payload)
	}

	bad, err := executor.Execute(context.Background(), contract.TriggerExecuteRequest{
		TriggerID: "sentry.on_issue_alert", Operation: models.TriggerSource,
		Input: map[string]any{
			"action": "receive", "source": source,
			"headers": map[string]any{"sentry-hook-signature": "deadbeef", "sentry-hook-resource": "event_alert"},
			"rawBody": base64.StdEncoding.EncodeToString(body),
		},
		ProviderAccountID: "org-acc", Credentials: credentials, Now: now,
	})
	if err != nil || bad.(map[string]any)["response"].(contract.TriggerSourceResponse).Status != 401 {
		t.Fatalf("bad signature = %+v err=%v", bad, err)
	}
}

func TestSentrySharedReceivePayloadConvention(t *testing.T) {
	executor := NewSentryTriggerExecutor()
	valid := map[string]any{"deliveryId": "d1", "body": map[string]any{"event": map[string]any{}}}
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
	if err == nil || !strings.Contains(err.Error(), "Invalid shared sentry event.") {
		t.Fatalf("invalid receive error = %v", err)
	}
}
