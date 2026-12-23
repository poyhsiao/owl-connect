package devtools

import (
	"context"
	"net/http"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const appveyorTestCredentials = `{"apiKey":"test-key"}`

func newAppveyorTestExecutor(t *testing.T, handler http.HandlerFunc) *appveyorExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewAppveyorExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	return executor
}

func TestAppveyorGetProjects(t *testing.T) {
	t.Parallel()

	var path, authorization string
	executor := newAppveyorTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		path, authorization = r.URL.Path, r.Header.Get("Authorization")
		_, _ = w.Write([]byte(`[{"projectId":1,"name":"alpha"}]`))
	})

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "appveyor.get_projects",
		Credentials: appveyorTestCredentials,
	})
	if err != nil {
		t.Fatalf("get_projects: %v", err)
	}
	if path != "/api/projects" || authorization != "Bearer test-key" {
		t.Fatalf("request = %q %q", path, authorization)
	}
	payload := out.(map[string]any)
	if payload["count"] != 1 || len(payload["projects"].([]map[string]any)) != 1 {
		t.Fatalf("payload = %#v", payload)
	}
}

func TestAppveyorAccountScopedRole(t *testing.T) {
	t.Parallel()

	var path string
	executor := newAppveyorTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		path = r.URL.Path
		_, _ = w.Write([]byte(`{"roleId":7,"name":"admin"}`))
	})

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "appveyor.get_role",
		Input:       map[string]any{"accountName": "acme", "roleId": float64(7)},
		Credentials: appveyorTestCredentials,
	})
	if err != nil {
		t.Fatalf("get_role: %v", err)
	}
	if path != "/api/account/acme/roles/7" {
		t.Fatalf("path = %q", path)
	}
	if out.(map[string]any)["role"].(map[string]any)["name"] != "admin" {
		t.Fatalf("out = %#v", out)
	}
}

func TestAppveyorInvalidInput(t *testing.T) {
	t.Parallel()

	executor := newAppveyorTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {})

	for _, input := range []map[string]any{
		{"roleId": float64(0)},
		{"roleId": "7"},
	} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID:    "appveyor.get_role",
			Input:       input,
			Credentials: appveyorTestCredentials,
		})
		providertest.RequireRuntimeStatus(t, err, "invalid_input", http.StatusUnprocessableEntity)
	}
}

func TestAppveyorUpstreamError(t *testing.T) {
	t.Parallel()

	executor := newAppveyorTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = w.Write([]byte(`{"message":"boom"}`))
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "appveyor.get_projects",
		Credentials: appveyorTestCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
}

func TestAppveyorCredentialError(t *testing.T) {
	t.Parallel()

	executor := newAppveyorTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "appveyor.get_projects"})
	providertest.RequireRuntimeStatus(t, err, "connection_credential_invalid", http.StatusUnprocessableEntity)
}
