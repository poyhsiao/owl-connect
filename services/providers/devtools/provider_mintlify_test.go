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

const mintlifyTestCredentials = `{"apiKey":"mintlify-secret","projectId":"proj-1"}`

func newMintlifyTestExecutor(t *testing.T, handler http.HandlerFunc) *mintlifyExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewMintlifyExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	return executor
}

func TestMintlifyActions(t *testing.T) {
	t.Parallel()

	cases := []struct {
		action, method, path string
		input                map[string]any
	}{
		{"mintlify.trigger_deployment", http.MethodPost, "/project/update/proj-1", map[string]any{"projectId": "proj-1"}},
		{"mintlify.trigger_preview_deployment", http.MethodPost, "/project/preview/proj-1", map[string]any{"projectId": "proj-1", "branch": "main"}},
		{"mintlify.get_deployment_status", http.MethodGet, "/project/update-status/status-7", map[string]any{"statusId": "status-7"}},
	}

	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			var gotMethod, gotPath, gotAuth string
			executor := newMintlifyTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				gotMethod, gotPath, gotAuth = r.Method, r.URL.Path, r.Header.Get("Authorization")
				_, _ = io.WriteString(w, `{"status":"success"}`)
			})
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Input: tc.input, Credentials: mintlifyTestCredentials,
			})
			if err != nil {
				t.Fatalf("%s: %v", tc.action, err)
			}
			if gotMethod != tc.method || gotPath != tc.path || gotAuth != "Bearer mintlify-secret" {
				t.Errorf("request = %s %s auth=%q", gotMethod, gotPath, gotAuth)
			}
			payload, ok := out.(map[string]any)
			if !ok || payload["status"] != "success" {
				t.Fatalf("payload = %#v", out)
			}
		})
	}
}

func TestMintlifyValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newMintlifyTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusForbidden)
		_, _ = io.WriteString(w, `{"message":"denied mintlify-secret"}`)
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "mintlify.trigger_deployment", Input: map[string]any{}, Credentials: mintlifyTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "mintlify.get_deployment_status", Credentials: `{}`,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "mintlify.unknown", Credentials: mintlifyTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "mintlify.trigger_deployment", Input: map[string]any{"projectId": "proj-1"}, Credentials: mintlifyTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, "provider_error")
	if !strings.Contains(err.Error(), "[REDACTED]") || strings.Contains(err.Error(), "mintlify-secret") {
		t.Fatalf("secret leaked: %v", err)
	}
}
