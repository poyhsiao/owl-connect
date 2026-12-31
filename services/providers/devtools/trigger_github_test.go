package devtools

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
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

func githubTestSignature(secret string, body []byte) string {
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write(body)
	return "sha256=" + hex.EncodeToString(mac.Sum(nil))
}

func TestGithubRepoTriggerReconcileLifecycle(t *testing.T) {
	var mu sync.Mutex
	hooks := []map[string]any{}
	posts, patches, deletes := 0, 0, 0
	lastCreate := map[string]any{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("authorization") != "Bearer gh-token" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		w.Header().Set("content-type", "application/json")
		mu.Lock()
		defer mu.Unlock()
		switch {
		case r.Method == http.MethodGet && strings.HasSuffix(r.URL.Path, "/hooks"):
			items := make([]any, 0, len(hooks))
			for _, hook := range hooks {
				items = append(items, hook)
			}
			_ = json.NewEncoder(w).Encode(items)
		case r.Method == http.MethodPost && strings.HasSuffix(r.URL.Path, "/hooks"):
			posts++
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			lastCreate = body
			hooks = append(hooks, map[string]any{
				"id":     77,
				"config": body["config"],
				"events": body["events"],
			})
			w.WriteHeader(http.StatusCreated)
			_, _ = w.Write([]byte(`{"id":77}`))
		case r.Method == http.MethodPatch && strings.HasSuffix(r.URL.Path, "/hooks/77"):
			patches++
			_, _ = w.Write([]byte(`{"id":77}`))
		case r.Method == http.MethodDelete && strings.HasSuffix(r.URL.Path, "/hooks/77"):
			deletes++
			hooks = nil
			w.WriteHeader(http.StatusNoContent)
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	executor := NewGithubTriggerExecutor()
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
			TriggerID: "github.on_repo_event", Operation: models.TriggerReconcile,
			Credentials: `{"apiKey":"gh-token"}`,
			Input: map[string]any{
				"config": map[string]any{
					"owner": "acme", "repo": "app",
					"events": []any{"push", "issues", "push"}, "insecureSsl": true,
				},
				"endpointUrl":    "https://flow.example/hook",
				"callbackSecret": "cb-secret",
				"requestKey":     "key-1",
				"active":         active,
			},
			State: state,
		}
	}

	created, err := executor.Execute(context.Background(), base(true))
	if err != nil || created.(map[string]any)["outcome"] != "ready" {
		t.Fatalf("create = %+v err=%v", created, err)
	}
	if hookID, _ := subscription["hookId"].(string); hookID != "77" {
		t.Fatalf("subscription = %+v, want hookId 77", subscription)
	}
	if posts != 1 || patches != 1 {
		t.Fatalf("calls = posts %d patches %d, want 1/1", posts, patches)
	}
	config, _ := lastCreate["config"].(map[string]any)
	events, _ := lastCreate["events"].([]any)
	if lastCreate["active"] != true || lastCreate["name"] != "web" || config["url"] != "https://flow.example/hook" ||
		config["secret"] != "cb-secret" || config["content_type"] != "json" || config["insecure_ssl"] != "1" ||
		len(events) != 2 {
		t.Fatalf("create body = %+v", lastCreate)
	}

	// A second reconcile with saved hookId updates the existing hook only.
	state.Subscription = map[string]any{"hookId": "77"}
	if _, err := executor.Execute(context.Background(), base(true)); err != nil {
		t.Fatalf("repeat: %v", err)
	}
	if patches != 2 {
		t.Fatalf("patches = %d, want 2", patches)
	}

	deactivated, err := executor.Execute(context.Background(), base(false))
	if err != nil || deactivated.(map[string]any)["outcome"] != "ready" {
		t.Fatalf("deactivate = %+v err=%v", deactivated, err)
	}
	if deletes != 1 || len(subscription) != 0 {
		t.Fatalf("deletes = %d subscription = %+v", deletes, subscription)
	}
}

