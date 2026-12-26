package devtools

import (
	"context"
	"io"
	"net/http"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const bugsnagTestCredentials = `{"apiKey":"test-key"}`

func newBugsnagTestExecutor(t *testing.T, handler http.HandlerFunc) *bugsnagExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewBugsnagExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	return executor
}

func TestBugsnagActions(t *testing.T) {
	t.Parallel()

	executor := newBugsnagTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "token test-key" {
			t.Errorf("authorization = %q", r.Header.Get("Authorization"))
		}
		w.Header().Set("Link", `<https://api.bugsnag.com/next>; rel="next"`)
		w.Header().Set("X-Total-Count", "2")
		switch r.URL.Path {
		case "/user/organizations":
			if r.URL.Query().Get("admin") != "true" || r.URL.Query().Get("per_page") != "5" {
				t.Errorf("query = %v", r.URL.Query())
			}
			_, _ = io.WriteString(w, `[{"id":"o1","name":"Org","slug":"org"}]`)
		case "/organizations/o1":
			_, _ = io.WriteString(w, `{"id":"o1","name":"Org"}`)
		case "/organizations/o1/projects":
			if r.URL.Query().Get("q") != "web" || r.URL.Query().Get("sort") != "name" || r.URL.Query().Get("direction") != "asc" || r.URL.Query().Get("per_page") != "3" {
				t.Errorf("query = %v", r.URL.Query())
			}
			_, _ = io.WriteString(w, `[{"id":"p1","name":"Web"}]`)
		case "/projects/p1/errors":
			if r.URL.Query().Get("base") != "2026-01-01T00:00:00Z" || r.URL.Query().Get("sort") != "users" {
				t.Errorf("query = %v", r.URL.Query())
			}
			_, _ = io.WriteString(w, `[{"id":"e1","error_class":"Boom"}]`)
		case "/projects/p1/errors/e1/events":
			if r.URL.Query().Get("direction") != "desc" {
				t.Errorf("query = %v", r.URL.Query())
			}
			_, _ = io.WriteString(w, `[{"id":"ev1","severity":"error"}]`)
		case "/errors/e1/latest_event":
			_, _ = io.WriteString(w, `{"id":"ev2","severity":"warning"}`)
		case "/projects/p1/releases":
			if r.URL.Query().Get("release_stage") != "production" || r.URL.Query().Get("offset") != "2" || r.URL.Query().Get("per_page") != "4" {
				t.Errorf("query = %v", r.URL.Query())
			}
			_, _ = io.WriteString(w, `[{"id":"r1","version":"1.0"}]`)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	})

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "bugsnag.list_organizations", Input: map[string]any{"admin": true, "perPage": float64(5)}, Credentials: bugsnagTestCredentials})
	if err != nil {
		t.Fatalf("list_organizations: %v", err)
	}
	pagination := out.(map[string]any)["pagination"].(map[string]any)
	if pagination["nextUrl"] != "https://api.bugsnag.com/next" || pagination["totalCount"] != 2 {
		t.Fatalf("pagination = %#v", pagination)
	}

	if _, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "bugsnag.get_organization", Input: map[string]any{"organizationId": "o1"}, Credentials: bugsnagTestCredentials}); err != nil {
		t.Fatalf("get_organization: %v", err)
	}
	if _, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "bugsnag.list_organization_projects", Input: map[string]any{"organizationId": "o1", "query": "web", "sort": "name", "direction": "asc", "perPage": float64(3)}, Credentials: bugsnagTestCredentials}); err != nil {
		t.Fatalf("list_organization_projects: %v", err)
	}
	if _, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "bugsnag.list_project_errors", Input: map[string]any{"projectId": "p1", "base": "2026-01-01T00:00:00Z", "sort": "users"}, Credentials: bugsnagTestCredentials}); err != nil {
		t.Fatalf("list_project_errors: %v", err)
	}
	if _, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "bugsnag.list_error_events", Input: map[string]any{"projectId": "p1", "errorId": "e1", "direction": "desc"}, Credentials: bugsnagTestCredentials}); err != nil {
		t.Fatalf("list_error_events: %v", err)
	}
	out, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "bugsnag.get_latest_error_event", Input: map[string]any{"errorId": "e1"}, Credentials: bugsnagTestCredentials})
	if err != nil {
		t.Fatalf("get_latest_error_event: %v", err)
	}
	if out.(map[string]any)["event"].(map[string]any)["id"] != "ev2" {
		t.Fatalf("event = %#v", out)
	}
	if _, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "bugsnag.list_project_releases", Input: map[string]any{"projectId": "p1", "releaseStage": "production", "offset": float64(2), "perPage": float64(4)}, Credentials: bugsnagTestCredentials}); err != nil {
		t.Fatalf("list_project_releases: %v", err)
	}
}

func TestBugsnagErrors(t *testing.T) {
	t.Parallel()

	var status int
	var body string
	executor := newBugsnagTestExecutor(t, func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(status)
		_, _ = io.WriteString(w, body)
	})

	status, body = http.StatusTooManyRequests, `{"message":"slow down"}`
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "bugsnag.list_organizations", Credentials: bugsnagTestCredentials})
	providertest.AssertRuntimeCode(t, err, "rate_limited")

	status, body = http.StatusUnauthorized, `{"message":"bad key"}`
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "bugsnag.list_organizations", Credentials: bugsnagTestCredentials})
	providertest.AssertRuntimeCode(t, err, "provider_error")

	status, body = http.StatusBadRequest, `{"message":"bad request"}`
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "bugsnag.list_organizations", Credentials: bugsnagTestCredentials})
	providertest.AssertRuntimeCode(t, err, "provider_error")

	status, body = http.StatusNotFound, `{"message":"missing"}`
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "bugsnag.get_organization", Input: map[string]any{"organizationId": "o1"}, Credentials: bugsnagTestCredentials})
	providertest.AssertRuntimeCode(t, err, "provider_error")

	status, body = http.StatusOK, `{"not":"an array"}`
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "bugsnag.list_organizations", Credentials: bugsnagTestCredentials})
	providertest.AssertRuntimeCode(t, err, "provider_error")

	status, body = http.StatusOK, `not json`
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "bugsnag.get_organization", Input: map[string]any{"organizationId": "o1"}, Credentials: bugsnagTestCredentials})
	providertest.AssertRuntimeCode(t, err, "provider_error")

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "bugsnag.get_organization", Credentials: bugsnagTestCredentials})
	providertest.AssertRuntimeCode(t, err, "invalid_input")

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "bugsnag.list_organizations"})
	providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "bugsnag.unknown", Credentials: bugsnagTestCredentials})
	providertest.AssertRuntimeCode(t, err, "action_not_found")
}
