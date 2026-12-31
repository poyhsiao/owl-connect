package productivity

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"app/models"
	"app/services/contract"
)

func TestPipedriveTriggerReconcileLifecycle(t *testing.T) {
	var mu sync.Mutex
	created := map[string]any{}
	webhooks := []map[string]any{}
	deleted := ""
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("x-api-token") != "pd-key" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		w.Header().Set("content-type", "application/json")
		mu.Lock()
		defer mu.Unlock()
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/v1/users/me":
			_, _ = w.Write([]byte(`{"success":true,"data":{"company_id":42}}`))
		case r.Method == http.MethodGet && r.URL.Path == "/v1/webhooks":
			_ = json.NewEncoder(w).Encode(map[string]any{"success": true, "data": webhooks})
		case r.Method == http.MethodPost && r.URL.Path == "/v1/webhooks":
			created = map[string]any{}
			_ = json.NewDecoder(r.Body).Decode(&created)
			webhooks = append(webhooks, map[string]any{
				"id":               99,
				"subscription_url": created["subscription_url"],
				"event_object":     created["event_object"],
				"event_action":     created["event_action"],
				"version":          created["version"],
			})
			_, _ = w.Write([]byte(`{"success":true,"data":{"id":99}}`))
		case r.Method == http.MethodDelete && strings.HasPrefix(r.URL.Path, "/v1/webhooks/"):
			deleted = strings.TrimPrefix(r.URL.Path, "/v1/webhooks/")
			webhooks = nil
			_, _ = w.Write([]byte(`{"success":true}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	executor := NewPipedriveTriggerExecutor()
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
			TriggerID: "pipedrive.on_crm_event", Operation: models.TriggerReconcile,
			Credentials: `{"apiKey":"pd-key"}`,
			Input: map[string]any{
				"config":         map[string]any{"eventType": "deal.created"},
				"endpointUrl":    "https://flow.example/hook",
				"callbackSecret": "cb-secret",
				"requestKey":     "key-1",
				"active":         active,
			},
			State: state,
		}
	}

	out, err := executor.Execute(context.Background(), base(true))
	if err != nil || out.(map[string]any)["outcome"] != "ready" {
		t.Fatalf("create = %+v err=%v", out, err)
	}
	mu.Lock()
	if created["subscription_url"] != "https://flow.example/hook" || created["event_action"] != "create" ||
		created["event_object"] != "deal" || created["version"] != "2.0" ||
		created["http_auth_user"] != "oomol" || created["http_auth_password"] != "cb-secret" {
		t.Fatalf("create body = %+v", created)
	}
	mu.Unlock()
	if subscription["hookId"] != "99" || subscription["companyId"] != "42" {
		t.Fatalf("subscription = %+v", subscription)
	}
	if _, ok := subscription["secret"]; ok {
		t.Fatalf("pipedrive duplicated callback secret into subscription: %+v", subscription)
	}

	// Deactivation finds the matching webhook and deletes it.
	if out, err := executor.Execute(context.Background(), base(false)); err != nil || out.(map[string]any)["outcome"] != "ready" {
		t.Fatalf("deactivate = %+v err=%v", out, err)
	}
	mu.Lock()
	if deleted != "99" || len(subscription) != 0 {
		t.Fatalf("deleted = %q subscription = %+v", deleted, subscription)
	}
	mu.Unlock()
}

func TestPipedriveTriggerReceiveValidatesAuthAndMatches(t *testing.T) {
	executor := NewPipedriveTriggerExecutor()
	authorization := "Basic " + base64.StdEncoding.EncodeToString([]byte("oomol:cb-secret"))
	state := &contract.TriggerState{Subscription: map[string]any{
		"hookId": "99", "companyId": "42",
	}}
	makeRequest := func(eventType string, meta map[string]any, data, previous map[string]any) contract.TriggerExecuteRequest {
		payload := map[string]any{"meta": meta, "data": data}
		if previous != nil {
			payload["previous"] = previous
		}
		return contract.TriggerExecuteRequest{
			TriggerID: "pipedrive.on_crm_event", Operation: models.TriggerReceive,
			Input: map[string]any{
				"config":         map[string]any{"eventType": eventType},
				"callbackSecret": "cb-secret",
				"headers":        map[string]string{"authorization": authorization},
				"payload":        payload,
			},
			State: state,
		}
	}
	createdMeta := map[string]any{
		"version": "2.0", "company_id": float64(42), "webhook_id": "99",
		"entity": "deal", "action": "create", "id": "evt-1", "entity_id": float64(7),
	}
	out, err := executor.Execute(context.Background(), makeRequest("deal.created", createdMeta, map[string]any{"id": 7}, nil))
	if err != nil {
		t.Fatalf("receive: %v", err)
	}
	record := out.(map[string]any)
	outputs := record["outputs"].(map[string]any)
	if record["outcome"] != "event" || record["dedupeKey"] != "evt-1" ||
		outputs["event"] != "deal.created" || outputs["objectId"] != "7" {
		t.Fatalf("receive = %+v", out)
	}

	// deal.status_changed only fires when the status actually changed.
	changedMeta := map[string]any{
		"version": "2.0", "company_id": float64(42), "webhook_id": float64(99),
		"entity": "deal", "action": "change", "id": "evt-2", "entity_id": "7",
	}
	if out, _ := executor.Execute(context.Background(), makeRequest("deal.status_changed", changedMeta,
		map[string]any{"status": "won"}, map[string]any{"status": "open"})); out.(map[string]any)["outcome"] != "event" {
		t.Fatalf("status change = %+v, want event", out)
	}
	if out, _ := executor.Execute(context.Background(), makeRequest("deal.status_changed", changedMeta,
		map[string]any{"status": "won"}, map[string]any{"status": "won"})); out.(map[string]any)["outcome"] != "ignored" {
		t.Fatalf("unchanged status = %+v, want ignored", out)
	}
	// Another company is ignored.
	foreignMeta := clonePipedriveMeta(createdMeta)
	foreignMeta["company_id"] = float64(43)
	if out, _ := executor.Execute(context.Background(), makeRequest("deal.created", foreignMeta, map[string]any{"id": 7}, nil)); out.(map[string]any)["outcome"] != "ignored" {
		t.Fatalf("foreign company = %+v, want ignored", out)
	}

	unauthorized := makeRequest("deal.created", createdMeta, map[string]any{"id": 7}, nil)
	unauthorized.Input["headers"] = map[string]string{"authorization": "Basic " + base64.StdEncoding.EncodeToString([]byte("oomol:wrong"))}
	if out, _ := executor.Execute(context.Background(), unauthorized); out.(map[string]any)["status"] != 401 {
		t.Fatalf("unauthorized = %+v, want 401", out)
	}

	missingState := makeRequest("deal.created", createdMeta, map[string]any{"id": 7}, nil)
	missingState.State = &contract.TriggerState{Subscription: map[string]any{"hookId": "99"}}
	if out, _ := executor.Execute(context.Background(), missingState); out.(map[string]any)["status"] != 503 {
		t.Fatalf("missing company = %+v, want 503", out)
	}
}

func clonePipedriveMeta(meta map[string]any) map[string]any {
	out := make(map[string]any, len(meta))
	for key, value := range meta {
		out[key] = value
	}
	return out
}