func TestGithubRepoTriggerReceiveVerifiesSignature(t *testing.T) {
	executor := NewGithubTriggerExecutor()
	body := []byte(`{"ref":"refs/heads/main"}`)
	base := contract.TriggerExecuteRequest{
		TriggerID: "github.on_repo_event", Operation: models.TriggerReceive,
		Input: map[string]any{
			"config":         map[string]any{"events": []any{"push"}},
			"callbackSecret": "cb-secret",
			"rawBody":        string(body),
			"payload":        map[string]any{"ref": "refs/heads/main"},
		},
	}

	valid := base
	valid.Input = cloneGithubInput(base.Input)
	valid.Input["headers"] = map[string]string{
		"x-hub-signature-256": githubTestSignature("cb-secret", body),
		"x-github-event":      "push",
		"x-github-delivery":   "delivery-1",
	}
	out, err := executor.Execute(context.Background(), valid)
	if err != nil {
		t.Fatalf("receive: %v", err)
	}
	record := out.(map[string]any)
	outputs := record["outputs"].(map[string]any)
	if record["outcome"] != "event" || record["dedupeKey"] != "delivery-1" ||
		outputs["event"] != "push" || outputs["deliveryId"] != "delivery-1" {
		t.Fatalf("receive = %+v", out)
	}

	bad := base
	bad.Input = cloneGithubInput(base.Input)
	bad.Input["headers"] = map[string]string{
		"x-hub-signature-256": githubTestSignature("other-secret", body),
		"x-github-event":      "push",
	}
	if out, _ := executor.Execute(context.Background(), bad); out.(map[string]any)["status"] != 404 {
		t.Fatalf("bad signature = %+v, want 404", out)
	}

	ping := base
	ping.Input = cloneGithubInput(base.Input)
	ping.Input["headers"] = map[string]string{
		"x-hub-signature-256": githubTestSignature("cb-secret", body),
		"x-github-event":      "ping",
	}
	if out, _ := executor.Execute(context.Background(), ping); out.(map[string]any)["outcome"] != "ignored" {
		t.Fatalf("ping = %+v, want ignored", out)
	}

	unsubscribed := base
	unsubscribed.Input = cloneGithubInput(base.Input)
	unsubscribed.Input["headers"] = map[string]string{
		"x-hub-signature-256": githubTestSignature("cb-secret", body),
		"x-github-event":      "issues",
	}
	if out, _ := executor.Execute(context.Background(), unsubscribed); out.(map[string]any)["outcome"] != "ignored" {
		t.Fatalf("unsubscribed = %+v, want ignored", out)
	}
}

func cloneGithubInput(input map[string]any) map[string]any {
	out := make(map[string]any, len(input))
	for key, value := range input {
		out[key] = value
	}
	return out
}

