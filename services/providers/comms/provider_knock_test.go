package comms

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

func TestKnockExecutorActions(t *testing.T) {
	t.Parallel()
	const key = "knock-secret-789"
	var requests []string
	status := http.StatusOK
	body := `{"entries":[{"id":"u1","email":"a@b.c","name":"Alice"}],"page_info":{"after":"x","page_size":10}}`
	server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		requests = append(requests, r.Method+" "+r.URL.RequestURI()+" "+r.Header.Get("authorization")+" "+r.Header.Get("idempotency-key")+" "+string(raw))
		w.WriteHeader(status)
		_, _ = io.WriteString(w, body)
	})

	executor := NewKnockExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	ctx := context.Background()
	credentials := `{"apiKey":"` + key + `"}`

	out, err := executor.Execute(ctx, contract.ExecuteRequest{
		ActionID:    "knock.list_users",
		Credentials: credentials,
		Input:       map[string]any{"pageSize": float64(10), "include": []any{"email"}},
	})
	if err != nil {
		t.Fatalf("list_users: %v", err)
	}
	if record := out.(map[string]any); len(record["users"].([]any)) != 1 {
		t.Fatalf("out = %#v", out)
	}
	if !strings.Contains(requests[0], "page_size=10") || !strings.Contains(requests[0], "include%5B%5D=email") {
		t.Fatalf("list_users request = %q", requests[0])
	}

	body = `{"id":"u1","email":"a@b.c"}`
	out, err = executor.Execute(ctx, contract.ExecuteRequest{
		ActionID:    "knock.get_user",
		Credentials: credentials,
		Input:       map[string]any{"userId": "u1"},
	})
	if err != nil {
		t.Fatalf("get_user: %v", err)
	}
	if record := out.(map[string]any); record["user"].(map[string]any)["id"] != "u1" {
		t.Fatalf("out = %#v", out)
	}

	if _, err := executor.Execute(ctx, contract.ExecuteRequest{
		ActionID:    "knock.identify_user",
		Credentials: credentials,
		Input:       map[string]any{"userId": "u1", "email": "a@b.c", "properties": map[string]any{"plan": "pro"}},
	}); err != nil {
		t.Fatalf("identify_user: %v", err)
	}
	if !strings.Contains(requests[2], `PUT /users/u1 Bearer `+key+`  {"email":"a@b.c","plan":"pro"}`) &&
		!strings.Contains(requests[2], `"plan":"pro"`) {
		t.Fatalf("identify_user request = %q", requests[2])
	}

	body = ""
	out, err = executor.Execute(ctx, contract.ExecuteRequest{
		ActionID:    "knock.delete_user",
		Credentials: credentials,
		Input:       map[string]any{"userId": "u1"},
	})
	if err != nil {
		t.Fatalf("delete_user: %v", err)
	}
	if record := out.(map[string]any); record["success"] != true || record["userId"] != "u1" {
		t.Fatalf("out = %#v", out)
	}

	body = `{"workflow_run_id":"run-1"}`
	out, err = executor.Execute(ctx, contract.ExecuteRequest{
		ActionID:    "knock.trigger_workflow",
		Credentials: credentials,
		Input: map[string]any{
			"key": "welcome", "recipients": []any{"u1"}, "cancellationKey": "c1", "idempotencyKey": "idem-1",
		},
	})
	if err != nil {
		t.Fatalf("trigger_workflow: %v", err)
	}
	if record := out.(map[string]any); record["workflowRunId"] != "run-1" {
		t.Fatalf("out = %#v", out)
	}
	if !strings.Contains(requests[4], "POST /workflows/welcome/trigger Bearer "+key+" idem-1") ||
		!strings.Contains(requests[4], `"cancellation_key":"c1"`) {
		t.Fatalf("trigger_workflow request = %q", requests[4])
	}

	_, err = executor.Execute(ctx, contract.ExecuteRequest{ActionID: "knock.trigger_workflow", Credentials: credentials})
	providertest.AssertRuntimeCode(t, err, "invalid_input")
	_, err = executor.Execute(ctx, contract.ExecuteRequest{
		ActionID:    "knock.list_users",
		Credentials: credentials,
		Input:       map[string]any{"pageSize": float64(100)},
	})
	providertest.AssertRuntimeCode(t, err, "invalid_input")
	_, err = executor.Execute(ctx, contract.ExecuteRequest{ActionID: "knock.list_users", Credentials: "{}"})
	providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
	_, err = executor.Execute(ctx, contract.ExecuteRequest{ActionID: "knock.unknown", Credentials: credentials})
	providertest.AssertRuntimeCode(t, err, "action_not_found")

	status, body = http.StatusTooManyRequests, `{"message":"slow down"}`
	_, err = executor.Execute(ctx, contract.ExecuteRequest{ActionID: "knock.list_users", Credentials: credentials})
	providertest.AssertRuntimeCode(t, err, "rate_limited")

	status, body = http.StatusUnauthorized, `{"message":"bad `+key+`"}`
	_, err = executor.Execute(ctx, contract.ExecuteRequest{ActionID: "knock.list_users", Credentials: credentials})
	providertest.AssertRuntimeCode(t, err, "provider_error")
	if err != nil && strings.Contains(err.Error(), key) {
		t.Fatalf("secret leaked: %v", err)
	}
}
