package productivity

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const nozbeTeamsTestCredentials = `{"apiKey":"nozbe-secret"}`

func newNozbeTeamsTestExecutor(t *testing.T, handler http.HandlerFunc) *nozbeTeamsExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewNozbeTeamsExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestNozbeTeamsActions(t *testing.T) {
	t.Parallel()

	cases := []struct {
		action string
		input  map[string]any
		method string
		path   string
		query  string
		body   any
	}{
		{"nozbe_teams.list_teams", map[string]any{"limit": 5, "offset": 1}, http.MethodGet, "/teams", "limit=5&offset=1", nil},
		{"nozbe_teams.list_projects", map[string]any{"team_id": "T1"}, http.MethodGet, "/projects", "team_id=T1", nil},
		{"nozbe_teams.get_project", map[string]any{"id": "P1"}, http.MethodGet, "/projects/P1", "", nil},
		{"nozbe_teams.create_project", map[string]any{"name": "Launch", "team_id": "T1", "is_open": true}, http.MethodPost, "/projects", "", map[string]any{"name": "Launch", "team_id": "T1", "is_open": true}},
		{"nozbe_teams.update_project", map[string]any{"id": "P1", "name": "Launch 2"}, http.MethodPut, "/projects/P1", "", map[string]any{"name": "Launch 2"}},
		{"nozbe_teams.delete_project", map[string]any{"id": "P1"}, http.MethodDelete, "/projects/P1", "", nil},
		{"nozbe_teams.list_tasks", map[string]any{"project_id": "P1"}, http.MethodGet, "/tasks", "project_id=P1", nil},
		{"nozbe_teams.get_task", map[string]any{"id": "K1"}, http.MethodGet, "/tasks/K1", "", nil},
		{"nozbe_teams.create_task", map[string]any{"name": "Ship"}, http.MethodPost, "/tasks", "", map[string]any{"name": "Ship"}},
		{"nozbe_teams.update_task", map[string]any{"id": "K1", "name": "Ship v2"}, http.MethodPut, "/tasks/K1", "", map[string]any{"name": "Ship v2"}},
		{"nozbe_teams.delete_task", map[string]any{"id": "K1"}, http.MethodDelete, "/tasks/K1", "", nil},
		{"nozbe_teams.list_comments", map[string]any{"task_id": "K1"}, http.MethodGet, "/comments", "task_id=K1", nil},
		{"nozbe_teams.get_comment", map[string]any{"id": "C1"}, http.MethodGet, "/comments/C1", "", nil},
		{"nozbe_teams.create_comment", map[string]any{"body": "Hello", "task_id": "K1"}, http.MethodPost, "/comments", "", map[string]any{"body": "Hello", "task_id": "K1"}},
		{"nozbe_teams.update_comment", map[string]any{"id": "C1", "body": "Updated"}, http.MethodPut, "/comments/C1", "", map[string]any{"body": "Updated"}},
		{"nozbe_teams.delete_comment", map[string]any{"id": "C1"}, http.MethodDelete, "/comments/C1", "", nil},
	}

	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			called := false
			executor := newNozbeTeamsTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				called = true
				if r.Method != tc.method || r.URL.Path != tc.path || r.URL.RawQuery != tc.query {
					t.Errorf("got %s %s?%s, want %s %s?%s", r.Method, r.URL.Path, r.URL.RawQuery, tc.method, tc.path, tc.query)
				}
				if r.Header.Get("authorization") != "apikey nozbe-secret" {
					t.Errorf("authorization = %q", r.Header.Get("authorization"))
				}
				if tc.body != nil {
					var got any
					if err := json.NewDecoder(r.Body).Decode(&got); err != nil {
						t.Fatalf("decode body: %v", err)
					}
					want, _ := json.Marshal(tc.body)
					have, _ := json.Marshal(got)
					if string(have) != string(want) {
						t.Errorf("body = %s, want %s", have, want)
					}
				}
				w.Header().Set("Content-Type", "application/json")
				if strings.HasPrefix(tc.action, "nozbe_teams.list_") {
					_, _ = w.Write([]byte(`[{"id":"T1"}]`))
					return
				}
				_, _ = w.Write([]byte(`{"id":"R1"}`))
			})
			result, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID:    tc.action,
				Credentials: nozbeTeamsTestCredentials,
				Input:       tc.input,
			})
			if err != nil {
				t.Fatalf("Execute: %v", err)
			}
			if !called {
				t.Fatal("upstream was not called")
			}
			if tc.action == "nozbe_teams.delete_project" || tc.action == "nozbe_teams.delete_task" {
				object, ok := result.(map[string]any)
				if !ok || object["deleted"] != true {
					t.Fatalf("result = %#v, want deleted confirmation", result)
				}
			}
		})
	}
}

func TestNozbeTeamsValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newNozbeTeamsTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/projects/bad/id" {
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = w.Write([]byte(`{"message":"invalid nozbe-secret token"}`))
			return
		}
		_, _ = w.Write([]byte(`{"id":"P1"}`))
	})

	for _, tc := range []struct {
		action string
		input  map[string]any
	}{
		{"nozbe_teams.get_project", nil},
		{"nozbe_teams.create_comment", map[string]any{"task_id": "K1"}},
		{"nozbe_teams.create_project", map[string]any{"name": "Launch"}},
		{"nozbe_teams.update_task", map[string]any{"id": "K1"}},
		{"nozbe_teams.list_teams", map[string]any{"limit": 0}},
		{"nozbe_teams.list_teams", map[string]any{"limit": 10001}},
	} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID:    tc.action,
			Credentials: nozbeTeamsTestCredentials,
			Input:       tc.input,
		})
		providertest.RequireRuntimeStatus(t, err, contract.ErrInvalidInput.Code, http.StatusUnprocessableEntity)
	}
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "nozbe_teams.unknown",
		Credentials: nozbeTeamsTestCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, contract.ErrActionNotFound.Code, http.StatusNotFound)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "nozbe_teams.get_project",
		Credentials: `{}`,
		Input:       map[string]any{"id": "P1"},
	})
	providertest.RequireRuntimeStatus(t, err, contract.ErrCredentialInvalid.Code, http.StatusUnprocessableEntity)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "nozbe_teams.get_project",
		Credentials: nozbeTeamsTestCredentials,
		Input:       map[string]any{"id": "bad/id"},
	})
	if err == nil || strings.Contains(err.Error(), "nozbe-secret") {
		t.Fatalf("expected redacted upstream error, got %v", err)
	}
	providertest.AssertRuntimeCode(t, err, "provider_error")
}
