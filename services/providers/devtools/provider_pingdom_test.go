package devtools

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const pingdomTestCredentials = `{"apiKey":"pingdom-secret"}`

func newPingdomTestExecutor(t *testing.T, handler http.HandlerFunc) *pingdomExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewPingdomExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL+"/api/3.1"
	return executor
}

func TestPingdomActions(t *testing.T) {
	t.Parallel()
	cases := []struct {
		action   string
		input    map[string]any
		wantPath string
		response string
		check    func(t *testing.T, out any)
	}{
		{
			action: "pingdom.list_checks", input: map[string]any{"limit": 5}, wantPath: "/api/3.1/checks",
			response: `{"checks":[{"id":1}],"counts":{"total":1}}`,
			check: func(t *testing.T, out any) {
				if out.(map[string]any)["checks"].([]any)[0].(map[string]any)["id"] != float64(1) {
					t.Fatalf("out = %v", out)
				}
			},
		},
		{
			action: "pingdom.get_check", input: map[string]any{"check_id": 1, "include_teams": true},
			wantPath: "/api/3.1/checks/1", response: `{"check":{"id":1,"name":"Main"}}`,
		},
		{
			action: "pingdom.list_probes", wantPath: "/api/3.1/probes",
			response: `{"probes":[{"id":2}]}`,
		},
		{
			action: "pingdom.get_credits", wantPath: "/api/3.1/credits",
			response: `{"credits":{"available":100}}`,
		},
	}
	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			t.Parallel()
			executor := newPingdomTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path != tc.wantPath || r.Header.Get("authorization") != "Bearer pingdom-secret" {
					t.Errorf("request = %s %s auth=%q", r.Method, r.URL.Path, r.Header.Get("authorization"))
				}
				_, _ = w.Write([]byte(tc.response))
			})
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Credentials: pingdomTestCredentials, Input: tc.input,
			})
			if err != nil {
				t.Fatalf("Execute: %v", err)
			}
			if tc.check != nil {
				tc.check(t, out)
			}
		})
	}
}

func TestPingdomErrors(t *testing.T) {
	t.Parallel()
	executor := newPingdomTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"error":{"errormessage":"bad pingdom-secret"}}`))
	})
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "pingdom.list_checks", Credentials: pingdomTestCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
	if !strings.Contains(err.Error(), "[REDACTED]") || strings.Contains(err.Error(), "pingdom-secret") {
		t.Fatalf("secret leaked: %v", err)
	}
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "pingdom.list_checks"})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "pingdom.get_check", Credentials: pingdomTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "pingdom.unknown", Credentials: pingdomTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)
}
