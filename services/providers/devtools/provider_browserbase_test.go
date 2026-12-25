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

const browserbaseTestCredentials = `{"apiKey":"test-key","projectId":"p1"}`

const browserbaseTestProject = `{"id":"p1","createdAt":"2026-01-01T00:00:00Z","updatedAt":"2026-01-02T00:00:00Z","name":"Proj","ownerId":"o1","defaultTimeout":3600,"concurrency":3}`

const browserbaseTestSession = `{"id":"s1","createdAt":"2026-01-01T00:00:00Z","updatedAt":"2026-01-02T00:00:00Z","projectId":"p1","startedAt":"2026-01-01T00:00:01Z","expiresAt":"2026-01-01T01:00:00Z","status":"RUNNING","proxyBytes":5,"keepAlive":true,"region":"us-west-2","contextId":"c1"}`

func newBrowserbaseTestExecutor(t *testing.T, handler http.HandlerFunc) *browserbaseExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewBrowserbaseExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	return executor
}

func browserbaseTestHandler(t *testing.T) http.HandlerFunc {
	t.Helper()

	return func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-BB-API-Key") != "test-key" {
			t.Errorf("api key = %q", r.Header.Get("X-BB-API-Key"))
		}
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/v1/projects":
			_, _ = io.WriteString(w, `[`+browserbaseTestProject+`]`)
		case r.Method == http.MethodGet && r.URL.Path == "/v1/projects/p1":
			_, _ = io.WriteString(w, browserbaseTestProject)
		case r.Method == http.MethodGet && r.URL.Path == "/v1/projects/p1/usage":
			_, _ = io.WriteString(w, `{"browserMinutes":10,"proxyBytes":20}`)
		case r.Method == http.MethodPost && r.URL.Path == "/v1/contexts":
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			if body["projectId"] != "p1" {
				t.Errorf("body = %#v", body)
			}
			_, _ = io.WriteString(w, `{"id":"c1","uploadUrl":"https://upload.example","publicKey":"pk","cipherAlgorithm":"AES","initializationVectorSize":16}`)
		case r.Method == http.MethodGet && r.URL.Path == "/v1/contexts/c1":
			_, _ = io.WriteString(w, `{"id":"c1","createdAt":"2026-01-01T00:00:00Z","updatedAt":"2026-01-02T00:00:00Z","projectId":"p1"}`)
		case r.Method == http.MethodPut && r.URL.Path == "/v1/contexts/c1":
			_, _ = io.WriteString(w, `{"id":"c1","uploadUrl":"https://upload.example","publicKey":"pk","cipherAlgorithm":"AES","initializationVectorSize":16}`)
		case r.Method == http.MethodDelete && r.URL.Path == "/v1/contexts/c1":
			w.WriteHeader(http.StatusNoContent)
		case r.Method == http.MethodPost && r.URL.Path == "/v1/sessions":
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			if body["projectId"] != "p1" {
				t.Errorf("body = %#v", body)
			}
			settings, _ := body["browserSettings"].(map[string]any)
			if settings["context"].(map[string]any)["id"] != "c1" || settings["context"].(map[string]any)["persist"] != true {
				t.Errorf("browserSettings = %#v", settings)
			}
			_, _ = io.WriteString(w, browserbaseTestSession)
		case r.Method == http.MethodGet && r.URL.Path == "/v1/sessions":
			if r.URL.Query().Get("status") != "RUNNING" || r.URL.Query().Get("q") != "name:demo" {
				t.Errorf("query = %v", r.URL.Query())
			}
			_, _ = io.WriteString(w, `[`+browserbaseTestSession+`]`)
		case r.Method == http.MethodGet && r.URL.Path == "/v1/sessions/s1":
			_, _ = io.WriteString(w, browserbaseTestSession)
		case r.Method == http.MethodPost && r.URL.Path == "/v1/sessions/s1":
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			if body["status"] != "REQUEST_RELEASE" || body["projectId"] != "p1" {
				t.Errorf("body = %#v", body)
			}
			_, _ = io.WriteString(w, browserbaseTestSession)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}
}

