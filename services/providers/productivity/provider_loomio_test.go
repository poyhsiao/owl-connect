package productivity

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/url"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

func loomioTestExecutor(t *testing.T, handler http.HandlerFunc) *loomioExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewLoomioExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	return executor
}

func loomioExecute(executor *loomioExecutor, action string, input map[string]any, credentials string) (any, error) {
	return executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    action,
		Input:       input,
		Credentials: credentials,
	})
}

func TestLoomioExecutorListPolls(t *testing.T) {
	t.Parallel()
	var lastQuery url.Values
	executor := loomioTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/polls" {
			t.Errorf("path = %s", r.URL.Path)
		}
		lastQuery = r.URL.Query()
		_, _ = io.WriteString(w, `{"polls":[{"id":1,"title":"T","poll_type":"proposal","group_id":5,"current_outcome":{"id":9}},{"id":2}],"meta":{"total":10}}`)
	})

	out, err := loomioExecute(executor, "loomio.list_polls", map[string]any{"groupId": 5, "status": "active", "limit": 2, "offset": 0}, `{"apiKey":"secret"}`)
	if err != nil {
		t.Fatalf("execute: %v", err)
	}
	if lastQuery.Get("api_key") != "secret" || lastQuery.Get("group_id") != "5" || lastQuery.Get("status") != "active" || lastQuery.Get("limit") != "2" || lastQuery.Get("offset") != "0" {
		t.Fatalf("query = %v", lastQuery)
	}
	result, ok := out.(map[string]any)
	if !ok {
		t.Fatalf("output = %#v", out)
	}
	if result["total"] != 10 {
		t.Fatalf("total = %#v", result["total"])
	}
	polls, _ := result["polls"].([]any)
	first, _ := polls[0].(map[string]any)
	if first["id"] != 1 || first["pollType"] != "proposal" || first["groupId"] != 5 {
		t.Fatalf("first = %#v", first)
	}
	outcome, _ := first["currentOutcome"].(map[string]any)
	if outcome["id"] != float64(9) {
		t.Fatalf("currentOutcome = %#v", first["currentOutcome"])
	}
}

func TestLoomioExecutorListPollsMetaFallback(t *testing.T) {
	t.Parallel()
	executor := loomioTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, `{"polls":[{"id":1},{"id":2}]}`)
	})

	out, err := loomioExecute(executor, "loomio.list_polls", map[string]any{"groupId": 5}, `{"apiKey":"secret"}`)
	if err != nil {
		t.Fatalf("execute: %v", err)
	}
	result, _ := out.(map[string]any)
	if result["total"] != 2 || result["rawMeta"] != nil {
		t.Fatalf("result = %#v", result)
	}
}

func TestLoomioExecutorGetPoll(t *testing.T) {
	t.Parallel()
	executor := loomioTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/polls/abc key" {
			t.Errorf("path = %s", r.URL.Path)
		}
		_, _ = io.WriteString(w, `{"id":3,"key":"abc","status":"closed","details":"info","options":[{"id":7,"name":"Yes","priority":1}]}`)
	})

	out, err := loomioExecute(executor, "loomio.get_poll", map[string]any{"pollIdOrKey": "abc key"}, `{"apiKey":"secret"}`)
	if err != nil {
		t.Fatalf("execute: %v", err)
	}
	result, _ := out.(map[string]any)
	poll, ok := result["poll"].(map[string]any)
	if !ok {
		t.Fatalf("poll = %#v", result["poll"])
	}
	if poll["id"] != 3 || poll["status"] != "closed" || poll["details"] != "info" {
		t.Fatalf("poll = %#v", poll)
	}
	options, _ := poll["options"].([]any)
	option, _ := options[0].(map[string]any)
	if option["id"] != 7 || option["name"] != "Yes" || option["priority"] != 1 {
		t.Fatalf("option = %#v", option)
	}
}

func TestLoomioExecutorInputValidation(t *testing.T) {
	t.Parallel()
	executor := loomioTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected upstream call")
	})

	for _, input := range []map[string]any{
		{},
		{"groupId": 0},
		{"groupId": -1},
		{"groupId": 1.5},
		{"groupId": 1, "limit": 0},
		{"groupId": 1, "offset": -1},
	} {
		_, err := loomioExecute(executor, "loomio.list_polls", input, `{"apiKey":"secret"}`)
		providertest.AssertRuntimeCode(t, err, "invalid_input")
	}
	for _, input := range []map[string]any{{}, {"pollIdOrKey": ""}, {"pollIdOrKey": 42}} {
		_, err := loomioExecute(executor, "loomio.get_poll", input, `{"apiKey":"secret"}`)
		providertest.AssertRuntimeCode(t, err, "invalid_input")
	}

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "loomio.unknown"})
	providertest.AssertRuntimeCode(t, err, "action_not_found")
}

func TestLoomioExecutorUpstreamErrors(t *testing.T) {
	t.Parallel()
	tests := []struct {
		status int
		body   string
		code   string
	}{
		{http.StatusTooManyRequests, `{"message":"slow down"}`, "rate_limited"},
		{http.StatusUnauthorized, `{"error":["bad key"]}`, "provider_error"},
		{http.StatusForbidden, `plain`, "provider_error"},
		{http.StatusBadRequest, `{"message":"bad"}`, "provider_error"},
		{http.StatusNotFound, `{}`, "provider_error"},
		{http.StatusInternalServerError, ``, "provider_error"},
	}
	for _, test := range tests {
		executor := loomioTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(test.status)
			_, _ = io.WriteString(w, test.body)
		})

		_, err := loomioExecute(executor, "loomio.list_polls", map[string]any{"groupId": 1}, `{"apiKey":"secret"}`)
		providertest.AssertRuntimeCode(t, err, test.code)
	}
}

func TestLoomioExecutorInvalidResponses(t *testing.T) {
	t.Parallel()
	for name, body := range map[string]string{
		"non-json list":   `not json`,
		"polls object":    `{"polls":{}}`,
		"poll not map":    `{"polls":["x"]}`,
		"poll missing id": `{"polls":[{"title":"x"}]}`,
		"detail not map":  `[]`,
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			executor := loomioTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				_, _ = io.WriteString(w, body)
			})

			action := "loomio.list_polls"
			input := map[string]any{"groupId": 1}
			if name == "detail not map" {
				action = "loomio.get_poll"
				input = map[string]any{"pollIdOrKey": "abc"}
			}
			_, err := loomioExecute(executor, action, input, `{"apiKey":"secret"}`)
			providertest.AssertRuntimeCode(t, err, "provider_error")
		})
	}
}

func TestLoomioExecutorCredentialValidation(t *testing.T) {
	t.Parallel()
	executor := loomioTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected upstream call")
	})

	for _, credentials := range []string{"", "not-json", `{}`, `{"apiKey":"  "}`} {
		_, err := loomioExecute(executor, "loomio.list_polls", map[string]any{"groupId": 1}, credentials)
		var runtimeError *contract.RuntimeError
		if !errors.As(err, &runtimeError) || runtimeError.Code != "connection_credential_invalid" || runtimeError.Status != http.StatusUnprocessableEntity {
			t.Fatalf("credentials %q: error = %v, want connection_credential_invalid/422", credentials, err)
		}
	}
}
