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

func cronlyticTestExecutor(t *testing.T, handler http.HandlerFunc) *cronlyticExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewCronlyticExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	return executor
}

func cronlyticExecute(executor *cronlyticExecutor, action string, input map[string]any, credentials string) (any, error) {
	return executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    action,
		Input:       input,
		Credentials: credentials,
	})
}

func TestCronlyticExecutorJobs(t *testing.T) {
	t.Parallel()
	var requests []string
	var apiKey, userID, body string
	executor := cronlyticTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		body = string(raw)
		apiKey, userID = r.Header.Get("X-API-Key"), r.Header.Get("X-User-ID")
		requests = append(requests, r.Method+" "+r.URL.Path)
		if r.URL.Path == "/jobs" && r.Method == http.MethodGet {
			_, _ = io.WriteString(w, `[{"job_id":"j1","name":"Nightly"}]`)
			return
		}
		if strings.HasSuffix(r.URL.Path, "/logs") {
			_, _ = io.WriteString(w, `{"logs":["ok"]}`)
			return
		}
		_, _ = io.WriteString(w, `{"job_id":"j1"}`)
	})
	credentials := `{"apiKey":"secret","userId":"u1"}`

	out, err := cronlyticExecute(executor, "cronlytic.list_jobs", nil, credentials)
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	if jobs := out.(map[string]any)["jobs"].([]any); len(jobs) != 1 {
		t.Fatalf("output = %#v", out)
	}
	if _, err := cronlyticExecute(executor, "cronlytic.create_job", map[string]any{
		"name": "Nightly", "url": "https://example.com", "cron_expression": "* * * * *",
	}, credentials); err != nil {
		t.Fatalf("create: %v", err)
	}
	if body != `{"body":"","cron_expression":"* * * * *","headers":{},"method":"GET","name":"Nightly","url":"https://example.com"}` {
		t.Fatalf("body = %s", body)
	}
	if _, err := cronlyticExecute(executor, "cronlytic.get_job", map[string]any{"job_id": "j1"}, credentials); err != nil {
		t.Fatalf("get: %v", err)
	}
	if _, err := cronlyticExecute(executor, "cronlytic.update_job", map[string]any{
		"job_id": "j1", "name": "Renamed", "url": "https://example.com", "cron_expression": "0 * * * *",
	}, credentials); err != nil {
		t.Fatalf("update: %v", err)
	}
	if _, err := cronlyticExecute(executor, "cronlytic.pause_job", map[string]any{"job_id": "j1"}, credentials); err != nil {
		t.Fatalf("pause: %v", err)
	}
	if _, err := cronlyticExecute(executor, "cronlytic.resume_job", map[string]any{"job_id": "j1"}, credentials); err != nil {
		t.Fatalf("resume: %v", err)
	}
	if _, err := cronlyticExecute(executor, "cronlytic.get_job_logs", map[string]any{"job_id": "j1"}, credentials); err != nil {
		t.Fatalf("logs: %v", err)
	}
	if _, err := cronlyticExecute(executor, "cronlytic.delete_job", map[string]any{"job_id": "j1"}, credentials); err != nil {
		t.Fatalf("delete: %v", err)
	}
	if apiKey != "secret" || userID != "u1" {
		t.Fatalf("apiKey=%q userID=%q", apiKey, userID)
	}
	want := "GET /jobs,POST /jobs,GET /jobs/j1,PUT /jobs/j1,POST /jobs/j1/pause,POST /jobs/j1/resume,GET /jobs/j1/logs,DELETE /jobs/j1"
	if strings.Join(requests, ",") != want {
		t.Fatalf("requests = %v", requests)
	}
}

func TestCronlyticExecutorInputValidation(t *testing.T) {
	t.Parallel()
	executor := cronlyticTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected upstream call")
	})
	credentials := `{"apiKey":"secret","userId":"u1"}`
	for _, c := range []struct {
		action string
		input  map[string]any
	}{
		{"cronlytic.get_job", map[string]any{}},
		{"cronlytic.delete_job", map[string]any{"job_id": ".."}},
		{"cronlytic.create_job", map[string]any{"name": "n"}},
		{"cronlytic.create_job", map[string]any{"name": "n", "url": "https://example.com", "cron_expression": "* * * * *", "method": "TRACE"}},
		{"cronlytic.unknown", nil},
	} {
		_, err := cronlyticExecute(executor, c.action, c.input, credentials)
		code := "invalid_input"
		if c.action == "cronlytic.unknown" {
			code = "action_not_found"
		}
		providertest.AssertRuntimeCode(t, err, code)
	}
}

func TestCronlyticExecutorCredentialValidation(t *testing.T) {
	t.Parallel()
	executor := cronlyticTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected upstream call")
	})
	for _, credentials := range []string{"", "not-json", `{}`, `{"apiKey":"secret"}`, `{"userId":"u1"}`} {
		_, err := cronlyticExecute(executor, "cronlytic.list_jobs", nil, credentials)
		providertest.RequireRuntimeStatus(t, err, "connection_credential_invalid", http.StatusUnprocessableEntity)
	}
}

func TestCronlyticExecutorUpstreamErrorsAndRedaction(t *testing.T) {
	t.Parallel()
	for _, test := range []struct {
		status int
		body   string
		code   string
	}{
		{http.StatusTooManyRequests, `{"detail":"slow secret"}`, "rate_limited"},
		{http.StatusUnauthorized, `{"detail":"Invalid API key"}`, "provider_error"},
		{http.StatusInternalServerError, `{"detail":"boom"}`, "provider_error"},
		{http.StatusOK, `not json`, "provider_error"},
	} {
		executor := cronlyticTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(test.status)
			_, _ = io.WriteString(w, test.body)
		})
		_, err := cronlyticExecute(executor, "cronlytic.list_jobs", nil, `{"apiKey":"secret","userId":"u1"}`)
		providertest.AssertRuntimeCode(t, err, test.code)
		if strings.Contains(err.Error(), "secret") && test.status != http.StatusUnauthorized {
			t.Fatalf("secret leaked in error: %v", err)
		}
	}
}
