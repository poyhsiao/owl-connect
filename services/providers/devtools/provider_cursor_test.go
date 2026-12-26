package devtools

import (
	"context"
	"encoding/base64"
	"io"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

func cursorTestExecutor(t *testing.T, handler http.HandlerFunc) *cursorExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewCursorExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	return executor
}

func cursorExecute(executor *cursorExecutor, action string, input map[string]any, credentials string) (any, error) {
	return executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    action,
		Input:       input,
		Credentials: credentials,
	})
}

func TestCursorExecutorAgentsAndRuns(t *testing.T) {
	t.Parallel()
	var requests []string
	var authorization, body string
	executor := cursorTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		body = string(raw)
		authorization = r.Header.Get("Authorization")
		requests = append(requests, r.Method+" "+r.URL.RequestURI())
		_, _ = io.WriteString(w, `{"id":"bc-1","runId":"run-1","teamMembers":[],"events":[],"pagination":{},"data":[],"period":{},"teamMemberSpend":[],"subscriptionCycleStart":1,"totalMembers":0,"totalPages":0}`)
	})
	credentials := `{"apiKey":"secret"}`

	out, err := cursorExecute(executor, "cursor.create_agent", map[string]any{
		"prompt": map[string]any{"text": "fix bug"}, "mode": "agent",
	}, credentials)
	if err != nil {
		t.Fatalf("create_agent: %v", err)
	}
	if body != `{"mode":"agent","prompt":{"text":"fix bug"}}` {
		t.Fatalf("body = %s", body)
	}
	if out.(map[string]any)["id"] != "bc-1" {
		t.Fatalf("output = %#v", out)
	}
	if _, err := cursorExecute(executor, "cursor.list_agents", map[string]any{"limit": float64(5)}, credentials); err != nil {
		t.Fatalf("list_agents: %v", err)
	}
	if _, err := cursorExecute(executor, "cursor.get_agent", map[string]any{"agentId": "bc-1"}, credentials); err != nil {
		t.Fatalf("get_agent: %v", err)
	}
	if _, err := cursorExecute(executor, "cursor.create_run", map[string]any{
		"agentId": "bc-1", "prompt": map[string]any{"text": "continue"},
	}, credentials); err != nil {
		t.Fatalf("create_run: %v", err)
	}
	if _, err := cursorExecute(executor, "cursor.list_runs", map[string]any{"agentId": "bc-1"}, credentials); err != nil {
		t.Fatalf("list_runs: %v", err)
	}
	if _, err := cursorExecute(executor, "cursor.get_run", map[string]any{"agentId": "bc-1", "runId": "run-1"}, credentials); err != nil {
		t.Fatalf("get_run: %v", err)
	}
	if _, err := cursorExecute(executor, "cursor.cancel_run", map[string]any{"agentId": "bc-1", "runId": "run-1"}, credentials); err != nil {
		t.Fatalf("cancel_run: %v", err)
	}
	if _, err := cursorExecute(executor, "cursor.archive_agent", map[string]any{"agentId": "bc-1"}, credentials); err != nil {
		t.Fatalf("archive_agent: %v", err)
	}
	if _, err := cursorExecute(executor, "cursor.unarchive_agent", map[string]any{"agentId": "bc-1"}, credentials); err != nil {
		t.Fatalf("unarchive_agent: %v", err)
	}
	if _, err := cursorExecute(executor, "cursor.delete_agent", map[string]any{"agentId": "bc-1"}, credentials); err != nil {
		t.Fatalf("delete_agent: %v", err)
	}
	wantAuth := "Basic " + base64.StdEncoding.EncodeToString([]byte("secret:"))
	if authorization != wantAuth {
		t.Fatalf("authorization = %q", authorization)
	}
	want := "POST /v1/agents,GET /v1/agents?limit=5,GET /v1/agents/bc-1,POST /v1/agents/bc-1/runs," +
		"GET /v1/agents/bc-1/runs,GET /v1/agents/bc-1/runs/run-1,POST /v1/agents/bc-1/runs/run-1/cancel," +
		"POST /v1/agents/bc-1/archive,POST /v1/agents/bc-1/unarchive,DELETE /v1/agents/bc-1"
	if strings.Join(requests, ",") != want {
		t.Fatalf("requests = %q", strings.Join(requests, ","))
	}
}

