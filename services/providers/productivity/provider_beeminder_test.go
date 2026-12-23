package productivity

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const beeminderTestCredentials = `{"apiKey":"bee-token"}`

func beeminderTestExecutor(server *httptest.Server) *beeminderExecutor {
	return &beeminderExecutor{client: server.Client(), baseURL: server.URL}
}

func beeminderExecute(executor *beeminderExecutor, action string, input map[string]any, credentials string) (any, error) {
	return executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    action,
		Input:       input,
		Credentials: credentials,
	})
}

func TestBeeminderActions(t *testing.T) {
	t.Parallel()
	var method, path, token, formValue, formComment string
	response := `{}`
	server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		method, path, token = r.Method, r.URL.Path, r.URL.Query().Get("auth_token")
		_ = r.ParseForm()
		formValue, formComment = r.Form.Get("value"), r.Form.Get("comment")
		_, _ = io.WriteString(w, response)
	})
	executor := beeminderTestExecutor(server)

	response = `{"username":"alice","timezone":"Europe/Warsaw","updated_at":10,"goals":["read"],"deadbeat":false,"urgency_load":1.5}`
	out, err := beeminderExecute(executor, "beeminder.get_user", map[string]any{
		"associations": true, "diff_since": float64(10), "skinny": false, "datapoints_count": float64(2),
	}, beeminderTestCredentials)
	if err != nil {
		t.Fatalf("get user: %v", err)
	}
	if method != http.MethodGet || path != "/users/me.json" || token != "bee-token" {
		t.Fatalf("request = %s %s token=%s", method, path, token)
	}
	user := out.(map[string]any)["user"].(map[string]any)
	if user["username"] != "alice" || user["timezone"] != "Europe/Warsaw" || user["updated_at"] != float64(10) {
		t.Fatalf("user = %#v", user)
	}

	response = `[{"slug":"read","title":"Read","datapoints":[{"id":"1"}]}]`
	out, err = beeminderExecute(executor, "beeminder.list_goals", map[string]any{"username": "alice"}, beeminderTestCredentials)
	if err != nil {
		t.Fatalf("list goals: %v", err)
	}
	if path != "/users/alice/goals.json" {
		t.Fatalf("path = %s", path)
	}
	if goals := out.(map[string]any)["goals"].([]any); len(goals) != 1 || goals[0].(map[string]any)["slug"] != "read" {
		t.Fatalf("out = %#v", out)
	}

	response = `{"id":"dp-1","value":2.5,"daystamp":"20260101"}`
	out, err = beeminderExecute(executor, "beeminder.create_datapoint", map[string]any{
		"username": "alice", "goal_slug": "read", "value": 2.5, "comment": "done",
	}, beeminderTestCredentials)
	if err != nil {
		t.Fatalf("create datapoint: %v", err)
	}
	if method != http.MethodPost || path != "/users/alice/goals/read/datapoints.json" || formValue != "2.5" || formComment != "done" {
		t.Fatalf("request = %s %s value=%s comment=%s", method, path, formValue, formComment)
	}
	datapoint := out.(map[string]any)["datapoint"].(map[string]any)
	if datapoint["id"] != "dp-1" || datapoint["value"] != 2.5 {
		t.Fatalf("datapoint = %#v", datapoint)
	}

	response = `[{"id":"dp-1","value":1}]`
	if _, err := beeminderExecute(executor, "beeminder.list_datapoints", map[string]any{
		"username": "alice", "goal_slug": "read", "count": float64(5),
	}, beeminderTestCredentials); err != nil {
		t.Fatalf("list datapoints: %v", err)
	}
	if path != "/users/alice/goals/read/datapoints.json" {
		t.Fatalf("path = %s", path)
	}

	response = `{"id":"dp-1"}`
	if _, err := beeminderExecute(executor, "beeminder.delete_datapoint", map[string]any{
		"username": "alice", "goal_slug": "read", "datapoint_id": "dp-1",
	}, beeminderTestCredentials); err != nil {
		t.Fatalf("delete datapoint: %v", err)
	}
	if method != http.MethodDelete || path != "/users/alice/goals/read/datapoints/dp-1.json" {
		t.Fatalf("request = %s %s", method, path)
	}
}

func TestBeeminderIdentity(t *testing.T) {
	t.Parallel()
	server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, `{"username":"alice"}`)
	})
	executor := beeminderTestExecutor(server)
	identity, err := executor.QueryIdentity(context.Background(), beeminderTestCredentials)
	if err != nil || identity != "alice" {
		t.Fatalf("identity = %q err = %v", identity, err)
	}

	server = providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = io.WriteString(w, `{"error":"bad token"}`)
	})
	executor = beeminderTestExecutor(server)
	_, err = executor.QueryIdentity(context.Background(), beeminderTestCredentials)
	providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
}

func TestBeeminderInvalidInput(t *testing.T) {
	t.Parallel()
	executor := beeminderTestExecutor(providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected upstream call")
	}))
	for _, test := range []struct {
		action string
		input  map[string]any
	}{
		{"beeminder.list_goals", map[string]any{}},
		{"beeminder.get_goal", map[string]any{"username": "alice"}},
		{"beeminder.list_datapoints", map[string]any{"username": "alice"}},
		{"beeminder.create_datapoint", map[string]any{"username": "alice", "goal_slug": "read"}},
		{"beeminder.update_datapoint", map[string]any{"username": "alice", "goal_slug": "read", "datapoint_id": "dp-1"}},
		{"beeminder.delete_datapoint", map[string]any{"username": "alice", "goal_slug": "read"}},
	} {
		_, err := beeminderExecute(executor, test.action, test.input, beeminderTestCredentials)
		providertest.AssertRuntimeCode(t, err, "invalid_input")
	}

	_, err := beeminderExecute(executor, "beeminder.unknown", map[string]any{}, beeminderTestCredentials)
	providertest.AssertRuntimeCode(t, err, "action_not_found")
}

func TestBeeminderUpstreamErrors(t *testing.T) {
	t.Parallel()
	status := http.StatusOK
	response := `{"error":"nope"}`
	server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(status)
		_, _ = io.WriteString(w, response)
	})
	executor := beeminderTestExecutor(server)
	for _, test := range []struct {
		status int
		code   string
	}{
		{http.StatusUnauthorized, "provider_error"},
		{http.StatusBadRequest, "provider_error"},
		{http.StatusTooManyRequests, "rate_limited"},
		{http.StatusInternalServerError, "provider_error"},
	} {
		status = test.status
		_, err := beeminderExecute(executor, "beeminder.list_goals", map[string]any{"username": "alice"}, beeminderTestCredentials)
		providertest.AssertRuntimeCode(t, err, test.code)
	}

	status = http.StatusOK
	response = `not json`
	_, err := beeminderExecute(executor, "beeminder.list_goals", map[string]any{"username": "alice"}, beeminderTestCredentials)
	providertest.AssertRuntimeCode(t, err, "provider_error")

	response = `[]`
	_, err = beeminderExecute(executor, "beeminder.get_goal", map[string]any{"username": "alice", "goal_slug": "read"}, beeminderTestCredentials)
	providertest.AssertRuntimeCode(t, err, "provider_error")
}

func TestBeeminderCredentialErrors(t *testing.T) {
	t.Parallel()
	executor := beeminderTestExecutor(providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected upstream call")
	}))
	for _, credentials := range []string{"", "not-json", `{}`, `{"apiKey":" "}`} {
		_, err := beeminderExecute(executor, "beeminder.list_goals", map[string]any{"username": "alice"}, credentials)
		providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
	}
}
