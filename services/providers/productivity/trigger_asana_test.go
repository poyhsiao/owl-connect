package productivity

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"app/models"
	"app/services/contract"
)

func asanaTriggerSignature(secret string, body []byte) string {
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write(body)
	return hex.EncodeToString(mac.Sum(nil))
}

func TestAsanaTriggerReconcileAndReceive(t *testing.T) {
	var created map[string]any
	deleted := false
	hooks := []any{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("authorization") != "Bearer asana-token" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		w.Header().Set("content-type", "application/json")
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/projects/proj_1":
			_, _ = w.Write([]byte(`{"data":{"gid":"proj_1","workspace":{"gid":"ws_1"}}}`))
		case r.Method == http.MethodGet && r.URL.Path == "/webhooks":
			_ = json.NewEncoder(w).Encode(map[string]any{"data": hooks})
		case r.Method == http.MethodPost && r.URL.Path == "/webhooks":
			created = map[string]any{}
			_ = json.NewDecoder(r.Body).Decode(&created)
			hooks = append(hooks, map[string]any{"gid": "wh1", "target": "https://flow.example/hook", "resource": map[string]any{"gid": "proj_1"}})
			w.Header().Set("X-Hook-Secret", "asana-secret")
			_, _ = w.Write([]byte(`{"data":{"gid":"wh1"}}`))
		case r.Method == http.MethodDelete && r.URL.Path == "/webhooks/wh1":
			deleted = true
			hooks = nil
			w.WriteHeader(http.StatusNoContent)
		case r.Method == http.MethodGet && r.URL.Path == "/tasks/task_1":
			_, _ = w.Write([]byte(`{"data":{"gid":"task_1","name":"Task","completed":true,"memberships":[{"project":{"gid":"proj_1"}}]}}`))
		case r.Method == http.MethodGet && r.URL.Path == "/tasks/task_2":
			_, _ = w.Write([]byte(`{"data":{"gid":"task_2","name":"Open","completed":false,"memberships":[{"project":{"gid":"proj_1"}}]}}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	executor := NewAsanaTriggerExecutor()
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
	ctx := tallyTriggerTestContext(t)
	reconcile := func(active bool, events []any) (any, error) {
		return executor.Execute(ctx, contract.TriggerExecuteRequest{
			TriggerID: "asana.on_task_event", Operation: models.TriggerReconcile,
			Credentials: `{"accessToken":"asana-token"}`,
			Input: map[string]any{
				"config":      map[string]any{"projectId": "proj_1", "eventTypes": events},
				"endpointUrl": "https://flow.example/hook",
				"active":      active,
			},
			State: state,
		})
	}
	if _, err := reconcile(true, []any{"task.field_changed"}); err == nil {
		t.Fatal("expected permanent error when customFieldId is missing")
	}
	out, err := reconcile(true, []any{"task.added", "task.completed"})
	if err != nil || out.(map[string]any)["outcome"] != "ready" {
		t.Fatalf("reconcile = %+v err=%v", out, err)
	}
	if subscription["hookId"] != "wh1" || subscription["secret"] == "asana-secret" || subscription["secret"] == nil {
		t.Fatalf("subscription = %+v", subscription)
	}
	data, _ := created["data"].(map[string]any)
	filters, _ := data["filters"].([]any)
	if data["resource"] != "proj_1" || data["target"] != "https://flow.example/hook" || len(filters) != 2 {
		t.Fatalf("created = %+v", created)
	}

	state.Subscription = subscription
	item := `{"action":"added","created_at":"2026-01-01T00:00:00Z","resource":{"gid":"task_1","resource_type":"task"},"parent":{"gid":"proj_1"}}`
	body := []byte(`{"events":[` + item + `]}`)
	var payload map[string]any
	_ = json.Unmarshal(body, &payload)
	receive := func(signature string, p map[string]any, raw []byte) (any, error) {
		return executor.Execute(ctx, contract.TriggerExecuteRequest{
			TriggerID: "asana.on_task_event", Operation: models.TriggerReceive,
			Credentials: `{"accessToken":"asana-token"}`,
			Input: map[string]any{
				"config":  map[string]any{"projectId": "proj_1", "eventTypes": []any{"task.added", "task.completed"}},
				"headers": map[string]string{"x-hook-signature": signature},
				"rawBody": string(raw),
				"payload": p,
			},
			State: state,
		})
	}
	valid, err := receive(asanaTriggerSignature("asana-secret", body), payload, body)
	if err != nil {
		t.Fatalf("receive err = %v", err)
	}
	result := valid.(map[string]any)
	identities, _ := json.Marshal([]string{item})
	digest := sha256.Sum256(identities)
	wantDedupe := fmt.Sprintf("%x", digest)
	if result["outcome"] != "event" || result["dedupeKey"] != wantDedupe {
		t.Fatalf("receive = %+v want dedupe %s", result, wantDedupe)
	}
	outputs := result["outputs"].(map[string]any)
	eventsOut, _ := outputs["events"].([]any)
	if outputs["projectId"] != "proj_1" || len(eventsOut) != 1 {
		t.Fatalf("outputs = %+v", outputs)
	}
	first := eventsOut[0].(map[string]any)
	task, _ := first["task"].(map[string]any)
	if first["event"] != "task.added" || task["gid"] != "task_1" {
		t.Fatalf("first event = %+v", first)
	}
	badSignature, err := receive(asanaTriggerSignature("wrong", body), payload, body)
	if err != nil || badSignature.(map[string]any)["status"] != http.StatusUnauthorized {
		t.Fatalf("bad signature = %+v err=%v", badSignature, err)
	}
	badPayload, err := receive(asanaTriggerSignature("asana-secret", body), map[string]any{"events": "nope"}, body)
	if err != nil || badPayload.(map[string]any)["status"] != http.StatusBadRequest {
		t.Fatalf("bad payload = %+v err=%v", badPayload, err)
	}
	notCompletedBody := []byte(`{"events":[{"action":"changed","created_at":"2026-01-01T00:00:00Z","resource":{"gid":"task_2","resource_type":"task"},"change":{"field":"completed"}}]}`)
	var notCompletedPayload map[string]any
	_ = json.Unmarshal(notCompletedBody, &notCompletedPayload)
	ignored, err := receive(asanaTriggerSignature("asana-secret", notCompletedBody), notCompletedPayload, notCompletedBody)
	if err != nil || ignored.(map[string]any)["outcome"] != "ignored" {
		t.Fatalf("not completed = %+v err=%v", ignored, err)
	}

	state.Subscription = subscription
	out, err = reconcile(false, []any{"task.added", "task.completed"})
	if err != nil || out.(map[string]any)["outcome"] != "ready" || !deleted {
		t.Fatalf("deactivate = %+v err=%v deleted=%v", out, err, deleted)
	}
}
