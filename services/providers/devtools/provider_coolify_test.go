package devtools

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const coolifyTestCredentials = `{"apiKey":"coolify-secret","baseUrl":"https://coolify.example.com"}`

func newCoolifyTestExecutor(t *testing.T, handler http.HandlerFunc) *coolifyExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewCoolifyExecutor()
	executor.client, executor.baseURL, executor.allowPrivate = server.Client(), server.URL+"/api/v1", true

	return executor
}

func TestCoolifyActions(t *testing.T) {
	t.Parallel()

	var seen []string
	executor := newCoolifyTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		seen = append(seen, r.Method+" "+r.URL.Path)
		if r.Header.Get("Authorization") != "Bearer coolify-secret" {
			t.Errorf("authorization = %q", r.Header.Get("Authorization"))
		}
		switch r.URL.Path {
		case "/api/v1/applications":
			_, _ = io.WriteString(w, `[{"uuid":"app-1"}]`)
		case "/api/v1/applications/app-1":
			_, _ = io.WriteString(w, `{"uuid":"app-1"}`)
		case "/api/v1/applications/app-1/logs":
			if r.URL.Query().Get("lines") != "10" {
				t.Errorf("query = %v", r.URL.Query())
			}
			_, _ = io.WriteString(w, `{"logs":"line1"}`)
		case "/api/v1/applications/app-1/start", "/api/v1/applications/app-1/stop", "/api/v1/applications/app-1/restart", "/api/v1/deploy":
			w.WriteHeader(http.StatusOK)
			_, _ = io.WriteString(w, `{"message":"ok"}`)
		case "/api/v1/deployments":
			_, _ = io.WriteString(w, `[{"uuid":"dep-1"}]`)
		case "/api/v1/deployments/dep-1":
			_, _ = io.WriteString(w, `{"uuid":"dep-1"}`)
		default:
			t.Errorf("unexpected %s %s", r.Method, r.URL.Path)
		}
	})

	for _, test := range []struct {
		action string
		input  map[string]any
		field  string
	}{
		{"coolify.list_applications", map[string]any{"tag": "prod"}, "applications"},
		{"coolify.get_application", map[string]any{"uuid": "app-1"}, "application"},
		{"coolify.get_application_logs", map[string]any{"uuid": "app-1", "lines": float64(10)}, "logs"},
		{"coolify.start_application", map[string]any{"uuid": "app-1"}, "message"},
		{"coolify.stop_application", map[string]any{"uuid": "app-1"}, "message"},
		{"coolify.restart_application", map[string]any{"uuid": "app-1"}, "message"},
		{"coolify.list_deployments", nil, "deployments"},
		{"coolify.get_deployment", map[string]any{"uuid": "dep-1"}, "deployment"},
		{"coolify.deploy_resource", map[string]any{"uuid": "app-1"}, "message"},
	} {
		out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: test.action, Input: test.input, Credentials: coolifyTestCredentials,
		})
		if err != nil {
			t.Fatalf("%s: %v", test.action, err)
		}
		if _, ok := out.(map[string]any)[test.field]; !ok {
			t.Fatalf("%s missing %s: %#v", test.action, test.field, out)
		}
	}
	if len(seen) != 9 {
		t.Fatalf("seen = %v", seen)
	}
}

func TestCoolifyValidationCredentialsAndErrors(t *testing.T) {
	t.Parallel()

	executor := newCoolifyTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = io.WriteString(w, `{"message":"coolify-secret failed"}`)
	})

	for _, test := range []struct {
		action      string
		input       map[string]any
		credentials string
		code        string
		status      int
	}{
		{"coolify.get_application", nil, coolifyTestCredentials, "invalid_input", http.StatusUnprocessableEntity},
		{"coolify.deploy_resource", nil, coolifyTestCredentials, "invalid_input", http.StatusUnprocessableEntity},
		{"coolify.list_applications", nil, `{"apiKey":"coolify-secret"}`, "connection_credential_invalid", http.StatusUnprocessableEntity},
		{"coolify.list_applications", nil, "", "connection_credential_invalid", http.StatusUnprocessableEntity},
	} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: test.action, Input: test.input, Credentials: test.credentials,
		})
		providertest.RequireRuntimeStatus(t, err, test.code, test.status)
	}

	blocked := NewCoolifyExecutor()
	_, err := blocked.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "coolify.list_applications", Credentials: coolifyTestCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "invalid_input", http.StatusUnprocessableEntity)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "coolify.list_applications", Credentials: coolifyTestCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
	if got := err.Error(); strings.Contains(got, "coolify-secret") || !strings.Contains(got, "[REDACTED]") {
		t.Fatalf("message = %q", got)
	}
}
