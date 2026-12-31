package devtools

import (
	"context"
	"crypto/hmac"
	"crypto/sha1"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	laravel "go.laravel.com"
	"go.laravel.com/config"
	"go.laravel.com/crypt"
	"go.laravel.com/laraveltest"

	"app/models"
	"app/services/contract"
)

func vercelTriggerTestContext(t *testing.T) context.Context {
	t.Helper()
	cfg := config.FromEnv(config.NewEnv(map[string]string{
		"APP_KEY": "base64:AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA=",
	}))
	return laraveltest.New(t, laravel.Options{Config: cfg}).Context()
}

func vercelTriggerSignature(secret string, body []byte) string {
	mac := hmac.New(sha1.New, []byte(secret))
	mac.Write(body)
	return hex.EncodeToString(mac.Sum(nil))
}

func TestVercelTriggerReconcileAndReceive(t *testing.T) {
	var mu sync.Mutex
	created := map[string]any{}
	hooks := []map[string]any{}
	deleted := false
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("authorization") != "Bearer vc-token" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		w.Header().Set("content-type", "application/json")
		mu.Lock()
		defer mu.Unlock()
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/v1/webhooks":
			_ = json.NewEncoder(w).Encode(map[string]any{"webhooks": hooks})
		case r.Method == http.MethodPost && r.URL.Path == "/v1/webhooks":
			created = map[string]any{}
			_ = json.NewDecoder(r.Body).Decode(&created)
			hooks = append(hooks, map[string]any{
				"id": "hook_1", "url": created["url"], "teamId": "team_1",
				"projectIds": created["projectIds"], "events": created["events"],
			})
			_, _ = w.Write([]byte(`{"webhook":{"id":"hook_1"},"secret":"vercel-signing-secret"}`))
		case r.Method == http.MethodDelete && r.URL.Path == "/v1/webhooks/hook_1":
			deleted = true
			hooks = nil
			w.WriteHeader(http.StatusNoContent)
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	ctx := vercelTriggerTestContext(t)
	executor := NewVercelTriggerExecutor()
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
	config := map[string]any{"teamId": "team_1", "projectId": "prj_1", "environment": "production"}
	base := func(active bool) contract.TriggerExecuteRequest {
		return contract.TriggerExecuteRequest{
			TriggerID: "vercel.on_deployment_event", Operation: models.TriggerReconcile,
			Credentials: `{"apiKey":"vc-token"}`,
			Input: map[string]any{
				"config":         config,
				"endpointUrl":    "https://flow.example/hook",
				"callbackSecret": "cb-secret",
				"requestKey":     "vc-key-1",
				"active":         active,
			},
			State: state,
		}
	}

	out, err := executor.Execute(ctx, base(true))
	if err != nil || out.(map[string]any)["outcome"] != "ready" {
		t.Fatalf("reconcile = %+v err=%v", out, err)
	}
	if subscription["hookId"] != "hook_1" || created["url"] != "https://flow.example/hook" {
		t.Fatalf("created = %+v subscription = %+v", created, subscription)
	}
	events, _ := created["events"].([]any)
	projects, _ := created["projectIds"].([]any)
	if len(events) != 2 || events[0] != "deployment.ready" || events[1] != "deployment.error" ||
		len(projects) != 1 || projects[0] != "prj_1" {
		t.Fatalf("created = %+v", created)
	}
	stored, _ := subscription["secret"].(string)
	if stored == "" || stored == "vercel-signing-secret" {
		t.Fatalf("secret must be ciphertext: %q", stored)
	}
	secret, err := crypt.DecryptString(ctx, stored)
	if err != nil || secret != "vercel-signing-secret" {
		t.Fatalf("decrypt = %q err=%v", secret, err)
	}

	state.Subscription = subscription
	body := []byte(`{"id":"evt_1","type":"deployment.ready","payload":{"team":{"id":"team_1"},"project":{"id":"prj_1"},"target":"production","deployment":{"id":"dpl_1"}}}`)
	var payload map[string]any
	if err := json.Unmarshal(body, &payload); err != nil {
		t.Fatal(err)
	}
	receive := func(sig string, p map[string]any) (any, error) {
		return executor.Execute(ctx, contract.TriggerExecuteRequest{
			TriggerID: "vercel.on_deployment_event", Operation: models.TriggerReceive,
			Input: map[string]any{
				"config":         config,
				"callbackSecret": "cb-secret",
				"headers":        map[string]string{"x-vercel-signature": sig},
				"rawBody":        string(body),
				"payload":        p,
			},
			State: state,
		})
	}
	valid, err := receive(vercelTriggerSignature(secret, body), payload)
	if err != nil {
		t.Fatalf("receive err = %v", err)
	}
	result := valid.(map[string]any)
	if result["outcome"] != "event" || result["dedupeKey"] != "evt_1" {
		t.Fatalf("receive = %+v", result)
	}
	outputs := result["outputs"].(map[string]any)
	if outputs["event"] != "deployment.ready" || outputs["deploymentId"] != "dpl_1" || outputs["projectId"] != "prj_1" {
		t.Fatalf("outputs = %+v", outputs)
	}
	badSignature, err := receive(strings.Repeat("0", 40), payload)
	if err != nil || badSignature.(map[string]any)["status"] != http.StatusUnauthorized {
		t.Fatalf("bad signature = %+v err=%v", badSignature, err)
	}
	noSecret, err := executor.Execute(ctx, contract.TriggerExecuteRequest{
		TriggerID: "vercel.on_deployment_event", Operation: models.TriggerReceive,
		Input: map[string]any{"config": config},
	})
	if err != nil || noSecret.(map[string]any)["status"] != http.StatusServiceUnavailable {
		t.Fatalf("missing secret = %+v err=%v", noSecret, err)
	}
	previewConfig := map[string]any{"teamId": "team_1", "projectId": "prj_1", "environment": "preview"}
	mismatch, err := executor.Execute(ctx, contract.TriggerExecuteRequest{
		TriggerID: "vercel.on_deployment_event", Operation: models.TriggerReceive,
		Input: map[string]any{
			"config":  previewConfig,
			"headers": map[string]string{"x-vercel-signature": vercelTriggerSignature(secret, body)},
			"rawBody": string(body),
			"payload": payload,
		},
		State: state,
	})
	if err != nil || mismatch.(map[string]any)["outcome"] != "ignored" {
		t.Fatalf("environment mismatch = %+v err=%v", mismatch, err)
	}

	deactivated, err := executor.Execute(ctx, base(false))
	if err != nil || deactivated.(map[string]any)["outcome"] != "ready" || !deleted {
		t.Fatalf("deactivate = %+v err=%v deleted=%v", deactivated, err, deleted)
	}
}
