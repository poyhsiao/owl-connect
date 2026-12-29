package devtools

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const octopusDeployTestCredentials = `{"apiKey":"octo-secret","baseUrl":"https://93.184.216.34"}`

func newOctopusDeployTestExecutor(t *testing.T, handler http.HandlerFunc) *octopusDeployExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewOctopusDeployExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL+"/api"
	return executor
}

func TestOctopusDeployActions(t *testing.T) {
	t.Parallel()

	cases := []struct {
		action string
		input  map[string]any
		path   string
		query  string
	}{
		{"octopus_deploy.get_current_user", nil, "/api/users/me", ""},
		{"octopus_deploy.list_spaces", map[string]any{"partialName": "Prod"}, "/api/spaces", "partialName=Prod"},
		{"octopus_deploy.list_projects", map[string]any{"spaceIdentifier": "Spaces-1", "take": 5}, "/api/spaces/Spaces-1/projects", "take=5"},
		{"octopus_deploy.get_project", map[string]any{"spaceIdentifier": "Spaces-1", "id": "Projects-1"}, "/api/spaces/Spaces-1/projects/Projects-1", ""},
		{"octopus_deploy.list_environments", map[string]any{"spaceIdentifier": "Spaces-1"}, "/api/spaces/Spaces-1/environments", ""},
		{"octopus_deploy.get_environment", map[string]any{"spaceIdentifier": "Spaces-1", "id": "Environments-1"}, "/api/spaces/Spaces-1/environments/Environments-1", ""},
		{"octopus_deploy.list_releases", map[string]any{"spaceIdentifier": "Spaces-1"}, "/api/spaces/Spaces-1/releases", ""},
		{"octopus_deploy.get_release", map[string]any{"spaceIdentifier": "Spaces-1", "id": "Releases-1"}, "/api/spaces/Spaces-1/releases/Releases-1", ""},
		{"octopus_deploy.list_deployments", map[string]any{"spaceIdentifier": "Spaces-1", "projects": []any{"Projects-1", "Projects-2"}}, "/api/spaces/Spaces-1/deployments", "projects=Projects-1&projects=Projects-2"},
		{"octopus_deploy.get_deployment", map[string]any{"spaceIdentifier": "Spaces-1", "id": "Deployments-1"}, "/api/spaces/Spaces-1/deployments/Deployments-1", ""},
		{"octopus_deploy.list_tasks", map[string]any{"spaceIdentifier": "Spaces-1", "active": true}, "/api/spaces/Spaces-1/tasks", "active=true"},
		{"octopus_deploy.get_task", map[string]any{"spaceIdentifier": "Spaces-1", "id": "ServerTasks-1"}, "/api/spaces/Spaces-1/tasks/ServerTasks-1", ""},
	}

	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			called := false
			executor := newOctopusDeployTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				called = true
				if r.Method != http.MethodGet || r.URL.Path != tc.path || r.URL.RawQuery != tc.query {
					t.Errorf("got %s %s?%s, want GET %s?%s", r.Method, r.URL.Path, r.URL.RawQuery, tc.path, tc.query)
				}
				if r.Header.Get("X-Octopus-ApiKey") != "octo-secret" {
					t.Errorf("X-Octopus-ApiKey = %q", r.Header.Get("X-Octopus-ApiKey"))
				}
				w.Header().Set("Content-Type", "application/json")
				_, _ = w.Write([]byte(`{"Id":"U1","DisplayName":"Ada","Items":[{"Id":"1"}],"TotalResults":1}`))
			})
			input := map[string]any{}
			for k, v := range tc.input {
				input[k] = v
			}
			cred := `{"apiKey":"octo-secret","baseUrl":"` + executor.baseURL + `"}`
			if _, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID:    tc.action,
				Credentials: cred,
				Input:       input,
			}); err != nil {
				t.Fatalf("Execute: %v", err)
			}
			if !called {
				t.Fatal("upstream was not called")
			}
		})
	}
}

func TestOctopusDeployValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newOctopusDeployTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"ErrorMessage":"octo-secret rejected"}`))
	})

	for _, tc := range []struct {
		action string
		input  map[string]any
	}{
		{"octopus_deploy.get_project", map[string]any{"spaceIdentifier": "S1"}},
		{"octopus_deploy.get_project", map[string]any{"id": "Projects-1"}},
		{"octopus_deploy.list_tasks", map[string]any{"spaceIdentifier": "S1", "skip": -1}},
		{"octopus_deploy.unknown", nil},
	} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID:    tc.action,
			Credentials: octopusDeployTestCredentials,
			Input:       tc.input,
		})
		if tc.action == "octopus_deploy.unknown" {
			providertest.RequireRuntimeStatus(t, err, contract.ErrActionNotFound.Code, http.StatusNotFound)
			continue
		}
		providertest.RequireRuntimeStatus(t, err, contract.ErrInvalidInput.Code, http.StatusUnprocessableEntity)
	}

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "octopus_deploy.get_current_user",
	})
	providertest.RequireRuntimeStatus(t, err, contract.ErrCredentialInvalid.Code, http.StatusUnprocessableEntity)

	direct := NewOctopusDeployExecutor()
	direct.client = executor.client
	_, err = direct.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "octopus_deploy.get_current_user",
		Credentials: `{"apiKey":"octo-secret","baseUrl":"http://127.0.0.1/api"}`,
	})
	providertest.RequireRuntimeStatus(t, err, contract.ErrInvalidInput.Code, http.StatusUnprocessableEntity)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "octopus_deploy.get_current_user",
		Credentials: octopusDeployTestCredentials,
	})
	if err == nil || strings.Contains(err.Error(), "octo-secret") {
		t.Fatalf("expected redacted upstream error, got %v", err)
	}
	providertest.AssertRuntimeCode(t, err, "provider_error")
}
