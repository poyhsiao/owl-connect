package devtools

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const phantombusterTestCredentials = `{"apiKey":"phantombustersecret"}`

func newPhantombusterTestExecutor(t *testing.T, handler http.HandlerFunc) *phantombusterExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewPhantombusterExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestPhantombusterActions(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name, action, method, wantPath string
		input                          map[string]any
	}{
		{"organization", "phantombuster.get_current_organization", http.MethodGet, "/orgs/fetch", nil},
		{"list agents", "phantombuster.list_agents", http.MethodGet, "/agents/fetch-all", nil},
		{"get agent", "phantombuster.get_agent", http.MethodGet, "/agents/fetch", map[string]any{"id": "a1"}},
		{"launch agent", "phantombuster.launch_agent", http.MethodPost, "/agents/launch", map[string]any{"id": "a1", "arguments": "{}"}},
		{"stop agent", "phantombuster.stop_agent", http.MethodPost, "/agents/stop", map[string]any{"id": "a1", "softAbort": true}},
		{"list containers", "phantombuster.list_containers", http.MethodGet, "/containers/fetch-all", map[string]any{"agentId": "a1"}},
		{"get container", "phantombuster.get_container", http.MethodGet, "/containers/fetch", map[string]any{"id": "c1"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			executor := newPhantombusterTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method != tc.method || r.URL.Path != tc.wantPath {
					t.Errorf("request = %s %s, want %s %s", r.Method, r.URL.Path, tc.method, tc.wantPath)
				}
				if r.Header.Get("X-Phantombuster-Key") != "phantombustersecret" {
					t.Errorf("key = %q", r.Header.Get("X-Phantombuster-Key"))
				}
				_, _ = w.Write([]byte(`{"name":"Org","containers":[]}`))
			})
			_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Credentials: phantombusterTestCredentials, Input: tc.input,
			})
			if err != nil {
				t.Fatalf("Execute(%s) error = %v", tc.action, err)
			}
		})
	}
}

func TestPhantombusterValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newPhantombusterTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"error":"bad phantombustersecret"}`))
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "phantombuster.list_agents", Credentials: `bad`})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "phantombuster.get_agent", Credentials: phantombusterTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "phantombuster.unknown", Credentials: phantombusterTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "phantombuster.list_agents", Credentials: phantombusterTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)
	if strings.Contains(err.Error(), "phantombustersecret") {
		t.Fatalf("secret leaked: %v", err)
	}

	limited := newPhantombusterTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"message":"slow down"}`))
	})
	_, err = limited.Execute(context.Background(), contract.ExecuteRequest{ActionID: "phantombuster.list_agents", Credentials: phantombusterTestCredentials})
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)
}
