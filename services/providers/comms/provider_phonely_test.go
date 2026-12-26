package comms

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const phonelyTestCredentials = `{"apiKey":"phonelysecret","userId":"u1"}`

func newPhonelyTestExecutor(t *testing.T, handler http.HandlerFunc) *phonelyExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewPhonelyExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestPhonelyActions(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name, action, method, wantPath string
		input                          map[string]any
	}{
		{"list agents", "phonely.list_agents", http.MethodPost, "/get-agents", nil},
		{"get agent", "phonely.get_agent", http.MethodPost, "/get-agent", map[string]any{"agentId": "a1"}},
		{"get call", "phonely.get_call", http.MethodPost, "/get-call", map[string]any{"agentId": "a1", "callId": "c1"}},
		{"list calls", "phonely.list_calls", http.MethodGet, "/calls/a1", map[string]any{"agentId": "a1", "limit": 10}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			executor := newPhonelyTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method != tc.method || r.URL.Path != tc.wantPath {
					t.Errorf("request = %s %s, want %s %s", r.Method, r.URL.Path, tc.method, tc.wantPath)
				}
				if r.Header.Get("X-Authorization") != "phonelysecret" {
					t.Errorf("authorization = %q", r.Header.Get("X-Authorization"))
				}
				_, _ = w.Write([]byte(`[{"id":"1"}]`))
			})
			result, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Credentials: phonelyTestCredentials, Input: tc.input,
			})
			if err != nil {
				t.Fatalf("Execute(%s) error = %v", tc.action, err)
			}
			if tc.name == "get agent" && result.(map[string]any)["agent"] == nil {
				t.Fatal("missing agent")
			}
		})
	}
}

func TestPhonelyValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newPhonelyTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"message":"bad phonelysecret"}`))
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "phonely.list_agents", Credentials: `bad`})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "phonely.get_agent", Credentials: phonelyTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "phonely.unknown", Credentials: phonelyTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "phonely.list_agents", Credentials: phonelyTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)
	if strings.Contains(err.Error(), "phonelysecret") {
		t.Fatalf("secret leaked: %v", err)
	}

	limited := newPhonelyTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"message":"slow down"}`))
	})
	_, err = limited.Execute(context.Background(), contract.ExecuteRequest{ActionID: "phonely.list_agents", Credentials: phonelyTestCredentials})
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)
}