func TestBrowserbaseActions(t *testing.T) {
	t.Parallel()

	executor := newBrowserbaseTestExecutor(t, browserbaseTestHandler(t))

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "browserbase.list_projects", Credentials: browserbaseTestCredentials})
	if err != nil {
		t.Fatalf("list_projects: %v", err)
	}
	if projects := out.(map[string]any)["projects"].([]map[string]any); len(projects) != 1 || projects[0]["concurrency"] != int64(3) {
		t.Fatalf("projects = %#v", projects)
	}

	out, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "browserbase.get_project", Input: map[string]any{"id": "p1"}, Credentials: browserbaseTestCredentials})
	if err != nil {
		t.Fatalf("get_project: %v", err)
	}
	if out.(map[string]any)["project"].(map[string]any)["name"] != "Proj" {
		t.Fatalf("project = %#v", out)
	}

	out, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "browserbase.get_project_usage", Credentials: browserbaseTestCredentials})
	if err != nil {
		t.Fatalf("get_project_usage: %v", err)
	}
	if out.(map[string]any)["browserMinutes"] != int64(10) {
		t.Fatalf("usage = %#v", out)
	}

	out, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "browserbase.create_context", Credentials: browserbaseTestCredentials})
	if err != nil {
		t.Fatalf("create_context: %v", err)
	}
	if out.(map[string]any)["initializationVectorSize"] != int64(16) {
		t.Fatalf("upload = %#v", out)
	}

	out, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "browserbase.get_context", Input: map[string]any{"id": "c1"}, Credentials: browserbaseTestCredentials})
	if err != nil {
		t.Fatalf("get_context: %v", err)
	}
	if out.(map[string]any)["context"].(map[string]any)["projectId"] != "p1" {
		t.Fatalf("context = %#v", out)
	}

	if _, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "browserbase.refresh_context_upload_credentials", Input: map[string]any{"id": "c1"}, Credentials: browserbaseTestCredentials}); err != nil {
		t.Fatalf("refresh: %v", err)
	}

	out, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "browserbase.delete_context", Input: map[string]any{"id": "c1"}, Credentials: browserbaseTestCredentials})
	if err != nil {
		t.Fatalf("delete_context: %v", err)
	}
	if out.(map[string]any)["success"] != true {
		t.Fatalf("delete = %#v", out)
	}

	out, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "browserbase.create_session",
		Input:       map[string]any{"contextId": "c1", "persist": true, "timeout": float64(120)},
		Credentials: browserbaseTestCredentials,
	})
	if err != nil {
		t.Fatalf("create_session: %v", err)
	}
	if out.(map[string]any)["session"].(map[string]any)["id"] != "s1" {
		t.Fatalf("session = %#v", out)
	}

	out, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "browserbase.list_sessions", Input: map[string]any{"status": "RUNNING", "q": "name:demo"}, Credentials: browserbaseTestCredentials})
	if err != nil {
		t.Fatalf("list_sessions: %v", err)
	}
	if len(out.(map[string]any)["sessions"].([]map[string]any)) != 1 {
		t.Fatalf("sessions = %#v", out)
	}

	if _, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "browserbase.get_session", Input: map[string]any{"id": "s1"}, Credentials: browserbaseTestCredentials}); err != nil {
		t.Fatalf("get_session: %v", err)
	}

	if _, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "browserbase.request_session_release", Input: map[string]any{"id": "s1"}, Credentials: browserbaseTestCredentials}); err != nil {
		t.Fatalf("request_session_release: %v", err)
	}
}

func TestBrowserbaseErrors(t *testing.T) {
	t.Parallel()

	var status int
	var body string
	executor := newBrowserbaseTestExecutor(t, func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(status)
		_, _ = io.WriteString(w, body)
	})

	status, body = http.StatusTooManyRequests, `{"message":"slow down"}`
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "browserbase.list_projects", Credentials: browserbaseTestCredentials})
	providertest.AssertRuntimeCode(t, err, "rate_limited")

	status, body = http.StatusUnauthorized, `{"message":"bad key"}`
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "browserbase.list_projects", Credentials: browserbaseTestCredentials})
	providertest.AssertRuntimeCode(t, err, "provider_error")

	status, body = http.StatusNotFound, `{"message":"missing"}`
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "browserbase.get_session", Input: map[string]any{"id": "s1"}, Credentials: browserbaseTestCredentials})
	providertest.AssertRuntimeCode(t, err, "provider_error")

	status, body = http.StatusInternalServerError, `{"message":"boom"}`
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "browserbase.list_projects", Credentials: browserbaseTestCredentials})
	providertest.AssertRuntimeCode(t, err, "provider_error")

	status, body = http.StatusOK, `{"id":"p1"}`
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "browserbase.get_project", Input: map[string]any{"id": "p1"}, Credentials: browserbaseTestCredentials})
	providertest.AssertRuntimeCode(t, err, "provider_error")

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "browserbase.get_project", Credentials: browserbaseTestCredentials})
	providertest.AssertRuntimeCode(t, err, "invalid_input")

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "browserbase.create_session", Input: map[string]any{"persist": true}, Credentials: browserbaseTestCredentials})
	providertest.AssertRuntimeCode(t, err, "invalid_input")

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "browserbase.create_session", Credentials: `{"apiKey":"test-key"}`})
	providertest.AssertRuntimeCode(t, err, "invalid_input")

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "browserbase.list_projects"})
	providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "browserbase.unknown", Credentials: browserbaseTestCredentials})
	providertest.AssertRuntimeCode(t, err, "action_not_found")
}
