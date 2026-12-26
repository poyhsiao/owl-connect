package devtools

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

func TestKernelExecutorBrowserSessions(t *testing.T) {
	t.Parallel()
	const key = "kernel-secret-456"
	var methods, paths, bodies []string
	status := http.StatusOK
	body := `[{"id":"b1","status":"active"}]`
	server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		methods = append(methods, r.Method)
		paths = append(paths, r.URL.RequestURI())
		bodies = append(bodies, string(raw))
		w.Header().Set("x-limit", "10")
		w.Header().Set("x-offset", "0")
		w.Header().Set("x-has-more", "true")
		w.Header().Set("x-next-offset", "10")
		w.WriteHeader(status)
		_, _ = io.WriteString(w, body)
	})

	executor := NewKernelExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	ctx := context.Background()
	credentials := `{"apiKey":"` + key + `"}`

	out, err := executor.Execute(ctx, contract.ExecuteRequest{
		ActionID:    "kernel.list_browser_sessions",
		Credentials: credentials,
		Input:       map[string]any{"status": "active", "limit": float64(5), "tags": map[string]any{"env": "test"}},
	})
	if err != nil {
		t.Fatalf("list_browser_sessions: %v", err)
	}
	record := out.(map[string]any)
	if len(record["browser_sessions"].([]any)) != 1 || record["pagination"].(map[string]any)["has_more"] != true {
		t.Fatalf("out = %#v", out)
	}
	if methods[0] != http.MethodGet || !strings.Contains(paths[0], "status=active") || !strings.Contains(paths[0], "tags%5Benv%5D=test") {
		t.Fatalf("list request = %s %s", methods[0], paths[0])
	}

	body = `{"id":"b2","status":"active"}`
	if _, err := executor.Execute(ctx, contract.ExecuteRequest{
		ActionID:    "kernel.create_browser_session",
		Credentials: credentials,
		Input:       map[string]any{"name": "session", "headless": true},
	}); err != nil {
		t.Fatalf("create: %v", err)
	}
	if methods[1] != http.MethodPost || paths[1] != "/browsers" || !strings.Contains(bodies[1], `"headless":true`) {
		t.Fatalf("create request = %s %s %s", methods[1], paths[1], bodies[1])
	}

	if _, err := executor.Execute(ctx, contract.ExecuteRequest{
		ActionID:    "kernel.get_browser_session",
		Credentials: credentials,
		Input:       map[string]any{"id_or_name": "b2", "include_deleted": true},
	}); err != nil {
		t.Fatalf("get: %v", err)
	}
	if methods[2] != http.MethodGet || !strings.Contains(paths[2], "/browsers/b2?") || !strings.Contains(paths[2], "include_deleted=true") {
		t.Fatalf("get request = %s %s", methods[2], paths[2])
	}

	if _, err := executor.Execute(ctx, contract.ExecuteRequest{
		ActionID:    "kernel.update_browser_session",
		Credentials: credentials,
		Input:       map[string]any{"id_or_name": "b2", "name": "renamed"},
	}); err != nil {
		t.Fatalf("update: %v", err)
	}
	if methods[3] != http.MethodPatch || paths[3] != "/browsers/b2" || strings.Contains(bodies[3], "id_or_name") {
		t.Fatalf("update request = %s %s %s", methods[3], paths[3], bodies[3])
	}

	body = ""
	out, err = executor.Execute(ctx, contract.ExecuteRequest{
		ActionID:    "kernel.delete_browser_session",
		Credentials: credentials,
		Input:       map[string]any{"id_or_name": "b2"},
	})
	if err != nil {
		t.Fatalf("delete: %v", err)
	}
	if record := out.(map[string]any); record["deleted"] != true {
		t.Fatalf("out = %#v", out)
	}

	_, err = executor.Execute(ctx, contract.ExecuteRequest{
		ActionID:    "kernel.list_browser_sessions",
		Credentials: credentials,
		Input:       map[string]any{"status": "paused"},
	})
	providertest.AssertRuntimeCode(t, err, "invalid_input")
	_, err = executor.Execute(ctx, contract.ExecuteRequest{ActionID: "kernel.get_browser_session", Credentials: credentials})
	providertest.AssertRuntimeCode(t, err, "invalid_input")
	_, err = executor.Execute(ctx, contract.ExecuteRequest{ActionID: "kernel.list_browser_sessions", Credentials: "{}"})
	providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
	_, err = executor.Execute(ctx, contract.ExecuteRequest{ActionID: "kernel.unknown", Credentials: credentials})
	providertest.AssertRuntimeCode(t, err, "action_not_found")

	status, body = http.StatusTooManyRequests, `{"message":"slow down"}`
	_, err = executor.Execute(ctx, contract.ExecuteRequest{ActionID: "kernel.list_browser_sessions", Credentials: credentials})
	providertest.AssertRuntimeCode(t, err, "rate_limited")

	status, body = http.StatusUnauthorized, `{"message":"bad `+key+`"}`
	_, err = executor.Execute(ctx, contract.ExecuteRequest{ActionID: "kernel.list_browser_sessions", Credentials: credentials})
	providertest.AssertRuntimeCode(t, err, "provider_error")
	if err != nil && strings.Contains(err.Error(), key) {
		t.Fatalf("secret leaked: %v", err)
	}
}
