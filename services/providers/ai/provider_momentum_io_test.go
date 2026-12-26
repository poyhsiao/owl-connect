package ai

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const momentumIoTestCredentials = `{"apiKey":"momentum-secret"}`

func newMomentumIoTestExecutor(t *testing.T, handler http.HandlerFunc) *momentumIoExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewMomentumIoExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	return executor
}

func TestMomentumIoActions(t *testing.T) {
	t.Parallel()

	cases := []struct {
		action, path, wantQuery string
		input                   map[string]any
	}{
		{"momentum_io.list_users", "/v1/users", "pageSize=10", map[string]any{"pageSize": 10}},
		{"momentum_io.list_meetings", "/v1/meetings", "from=2026-01-01", map[string]any{"from": "2026-01-01"}},
		{"momentum_io.list_signal_prompts", "/v1/signals/prompts", "", map[string]any{}},
		{"momentum_io.list_signal_executions", "/v1/signals/7/executions", "executionFrom=2026-01-01", map[string]any{"promptId": 7, "executionFrom": "2026-01-01"}},
		{"momentum_io.list_signal_definitions", "/v2/signals", "", map[string]any{}},
		{"momentum_io.list_signal_v2_executions", "/v2/signals/9/executions", "executionFrom=2026-01-01", map[string]any{"definitionId": 9, "executionFrom": "2026-01-01"}},
	}

	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			var gotPath, gotQuery, gotAuth string
			executor := newMomentumIoTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				gotPath, gotQuery, gotAuth = r.URL.Path, r.URL.RawQuery, r.Header.Get("x-api-key")
				_, _ = io.WriteString(w, `{"items":[]}`)
			})
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Input: tc.input, Credentials: momentumIoTestCredentials,
			})
			if err != nil {
				t.Fatalf("%s: %v", tc.action, err)
			}
			if gotPath != tc.path || gotAuth != "momentum-secret" {
				t.Errorf("request = %s auth=%q", gotPath, gotAuth)
			}
			if tc.wantQuery != "" && !strings.Contains(gotQuery, tc.wantQuery) {
				t.Errorf("query = %q, want %q", gotQuery, tc.wantQuery)
			}
			if out == nil {
				t.Fatal("nil output")
			}
		})
	}
}

func TestMomentumIoValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newMomentumIoTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusForbidden)
		_, _ = io.WriteString(w, `{"message":"bad momentum-secret"}`)
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "momentum_io.list_meetings", Input: map[string]any{"salesforceAccountId": "a", "salesforceOpportunityId": "b"}, Credentials: momentumIoTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "momentum_io.list_signal_executions", Input: map[string]any{"promptId": 7}, Credentials: momentumIoTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "momentum_io.list_users", Credentials: `{}`,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "momentum_io.unknown", Credentials: momentumIoTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "momentum_io.list_users", Credentials: momentumIoTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, "provider_error")
	if !strings.Contains(err.Error(), "[REDACTED]") || strings.Contains(err.Error(), "momentum-secret") {
		t.Fatalf("secret leaked: %v", err)
	}
}
