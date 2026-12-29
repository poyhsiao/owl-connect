package ai

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const (
	skyvernTestCredentials = `{"apiKey":"skyvern-secret"}`
	skyvernTestRun         = `{"run_id":"run-1","status":"completed","run_type":"task","created_at":"2026-01-01","task_run_type":"task"}`
)

func newSkyvernTestExecutor(t *testing.T, handler http.HandlerFunc) *skyvernExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewSkyvernExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestSkyvernActions(t *testing.T) {
	t.Parallel()
	var gotMethod, gotPath, gotKey, gotQuery, gotBody string
	executor := newSkyvernTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		gotMethod, gotPath, gotKey, gotQuery = r.Method, r.URL.Path, r.Header.Get("x-api-key"), r.URL.RawQuery
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		raw, _ := json.Marshal(body)
		gotBody = string(raw)
		if r.Method == http.MethodGet && gotPath == "/v1/runs" {
			_, _ = w.Write([]byte(`[` + skyvernTestRun + `]`))
			return
		}
		_, _ = w.Write([]byte(skyvernTestRun))
	})

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "skyvern.run_task", Input: map[string]any{"prompt": "open site", "maxSteps": float64(5)}, Credentials: skyvernTestCredentials,
	})
	if err != nil {
		t.Fatalf("run_task: %v", err)
	}
	if gotMethod != http.MethodPost || gotPath != "/v1/run/tasks" || gotKey != "skyvern-secret" || !strings.Contains(gotBody, `"max_steps":5`) {
		t.Fatalf("method=%s path=%s body=%s", gotMethod, gotPath, gotBody)
	}
	if out.(map[string]any)["run"].(map[string]any)["runId"] != "run-1" {
		t.Fatalf("out=%#v", out)
	}

	out, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "skyvern.get_run", Input: map[string]any{"runId": "run-1"}, Credentials: skyvernTestCredentials,
	})
	if err != nil {
		t.Fatalf("get_run: %v", err)
	}
	if gotPath != "/v1/runs/run-1" || out.(map[string]any)["run"].(map[string]any)["createdAt"] != "2026-01-01" {
		t.Fatalf("path=%s out=%#v", gotPath, out)
	}

	out, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "skyvern.cancel_run", Input: map[string]any{"runId": "run-1"}, Credentials: skyvernTestCredentials,
	})
	if err != nil {
		t.Fatalf("cancel_run: %v", err)
	}
	if gotPath != "/v1/runs/run-1/cancel" || out.(map[string]any)["canceled"] != true {
		t.Fatalf("path=%s out=%#v", gotPath, out)
	}

	out, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "skyvern.list_runs", Input: map[string]any{"page": float64(1), "statuses": []any{"completed"}}, Credentials: skyvernTestCredentials,
	})
	if err != nil {
		t.Fatalf("list_runs: %v", err)
	}
	if gotPath != "/v1/runs" || !strings.Contains(gotQuery, "status=completed") || len(out.(map[string]any)["runs"].([]any)) != 1 {
		t.Fatalf("path=%s query=%s out=%#v", gotPath, gotQuery, out)
	}
}

func TestSkyvernValidationAndErrors(t *testing.T) {
	t.Parallel()
	executor := newSkyvernTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"detail":"bad skyvern-secret"}`))
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "skyvern.run_task", Credentials: skyvernTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, "invalid_input")
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "skyvern.get_run", Credentials: skyvernTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, "invalid_input")
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "skyvern.list_runs", Credentials: skyvernTestCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
	if strings.Contains(err.Error(), "skyvern-secret") || !strings.Contains(err.Error(), "[REDACTED]") {
		t.Fatalf("secret leaked: %v", err)
	}
	for _, credentials := range []string{"", "not-json", `{"apiKey":" "}`} {
		_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "skyvern.list_runs", Credentials: credentials,
		})
		providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
	}
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "skyvern.unknown", Credentials: skyvernTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, "action_not_found")
}
