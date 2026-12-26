package productivity

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

func dailybotTestExecutor(t *testing.T, handler http.HandlerFunc) *dailybotExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewDailybotExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	return executor
}

func dailybotExecute(executor *dailybotExecutor, action string, input map[string]any, credentials string) (any, error) {
	return executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    action,
		Input:       input,
		Credentials: credentials,
	})
}

func TestDailybotExecutorReads(t *testing.T) {
	t.Parallel()
	var requests []string
	var apiKey string
	executor := dailybotTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		requests = append(requests, r.Method+" "+r.URL.RequestURI())
		apiKey = r.Header.Get("X-API-KEY")
		if r.URL.Path == "/v1/users/" || r.URL.Path == "/v1/teams/" {
			_, _ = io.WriteString(w, `{"count":2,"results":[{"id":"1"}]}`)
			return
		}
		if strings.HasSuffix(r.URL.Path, "/members/") {
			_, _ = io.WriteString(w, `{"count":1,"results":[{"id":"u1"}]}`)
			return
		}
		if strings.Contains(r.URL.Path, "/users/") || strings.Contains(r.URL.Path, "/teams/") {
			_, _ = io.WriteString(w, `{"id":"1"}`)
			return
		}
		_, _ = io.WriteString(w, `{"id":"1"}`)
	})
	credentials := `{"apiKey":"secret"}`

	out, err := dailybotExecute(executor, "dailybot.get_me", nil, credentials)
	if err != nil {
		t.Fatalf("me: %v", err)
	}
	if out.(map[string]any)["profile"].(map[string]any)["id"] != "1" {
		t.Fatalf("output = %#v", out)
	}
	if _, err := dailybotExecute(executor, "dailybot.get_organization", nil, credentials); err != nil {
		t.Fatalf("organization: %v", err)
	}
	out, err = dailybotExecute(executor, "dailybot.list_users", map[string]any{"is_active": true, "limit": float64(10)}, credentials)
	if err != nil {
		t.Fatalf("users: %v", err)
	}
	if out.(map[string]any)["count"] != float64(2) || len(out.(map[string]any)["users"].([]any)) != 1 {
		t.Fatalf("output = %#v", out)
	}
	if _, err := dailybotExecute(executor, "dailybot.get_user", map[string]any{"user_uuid": "u1"}, credentials); err != nil {
		t.Fatalf("get_user: %v", err)
	}
	if _, err := dailybotExecute(executor, "dailybot.list_teams", nil, credentials); err != nil {
		t.Fatalf("teams: %v", err)
	}
	if _, err := dailybotExecute(executor, "dailybot.get_team", map[string]any{"team_id": "t1"}, credentials); err != nil {
		t.Fatalf("get_team: %v", err)
	}
	out, err = dailybotExecute(executor, "dailybot.list_team_members", map[string]any{"team_id": "t1"}, credentials)
	if err != nil {
		t.Fatalf("members: %v", err)
	}
	if len(out.(map[string]any)["members"].([]any)) != 1 {
		t.Fatalf("output = %#v", out)
	}
	if apiKey != "secret" {
		t.Fatalf("apiKey = %q", apiKey)
	}
	if len(requests) != 7 {
		t.Fatalf("requests = %v", requests)
	}
}

func TestDailybotExecutorMessaging(t *testing.T) {
	t.Parallel()
	var requests []string
	var bodies []string
	executor := dailybotTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		bodies = append(bodies, string(raw))
		requests = append(requests, r.Method+" "+r.URL.Path)
		_, _ = io.WriteString(w, `{"id":"d1"}`)
	})
	credentials := `{"apiKey":"secret"}`

	out, err := dailybotExecute(executor, "dailybot.send_message", map[string]any{
		"target_type": "user", "target_uuid": "u1", "message": "hi", "platform": "slack",
	}, credentials)
	if err != nil {
		t.Fatalf("send_message: %v", err)
	}
	if bodies[0] != `{"message":"hi","platform":"slack","target_type":"user","target_uuid":"u1"}` {
		t.Fatalf("body = %s", bodies[0])
	}
	if out.(map[string]any)["delivery"].(map[string]any)["id"] != "d1" {
		t.Fatalf("output = %#v", out)
	}
	if _, err := dailybotExecute(executor, "dailybot.send_email", map[string]any{
		"user_uuid": "u1", "subject": "Hello", "body": "Body",
	}, credentials); err != nil {
		t.Fatalf("send_email: %v", err)
	}
	out, err = dailybotExecute(executor, "dailybot.open_conversation", map[string]any{
		"user_uuid": "u1", "initial_message": "Hey",
	}, credentials)
	if err != nil {
		t.Fatalf("open_conversation: %v", err)
	}
	if out.(map[string]any)["conversation"].(map[string]any)["id"] != "d1" {
		t.Fatalf("output = %#v", out)
	}
	want := "POST /v1/messaging/send-message/,POST /v1/messaging/send-email/,POST /v1/messaging/open-conversation/"
	if strings.Join(requests, ",") != want {
		t.Fatalf("requests = %q", strings.Join(requests, ","))
	}
}

func TestDailybotExecutorInputValidation(t *testing.T) {
	t.Parallel()
	executor := dailybotTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected upstream call")
	})
	credentials := `{"apiKey":"secret"}`
	for _, c := range []struct {
		action string
		input  map[string]any
	}{
		{"dailybot.get_user", map[string]any{}},
		{"dailybot.get_team", map[string]any{"team_id": ".."}},
		{"dailybot.list_team_members", map[string]any{}},
		{"dailybot.send_message", map[string]any{"target_type": "invalid", "target_uuid": "u1", "message": "hi"}},
		{"dailybot.send_email", map[string]any{"user_uuid": "u1"}},
		{"dailybot.open_conversation", map[string]any{}},
		{"dailybot.unknown", nil},
	} {
		_, err := dailybotExecute(executor, c.action, c.input, credentials)
		code := "invalid_input"
		if c.action == "dailybot.unknown" {
			code = "action_not_found"
		}
		providertest.AssertRuntimeCode(t, err, code)
	}
}

func TestDailybotExecutorCredentialValidation(t *testing.T) {
	t.Parallel()
	executor := dailybotTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected upstream call")
	})
	for _, credentials := range []string{"", "not-json", `{}`, `{"apiKey":" "}`} {
		_, err := dailybotExecute(executor, "dailybot.get_me", nil, credentials)
		providertest.RequireRuntimeStatus(t, err, "connection_credential_invalid", http.StatusUnprocessableEntity)
	}
}

func TestDailybotExecutorUpstreamErrorsAndRedaction(t *testing.T) {
	t.Parallel()
	for _, test := range []struct {
		status int
		body   string
		code   string
	}{
		{http.StatusTooManyRequests, `{"detail":"slow secret"}`, "rate_limited"},
		{http.StatusUnauthorized, `{"detail":"bad secret"}`, "provider_error"},
		{http.StatusBadRequest, `{"errors":["invalid secret"]}`, "provider_error"},
		{http.StatusInternalServerError, `{}`, "provider_error"},
		{http.StatusOK, `not json`, "provider_error"},
	} {
		executor := dailybotTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(test.status)
			_, _ = io.WriteString(w, test.body)
		})
		_, err := dailybotExecute(executor, "dailybot.get_me", nil, `{"apiKey":"secret"}`)
		providertest.AssertRuntimeCode(t, err, test.code)
		if strings.Contains(err.Error(), "secret") {
			t.Fatalf("secret leaked in error: %v", err)
		}
	}
}
