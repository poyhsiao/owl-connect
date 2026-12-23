package devtools

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const browserstackTestCredentials = `{"apiKey":"key","username":"user"}`

func newBrowserstackTestExecutor(t *testing.T, handler http.HandlerFunc) *browserstackExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewBrowserstackExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	return executor
}

func TestBrowserstackActions(t *testing.T) {
	t.Parallel()

	expectedAuth := "Basic " + base64.StdEncoding.EncodeToString([]byte("user:key"))
	executor := newBrowserstackTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != expectedAuth {
			t.Errorf("authorization = %q", r.Header.Get("Authorization"))
		}
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/automate/builds.json":
			if r.URL.Query().Get("limit") != "5" || r.URL.Query().Get("status") != "done" || r.URL.Query().Get("projectId") != "3" {
				t.Errorf("query = %v", r.URL.Query())
			}
			_, _ = io.WriteString(w, `[{"automation_build":{"hashed_id":"b1","name":"Build","status":"done"}}]`)
		case r.Method == http.MethodGet && r.URL.Path == "/automate/builds/b1/sessions.json":
			if r.URL.Query().Get("offset") != "2" {
				t.Errorf("query = %v", r.URL.Query())
			}
			_, _ = io.WriteString(w, `[{"automation_session":{"hashed_id":"s1","status":"passed"}}]`)
		case r.Method == http.MethodGet && r.URL.Path == "/automate/sessions/s1.json":
			_, _ = io.WriteString(w, `{"automation_session":{"hashed_id":"s1","status":"passed"}}`)
		case r.Method == http.MethodPut && r.URL.Path == "/automate/sessions/s1.json":
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			if body["status"] != "failed" || body["reason"] != "flaky" {
				t.Errorf("body = %#v", body)
			}
			_, _ = io.WriteString(w, `{"automation_session":{"hashed_id":"s1","status":"failed"}}`)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	})

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "browserstack.list_builds", Input: map[string]any{"limit": float64(5), "status": "done", "project_id": float64(3)}, Credentials: browserstackTestCredentials})
	if err != nil {
		t.Fatalf("list_builds: %v", err)
	}
	if builds := out.(map[string]any)["builds"].([]map[string]any); len(builds) != 1 || builds[0]["hashed_id"] != "b1" {
		t.Fatalf("builds = %#v", builds)
	}

	out, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "browserstack.list_build_sessions", Input: map[string]any{"build_id": "b1", "offset": float64(2)}, Credentials: browserstackTestCredentials})
	if err != nil {
		t.Fatalf("list_build_sessions: %v", err)
	}
	if sessions := out.(map[string]any)["sessions"].([]map[string]any); len(sessions) != 1 {
		t.Fatalf("sessions = %#v", sessions)
	}

	out, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "browserstack.get_session", Input: map[string]any{"session_id": "s1"}, Credentials: browserstackTestCredentials})
	if err != nil {
		t.Fatalf("get_session: %v", err)
	}
	if out.(map[string]any)["session"].(map[string]any)["status"] != "passed" {
		t.Fatalf("session = %#v", out)
	}

	out, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "browserstack.update_session_status", Input: map[string]any{"session_id": "s1", "status": "failed", "reason": "flaky"}, Credentials: browserstackTestCredentials})
	if err != nil {
		t.Fatalf("update_session_status: %v", err)
	}
	if out.(map[string]any)["session"].(map[string]any)["status"] != "failed" {
		t.Fatalf("session = %#v", out)
	}
}

func TestBrowserstackErrors(t *testing.T) {
	t.Parallel()

	var status int
	var body string
	executor := newBrowserstackTestExecutor(t, func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(status)
		_, _ = io.WriteString(w, body)
	})

	status, body = http.StatusUnauthorized, `{"message":"bad key"}`
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "browserstack.list_builds", Credentials: browserstackTestCredentials})
	providertest.AssertRuntimeCode(t, err, "provider_error")

	status, body = http.StatusInternalServerError, `{"message":"boom"}`
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "browserstack.list_builds", Credentials: browserstackTestCredentials})
	providertest.AssertRuntimeCode(t, err, "provider_error")

	status, body = http.StatusTooManyRequests, `{"message":"slow down"}`
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "browserstack.list_builds", Credentials: browserstackTestCredentials})
	providertest.AssertRuntimeCode(t, err, "rate_limited")

	status, body = http.StatusOK, `{"unexpected":true}`
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "browserstack.get_session", Input: map[string]any{"session_id": "s1"}, Credentials: browserstackTestCredentials})
	providertest.AssertRuntimeCode(t, err, "provider_error")

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "browserstack.list_build_sessions", Credentials: browserstackTestCredentials})
	providertest.AssertRuntimeCode(t, err, "invalid_input")

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "browserstack.list_builds", Credentials: `{"apiKey":"key"}`})
	providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "browserstack.list_builds"})
	providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "browserstack.unknown", Credentials: browserstackTestCredentials})
	providertest.AssertRuntimeCode(t, err, "action_not_found")
}
