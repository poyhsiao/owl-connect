package comms

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"app/models"
	"app/services/contract"
)

func slackTriggerTestExecutor(t *testing.T, handler http.HandlerFunc) *SlackTriggerExecutor {
	t.Helper()
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)
	executor := NewSlackTriggerExecutor()
	executor.baseURL = server.URL
	executor.client = server.Client()
	return executor
}

func slackTriggerTestConfig() map[string]any {
	return map[string]any{
		"channelId":             "C0122KQ70S7E",
		"fromUserIds":           []any{},
		"ignoreUserIds":         []any{},
		"includeBotMessages":    false,
		"includeSystemMessages": false,
		"maxMessagesPerPoll":    float64(15),
		"textContains":          "hello",
	}
}

func pollIsPermanent(err error) bool {
	var runtimeErr *contract.RuntimeError
	return errors.As(err, &runtimeErr) && runtimeErr.Code == contract.ErrInvalidInput.Code
}

func pollIsConnection(err error) bool {
	var runtimeErr *contract.RuntimeError
	return errors.As(err, &runtimeErr) && runtimeErr.Code == contract.ErrTriggerConnectionError.Code
}

func TestSlackTriggerSeedPollAndFailures(t *testing.T) {
	ctx := context.Background()
	credentials := `{"accessToken":"sl-token"}`
	config := slackTriggerTestConfig()

	executor := slackTriggerTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("content-type", "application/json")
		if r.Header.Get("authorization") != "Bearer sl-token" {
			_, _ = w.Write([]byte(`{"ok":false,"error":"invalid_auth"}`))
			return
		}
		if r.URL.Path != "/conversations.history" {
			http.NotFound(w, r)
			return
		}
		query := r.URL.Query()
		switch {
		case query.Get("limit") == "1":
			_, _ = w.Write([]byte(`{"ok":true,"messages":[{"ts":"1767225600.000100","user":"U1","text":"old"}]}`))
		case query.Get("oldest") == "1767225599.000000":
			_, _ = w.Write([]byte(`{"ok":true,"has_more":false,"messages":[{"ts":"1767225603.000003","user":"U2","text":"say HELLO there"},{"ts":"1767225602.000002","user":"U1","bot_id":"B1","subtype":"bot_message","text":"hello bot"},{"ts":"bad-ts","user":"U1","text":"hello bad ts"},{"ts":"1767225601.000001","user":"U1","text":"hello old"}]}`))
		case query.Get("oldest") == "1767225590.000000" && query.Get("latest") == "":
			_, _ = w.Write([]byte(`{"ok":true,"has_more":true,"messages":[{"ts":"1767225704.000004","user":"U1","text":"hello new"},{"ts":"1767225703.000003","user":"U1","text":"hello mid"}]}`))
		case query.Get("latest") == "1767225703.000003":
			_, _ = w.Write([]byte(`{"ok":true,"has_more":false,"messages":[{"ts":"1767225704.000004","user":"U1","text":"hello new"}]}`))
		default:
			_, _ = w.Write([]byte(`{"ok":true,"has_more":false,"messages":[]}`))
		}
	})
	call := func(checkpoint any) (any, error) {
		return executor.Execute(ctx, contract.TriggerExecuteRequest{
			TriggerID: "slack.on_message_posted", Operation: models.TriggerRead,
			Credentials: credentials, Input: map[string]any{"config": config, "checkpoint": checkpoint},
		})
	}

	seed, err := call(nil)
	if err != nil {
		t.Fatalf("seed: %v", err)
	}
	seedOut := seed.(map[string]any)
	seedCP := seedOut["checkpoint"].(map[string]any)
	if seedCP["lastTs"] != "1767225600.000100" || len(seedOut["events"].([]any)) != 0 {
		t.Fatalf("seed = %+v", seed)
	}

	read, err := call(map[string]any{"lastTs": "1767225599.000000"})
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	out := read.(map[string]any)
	events := out["events"].([]any)
	if len(events) != 2 || out["filtered"] != 1 {
		t.Fatalf("events = %d filtered = %v (%+v)", len(events), out["filtered"], out)
	}
	first := events[0].(map[string]any)["payload"].(map[string]any)
	second := events[1].(map[string]any)["payload"].(map[string]any)
	if first["messageTs"] != "1767225601.000001" || second["messageTs"] != "1767225603.000003" {
		t.Fatalf("order = %v, %v", first["messageTs"], second["messageTs"])
	}
	if first["dedupeKey"] != nil {
		t.Fatalf("payload leaking dedupeKey: %+v", first)
	}
	if events[0].(map[string]any)["dedupeKey"] != "C0122KQ70S7E:1767225601.000001" {
		t.Fatalf("dedupeKey = %+v", events[0])
	}
	if out["checkpoint"].(map[string]any)["lastTs"] != "1767225603.000003" {
		t.Fatalf("checkpoint = %+v", out["checkpoint"])
	}

	drain, err := call(map[string]any{"lastTs": "1767225590.000000"})
	if err != nil {
		t.Fatalf("drain: %v", err)
	}
	drainCP := drain.(map[string]any)["checkpoint"].(map[string]any)
	if drainCP["lastTs"] != "1767225590.000000" || drainCP["drainLatest"] != "1767225703.000003" || drainCP["pendingHighTs"] != "1767225704.000004" {
		t.Fatalf("drain checkpoint = %+v", drainCP)
	}
	drained, err := call(drainCP)
	if err != nil {
		t.Fatalf("drained: %v", err)
	}
	if cp := drained.(map[string]any)["checkpoint"].(map[string]any); cp["lastTs"] != "1767225704.000004" || cp["drainLatest"] != nil {
		t.Fatalf("drained checkpoint = %+v", cp)
	}

	if _, err := call(map[string]any{}); err == nil || !pollIsPermanent(err) {
		t.Fatalf("missing lastTs err = %v", err)
	}
	if _, err := call(map[string]any{"lastTs": "1767225599.000000", "drainLatest": "1767225603.000003"}); err == nil || !pollIsPermanent(err) {
		t.Fatalf("incomplete drain err = %v", err)
	}
	if _, err := executor.Execute(ctx, contract.TriggerExecuteRequest{
		TriggerID: "slack.on_message_posted", Operation: models.TriggerRead,
		Credentials: `{"accessToken":"wrong"}`, Input: map[string]any{"config": config},
	}); err == nil || !pollIsConnection(err) {
		t.Fatalf("bad credentials err = %v", err)
	}
}

func TestSlackTriggerMissingScope(t *testing.T) {
	executor := slackTriggerTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("content-type", "application/json")
		_, _ = w.Write([]byte(`{"ok":false,"error":"missing_scope"}`))
	})
	_, err := executor.Execute(context.Background(), contract.TriggerExecuteRequest{
		TriggerID: "slack.on_message_posted", Operation: models.TriggerRead,
		Credentials: `{"accessToken":"sl-token"}`, Input: map[string]any{"config": slackTriggerTestConfig()},
	})
	var runtimeErr *contract.RuntimeError
	if !errors.As(err, &runtimeErr) || runtimeErr.Code != contract.ErrScopeMissing.Code || runtimeErr.Status != http.StatusForbidden {
		t.Fatalf("missing_scope err = %v", err)
	}
}