func TestCursorExecutorAdminActions(t *testing.T) {
	t.Parallel()
	var requests []string
	var body string
	executor := cursorTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		body = string(raw)
		requests = append(requests, r.Method+" "+r.URL.RequestURI())
		_, _ = io.WriteString(w, `{"teamMembers":[{"id":1}],"events":[{"event_id":"e1"}],"pagination":{"page":1},"data":[],"period":{},"teamMemberSpend":[],"subscriptionCycleStart":1,"totalMembers":1,"totalPages":1}`)
	})
	credentials := `{"apiKey":"secret"}`

	out, err := cursorExecute(executor, "cursor.list_models", nil, credentials)
	if err != nil {
		t.Fatalf("models: %v", err)
	}
	if out.(map[string]any)["pagination"] == nil {
		t.Fatalf("output = %#v", out)
	}
	out, err = cursorExecute(executor, "cursor.list_team_members", nil, credentials)
	if err != nil {
		t.Fatalf("members: %v", err)
	}
	if len(out.(map[string]any)["teamMembers"].([]any)) != 1 {
		t.Fatalf("output = %#v", out)
	}
	out, err = cursorExecute(executor, "cursor.list_audit_logs", map[string]any{
		"page": float64(2), "eventTypes": []any{"login"}, "users": []any{"a@b.co"},
	}, credentials)
	if err != nil {
		t.Fatalf("logs: %v", err)
	}
	if len(out.(map[string]any)["events"].([]any)) != 1 {
		t.Fatalf("output = %#v", out)
	}
	if _, err := cursorExecute(executor, "cursor.get_daily_usage_data", map[string]any{
		"startDate": float64(1000), "endDate": float64(2000),
	}, credentials); err != nil {
		t.Fatalf("usage: %v", err)
	}
	if body != `{"endDate":2000,"startDate":1000}` {
		t.Fatalf("usage body = %s", body)
	}
	out, err = cursorExecute(executor, "cursor.get_team_spend", map[string]any{"sortBy": "amount"}, credentials)
	if err != nil {
		t.Fatalf("spend: %v", err)
	}
	if body != `{"sortBy":"amount"}` {
		t.Fatalf("spend body = %s", body)
	}
	if out.(map[string]any)["totalMembers"] != float64(1) {
		t.Fatalf("output = %#v", out)
	}
	want := "GET /v1/models,GET /teams/members,GET /teams/audit-logs?eventTypes=login&page=2&users=a%40b.co," +
		"POST /teams/daily-usage-data,POST /teams/spend"
	if strings.Join(requests, ",") != want {
		t.Fatalf("requests = %q", strings.Join(requests, ","))
	}
}

func TestCursorExecutorInputValidation(t *testing.T) {
	t.Parallel()
	executor := cursorTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected upstream call")
	})
	credentials := `{"apiKey":"secret"}`
	for _, c := range []struct {
		action string
		input  map[string]any
	}{
		{"cursor.create_agent", map[string]any{}},
		{"cursor.create_agent", map[string]any{"prompt": map[string]any{"text": "hi"}, "mode": "invalid"}},
		{"cursor.get_agent", map[string]any{}},
		{"cursor.get_agent", map[string]any{"agentId": ".."}},
		{"cursor.get_run", map[string]any{"agentId": "bc-1", "runId": ".."}},
		{"cursor.get_daily_usage_data", map[string]any{"startDate": float64(1)}},
		{"cursor.get_team_spend", map[string]any{"sortDirection": "up"}},
		{"cursor.unknown", nil},
	} {
		_, err := cursorExecute(executor, c.action, c.input, credentials)
		code := "invalid_input"
		if c.action == "cursor.unknown" {
			code = "action_not_found"
		}
		providertest.AssertRuntimeCode(t, err, code)
	}
}

func TestCursorExecutorCredentialValidation(t *testing.T) {
	t.Parallel()
	executor := cursorTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected upstream call")
	})
	for _, credentials := range []string{"", "not-json", `{}`, `{"apiKey":" "}`} {
		_, err := cursorExecute(executor, "cursor.list_models", nil, credentials)
		providertest.RequireRuntimeStatus(t, err, "connection_credential_invalid", http.StatusUnprocessableEntity)
	}
}

func TestCursorExecutorUpstreamErrorsAndRedaction(t *testing.T) {
	t.Parallel()
	for _, test := range []struct {
		status int
		body   string
		code   string
	}{
		{http.StatusTooManyRequests, `{"error":{"message":"slow secret"}}`, "rate_limited"},
		{http.StatusUnauthorized, `{"message":"bad secret"}`, "provider_error"},
		{http.StatusBadRequest, `{"error":"invalid secret"}`, "provider_error"},
		{http.StatusInternalServerError, `{}`, "provider_error"},
		{http.StatusOK, `not json`, "provider_error"},
	} {
		executor := cursorTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(test.status)
			_, _ = io.WriteString(w, test.body)
		})
		_, err := cursorExecute(executor, "cursor.list_models", nil, `{"apiKey":"secret"}`)
		providertest.AssertRuntimeCode(t, err, test.code)
		if strings.Contains(err.Error(), "secret") {
			t.Fatalf("secret leaked in error: %v", err)
		}
	}
}
