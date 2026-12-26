package devtools

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const bugbugTestCredentials = `{"apiKey":"test-key"}`

func newBugbugTestExecutor(t *testing.T, handler http.HandlerFunc) *bugbugExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewBugbugExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	return executor
}

func TestBugbugActions(t *testing.T) {
	t.Parallel()

	executor := newBugbugTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Token test-key" {
			t.Errorf("authorization = %q", r.Header.Get("Authorization"))
		}
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/api/v2/tests/":
			if r.URL.Query().Get("page") != "1" || r.URL.Query().Get("query") != "login" {
				t.Errorf("query = %v", r.URL.Query())
			}
			_, _ = io.WriteString(w, `{"count":1,"next":null,"previous":null,"results":[{"id":"t1","name":"Login"}]}`)
		case r.Method == http.MethodGet && r.URL.Path == "/api/v2/tests/t1/":
			_, _ = io.WriteString(w, `{"id":"t1","name":"Login"}`)
		case r.Method == http.MethodGet && r.URL.Path == "/api/v2/suites/":
			_, _ = io.WriteString(w, `{"count":0,"next":null,"previous":null,"results":[]}`)
		case r.Method == http.MethodGet && r.URL.Path == "/api/v2/suites/s1/":
			_, _ = io.WriteString(w, `{"id":"s1","tests":[]}`)
		case r.Method == http.MethodGet && r.URL.Path == "/api/v2/profiles/":
			_, _ = io.WriteString(w, `{"count":0,"next":null,"previous":null,"results":[]}`)
		case r.Method == http.MethodGet && r.URL.Path == "/api/v2/testruns/":
			if r.URL.Query().Get("status") != "passed" {
				t.Errorf("query = %v", r.URL.Query())
			}
			_, _ = io.WriteString(w, `{"count":0,"next":null,"previous":null,"results":[]}`)
		case r.Method == http.MethodPost && r.URL.Path == "/api/v2/testruns/":
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			if body["testId"] != "t1" {
				t.Errorf("body = %#v", body)
			}
			if value, present := body["runProfileId"]; !present || value != nil {
				t.Errorf("runProfileId = %#v", body)
			}
			if variables, ok := body["variables"].([]any); !ok || len(variables) != 1 {
				t.Errorf("variables = %#v", body["variables"])
			}
			_, _ = io.WriteString(w, `{"id":"run1","status":"queued","webappUrl":"https://app.bugbug.io/run1"}`)
		case r.Method == http.MethodGet && r.URL.Path == "/api/v2/testruns/run1/status/":
			_, _ = io.WriteString(w, `{"id":"run1","status":"passed"}`)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	})

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "bugbug.list_tests", Input: map[string]any{"page": float64(1), "query": "login"}, Credentials: bugbugTestCredentials})
	if err != nil {
		t.Fatalf("list_tests: %v", err)
	}
	if out.(map[string]any)["count"] != float64(1) {
		t.Fatalf("list_tests = %#v", out)
	}
	if _, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "bugbug.get_test", Input: map[string]any{"id": "t1"}, Credentials: bugbugTestCredentials}); err != nil {
		t.Fatalf("get_test: %v", err)
	}
	if _, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "bugbug.list_suites", Credentials: bugbugTestCredentials}); err != nil {
		t.Fatalf("list_suites: %v", err)
	}
	if _, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "bugbug.get_suite", Input: map[string]any{"id": "s1"}, Credentials: bugbugTestCredentials}); err != nil {
		t.Fatalf("get_suite: %v", err)
	}
	if _, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "bugbug.list_profiles", Credentials: bugbugTestCredentials}); err != nil {
		t.Fatalf("list_profiles: %v", err)
	}
	if _, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "bugbug.list_test_runs", Input: map[string]any{"status": "passed"}, Credentials: bugbugTestCredentials}); err != nil {
		t.Fatalf("list_test_runs: %v", err)
	}
	out, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "bugbug.run_test",
		Input:       map[string]any{"testId": "t1", "runProfileId": nil, "variables": []any{map[string]any{"key": "a", "value": "b"}}},
		Credentials: bugbugTestCredentials,
	})
	if err != nil {
		t.Fatalf("run_test: %v", err)
	}
	if out.(map[string]any)["status"] != "queued" {
		t.Fatalf("run_test = %#v", out)
	}
	if _, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "bugbug.get_test_run_status", Input: map[string]any{"id": "run1"}, Credentials: bugbugTestCredentials}); err != nil {
		t.Fatalf("get_test_run_status: %v", err)
	}
}

func TestBugbugErrors(t *testing.T) {
	t.Parallel()

	var status int
	var body string
	executor := newBugbugTestExecutor(t, func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(status)
		_, _ = io.WriteString(w, body)
	})

	status, body = http.StatusTooManyRequests, `{"detail":"slow down"}`
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "bugbug.list_tests", Credentials: bugbugTestCredentials})
	providertest.AssertRuntimeCode(t, err, "rate_limited")

	status, body = http.StatusUnauthorized, `{"detail":"bad key"}`
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "bugbug.list_tests", Credentials: bugbugTestCredentials})
	providertest.AssertRuntimeCode(t, err, "provider_error")

	status, body = http.StatusInternalServerError, `{"detail":"boom"}`
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "bugbug.list_tests", Credentials: bugbugTestCredentials})
	providertest.AssertRuntimeCode(t, err, "provider_error")

	status, body = http.StatusNotFound, `{"detail":"missing"}`
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "bugbug.get_test", Input: map[string]any{"id": "t1"}, Credentials: bugbugTestCredentials})
	providertest.AssertRuntimeCode(t, err, "provider_error")

	status, body = http.StatusOK, `[]`
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "bugbug.list_tests", Credentials: bugbugTestCredentials})
	providertest.AssertRuntimeCode(t, err, "provider_error")

	status, body = http.StatusOK, `not json`
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "bugbug.list_tests", Credentials: bugbugTestCredentials})
	providertest.AssertRuntimeCode(t, err, "provider_error")

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "bugbug.get_test", Credentials: bugbugTestCredentials})
	providertest.AssertRuntimeCode(t, err, "invalid_input")

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "bugbug.run_test", Credentials: bugbugTestCredentials})
	providertest.AssertRuntimeCode(t, err, "invalid_input")

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "bugbug.list_tests"})
	providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "bugbug.unknown", Credentials: bugbugTestCredentials})
	providertest.AssertRuntimeCode(t, err, "action_not_found")
}
