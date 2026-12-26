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

const codegenTestCredentials = `{"apiKey":"codegen_secret","organizationId":"42"}`

func newCodegenTestExecutor(t *testing.T, handler http.HandlerFunc) *CodegenExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewCodegenExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	return executor
}

func TestCodegenActions(t *testing.T) {
	t.Parallel()

	var paths []string
	var gotAuth string
	executor := newCodegenTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		paths = append(paths, r.URL.RequestURI())
		gotAuth = r.Header.Get("Authorization")
		if strings.Contains(r.URL.Path, "/agent/run/") {
			_, _ = io.WriteString(w, `{"id":7,"status":"done"}`)
			return
		}
		_, _ = io.WriteString(w, `{"items":[{"id":1}],"total":1,"page":1,"size":10,"pages":1}`)
	})

	cases := []struct {
		actionID string
		input    map[string]any
		wantKey  string
		wantPath string
	}{
		{"codegen.get_current_user", nil, "user", "/v1/users/me"},
		{"codegen.list_organizations", map[string]any{"skip": float64(1), "limit": float64(5)}, "organizations", "/v1/organizations?limit=5&skip=1"},
		{"codegen.list_repositories", nil, "repositories", "/v1/organizations/42/repos"},
		{"codegen.list_users", map[string]any{"org_id": float64(99)}, "users", "/v1/organizations/99/users"},
		{"codegen.list_agent_runs", map[string]any{"user_id": "u1", "source_type": "api"}, "agent_runs", "/v1/organizations/42/agent/runs?source_type=api&user_id=u1"},
		{"codegen.get_agent_run", map[string]any{"agent_run_id": float64(7)}, "agent_run", "/v1/organizations/42/agent/run/7"},
	}
	for _, tc := range cases {
		out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: tc.actionID, Input: tc.input, Credentials: codegenTestCredentials,
		})
		if err != nil {
			t.Fatalf("%s: %v", tc.actionID, err)
		}
		if out.(map[string]any)[tc.wantKey] == nil {
			t.Fatalf("%s output = %#v", tc.actionID, out)
		}
		if paths[len(paths)-1] != tc.wantPath {
			t.Fatalf("%s path = %q, want %q", tc.actionID, paths[len(paths)-1], tc.wantPath)
		}
	}
	if gotAuth != "Bearer codegen_secret" {
		t.Fatalf("authorization = %q", gotAuth)
	}
}

func TestCodegenErrorsAndRedaction(t *testing.T) {
	t.Parallel()

	executor := newCodegenTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/users/me":
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = io.WriteString(w, `{"message":"bad codegen_secret"}`)
		case "/v1/organizations":
			w.WriteHeader(http.StatusTooManyRequests)
			_, _ = io.WriteString(w, `{"detail":[{"msg":"slow down"}]}`)
		default:
			_, _ = io.WriteString(w, `{"items":[],"total":0,"page":1,"size":10,"pages":0}`)
		}
	})

	for _, credentials := range []string{"", "not json", `{"apiKey":"codegen_secret"}`} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "codegen.get_current_user", Credentials: credentials,
		})
		providertest.RequireRuntimeStatus(t, err, "connection_credential_invalid", http.StatusUnprocessableEntity)
	}
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "codegen.get_agent_run", Input: map[string]any{}, Credentials: codegenTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, "invalid_input")
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "codegen.get_agent_run", Input: map[string]any{"agent_run_id": float64(0)}, Credentials: codegenTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, "invalid_input")

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "codegen.get_current_user", Credentials: codegenTestCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
	if strings.Contains(err.Error(), "codegen_secret") || !strings.Contains(err.Error(), "[REDACTED]") {
		t.Fatalf("secret leaked: %v", err)
	}
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "codegen.list_organizations", Credentials: codegenTestCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)
	if !strings.Contains(err.Error(), "slow down") {
		t.Fatalf("error = %v", err)
	}
}
