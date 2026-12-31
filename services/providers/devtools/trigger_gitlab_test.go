package devtools

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"app/models"
	"app/services/contract"
)

func TestGitlabTriggerReconcileLifecycle(t *testing.T) {
	var mu sync.Mutex
	hooks := []map[string]any{}
	nextID := 11
	created := map[string]any{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("authorization") != "Bearer gl-token" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		w.Header().Set("content-type", "application/json")
		mu.Lock()
		defer mu.Unlock()
		if !strings.HasSuffix(r.URL.Path, "/hooks") && !strings.Contains(r.URL.Path, "/hooks/") {
			http.NotFound(w, r)
			return
		}
		switch r.Method {
		case http.MethodGet:
			items := make([]any, 0, len(hooks))
			for _, hook := range hooks {
				items = append(items, hook)
			}
			_ = json.NewEncoder(w).Encode(items)
		case http.MethodPost:
			created = map[string]any{}
			_ = json.NewDecoder(r.Body).Decode(&created)
			id := nextID
			nextID++
			hooks = append(hooks, map[string]any{"id": id, "url": created["url"]})
			_ = json.NewEncoder(w).Encode(map[string]any{"id": id})
		case http.MethodPut:
			created = map[string]any{}
			_ = json.NewDecoder(r.Body).Decode(&created)
			_, _ = w.Write([]byte(`{"id":1}`))
		case http.MethodDelete:
			id := r.URL.Path[strings.LastIndex(r.URL.Path, "/")+1:]
			kept := hooks[:0]
			for _, hook := range hooks {
				if fmt.Sprint(hook["id"]) != id {
					kept = append(kept, hook)
				}
			}
			hooks = kept
			w.WriteHeader(http.StatusNoContent)
		}
	}))
	defer server.Close()

	executor := NewGitlabTriggerExecutor()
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
			TriggerID: "gitlab.on_project_event", Operation: models.TriggerReconcile,
			Credentials: `{"apiKey":"gl-token"}`,
			Input: map[string]any{
				"config": map[string]any{
					"project": "acme/app", "events": []any{"push", "merge_requests"},
					"insecureSsl": false, "pushBranchFilter": "main",
				},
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
	if hookID, _ := subscription["hookId"].(string); hookID != "11" {
		t.Fatalf("subscription = %+v, want hookId 11", subscription)
	}
	if created["url"] != "https://flow.example/hook" || created["token"] != "cb-secret" ||
		created["push_events"] != true || created["merge_requests_events"] != true ||
		created["issues_events"] != false || created["branch_filter_strategy"] != "wildcard" ||
		created["description"] != "Managed by Open Flow." || created["enable_ssl_verification"] != true ||
		created["push_events_branch_filter"] != "main" || created["name"] != "Open Flow hook" {
		t.Fatalf("create body = %+v", created)
	}

	if _, err := executor.Execute(context.Background(), base(true)); err != nil {
		t.Fatalf("repeat: %v", err)
	}
	_ = subscription

	// A duplicate hook with the same callback URL is removed.
	state.Subscription = map[string]any{"hookId": "11"}
	mu.Lock()
	hooks = []map[string]any{
		{"id": 11, "url": "https://flow.example/hook"},
		{"id": 12, "url": "https://flow.example/hook"},
	}
	mu.Unlock()
	if _, err := executor.Execute(context.Background(), base(true)); err != nil {
		t.Fatalf("dedupe: %v", err)
	}
	mu.Lock()
	if len(hooks) != 1 || hooks[0]["id"] != 11 {
		t.Fatalf("hooks after dedupe = %+v, want only 11", hooks)
	}
	mu.Unlock()

	deactivated, err := executor.Execute(context.Background(), base(false))
	if err != nil || deactivated.(map[string]any)["outcome"] != "ready" {
		t.Fatalf("deactivate = %+v err=%v", deactivated, err)
	}
	mu.Lock()
	if len(hooks) != 0 {
		t.Fatalf("hooks after deactivate = %+v", hooks)
	}
	mu.Unlock()
}

func TestGitlabTriggerReceiveVerifiesTokenAndEvent(t *testing.T) {
	executor := NewGitlabTriggerExecutor()
	base := contract.TriggerExecuteRequest{
		TriggerID: "gitlab.on_project_event", Operation: models.TriggerReceive,
		Input: map[string]any{
			"config":         map[string]any{"events": []any{"push", "merge_requests"}},
			"callbackSecret": "cb-secret",
			"payload":        map[string]any{"object_kind": "push"},
			"rawBody":        `{"object_kind":"push"}`,
		},
	}
	withHeaders := func(headers map[string]string) contract.TriggerExecuteRequest {
		req := base
		input := cloneGithubInput(base.Input)
		input["headers"] = headers
		req.Input = input
		return req
	}

	out, err := executor.Execute(context.Background(), withHeaders(map[string]string{
		"x-gitlab-token": "cb-secret", "x-gitlab-event": "Push Hook", "idempotency-key": "d1",
	}))
	if err != nil {
		t.Fatalf("receive: %v", err)
	}
	record := out.(map[string]any)
	outputs := record["outputs"].(map[string]any)
	if record["outcome"] != "event" || record["dedupeKey"] != "d1" ||
		outputs["event"] != "push" || outputs["gitlabEvent"] != "Push Hook" || outputs["deliveryId"] != "d1" {
		t.Fatalf("receive = %+v", out)
	}

	if out, _ := executor.Execute(context.Background(), withHeaders(map[string]string{
		"x-gitlab-token": "wrong", "x-gitlab-event": "Push Hook",
	})); out.(map[string]any)["status"] != 404 {
		t.Fatalf("wrong token = %+v, want 404", out)
	}
	if out, _ := executor.Execute(context.Background(), withHeaders(map[string]string{
		"x-gitlab-token": "cb-secret", "x-gitlab-event": "Unknown Hook",
	})); out.(map[string]any)["outcome"] != "ignored" {
		t.Fatalf("unknown event = %+v, want ignored", out)
	}
	if out, _ := executor.Execute(context.Background(), withHeaders(map[string]string{
		"x-gitlab-token": "cb-secret", "x-gitlab-event": "Pipeline Hook",
	})); out.(map[string]any)["outcome"] != "ignored" {
		t.Fatalf("unsubscribed event = %+v, want ignored", out)
	}
}