func TestGithubPullRequestTriggerReconcileAndListener(t *testing.T) {
	title := "Initial"
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("authorization") != "Bearer gh-token" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		w.Header().Set("content-type", "application/json")
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/repos/acme/app/pulls/5":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"id": 9001, "number": 5, "title": title, "html_url": "https://github.com/acme/app/pull/5",
				"state": "open", "draft": false, "merged": false, "updated_at": "2026-01-02T03:04:05Z",
				"head": map[string]any{"sha": "headsha"}, "base": map[string]any{"sha": "basesha"},
			})
		case r.Method == http.MethodGet && strings.HasSuffix(r.URL.Path, "/hooks"):
			_, _ = w.Write([]byte(`[]`))
		case r.Method == http.MethodPost && strings.HasSuffix(r.URL.Path, "/hooks"):
			w.WriteHeader(http.StatusCreated)
			_, _ = w.Write([]byte(`{"id":12}`))
		case r.Method == http.MethodPatch && strings.HasSuffix(r.URL.Path, "/hooks/12"):
			_, _ = w.Write([]byte(`{"id":12}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	executor := NewGithubTriggerExecutor()
	executor.client = server.Client()
	executor.baseURL = server.URL
	checkpoint := any(nil)
	subscription := map[string]any{}
	state := &contract.TriggerState{
		Subscription: subscription,
		SaveCheckpoint: func(value any) error {
			checkpoint = value
			return nil
		},
		SaveSubscription: func(value map[string]any, _ time.Time) error {
			subscription = value
			return nil
		},
	}
	config := map[string]any{"owner": "acme", "repo": "app", "number": float64(5)}
	now := time.Unix(1700000000, 0)

	reconcile := contract.TriggerExecuteRequest{
		TriggerID: "github.watch_pull_request", Operation: models.TriggerReconcile,
		Credentials: `{"apiKey":"gh-token"}`,
		Input: map[string]any{
			"config": config, "endpointUrl": "https://flow.example/hook",
			"callbackSecret": "cb-secret", "requestKey": "pr-1", "active": true,
		},
		State: state, Now: now,
	}
	if out, err := executor.Execute(context.Background(), reconcile); err != nil || out.(map[string]any)["outcome"] != "ready" {
		t.Fatalf("reconcile = %+v err=%v", out, err)
	}
	saved, ok := checkpoint.(map[string]any)
	if !ok || saved["sequence"] != 0 || !strings.HasPrefix(saved["version"].(string), "sha256:") {
		t.Fatalf("checkpoint = %+v", checkpoint)
	}
	if subscription["hookId"] != "12" {
		t.Fatalf("subscription = %+v", subscription)
	}

	read := contract.TriggerExecuteRequest{
		TriggerID: "github.watch_pull_request", Operation: models.TriggerRead,
		Credentials: `{"apiKey":"gh-token"}`,
		Input:       map[string]any{"config": config, "checkpoint": saved},
		Now:         now,
	}
	same, err := executor.Execute(context.Background(), read)
	if err != nil {
		t.Fatalf("read same: %v", err)
	}
	sameRecord := same.(map[string]any)
	if sameRecord["outputs"] != nil || sameRecord["dedupeKey"] != saved["version"] || sameRecord["hasMore"] != false {
		t.Fatalf("same read = %+v", sameRecord)
	}

	title = "Renamed"
	changed, err := executor.Execute(context.Background(), read)
	if err != nil {
		t.Fatalf("read changed: %v", err)
	}
	changedRecord := changed.(map[string]any)
	nextCheckpoint := changedRecord["checkpoint"].(map[string]any)
	outputs := changedRecord["outputs"].(map[string]any)
	if nextCheckpoint["sequence"] != int64(1) || !strings.HasPrefix(changedRecord["dedupeKey"].(string), "1:sha256:") ||
		outputs["pullRequest"].(map[string]any)["title"] != "Renamed" {
		t.Fatalf("changed read = %+v", changedRecord)
	}

	// Webhook deliveries wake the watcher only for the watched pull request.
	receive := contract.TriggerExecuteRequest{
		TriggerID: "github.watch_pull_request", Operation: models.TriggerReceive,
		Credentials: `{"apiKey":"gh-token"}`,
		Input: map[string]any{
			"config": config, "callbackSecret": "cb-secret",
			"rawBody": `{"number":5}`,
			"payload": map[string]any{"number": float64(5)},
			"headers": map[string]string{
				"x-hub-signature-256": githubTestSignature("cb-secret", []byte(`{"number":5}`)),
				"x-github-event":      "pull_request",
			},
		},
	}
	if out, err := executor.Execute(context.Background(), receive); err != nil || out.(map[string]any)["outcome"] != "wake" {
		t.Fatalf("receive wake = %+v err=%v", out, err)
	}
	other := receive
	other.Input = cloneGithubInput(receive.Input)
	other.Input["rawBody"] = `{"number":6}`
	other.Input["payload"] = map[string]any{"number": float64(6)}
	other.Input["headers"] = map[string]string{
		"x-hub-signature-256": githubTestSignature("cb-secret", []byte(`{"number":6}`)),
		"x-github-event":      "pull_request",
	}
	if out, err := executor.Execute(context.Background(), other); err != nil || out.(map[string]any)["outcome"] != "ignored" {
		t.Fatalf("receive other = %+v err=%v", out, err)
	}

	invalidCheckpoint := contract.TriggerExecuteRequest{
		TriggerID: "github.watch_pull_request", Operation: models.TriggerRead,
		Credentials: `{"apiKey":"gh-token"}`,
		Input:       map[string]any{"config": config, "checkpoint": map[string]any{"version": "x"}},
	}
	if _, err := executor.Execute(context.Background(), invalidCheckpoint); err == nil ||
		!strings.Contains(err.Error(), "checkpoint is invalid") {
		t.Fatalf("invalid checkpoint err = %v", err)
	}
}
