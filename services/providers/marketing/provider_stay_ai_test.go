package marketing

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const stayAITestCredentials = `{"apiKey":"stay-ai-secret"}`

func newStayAITestExecutor(t *testing.T, handler http.HandlerFunc) *stayAIExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewStayAIExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestStayAIActions(t *testing.T) {
	t.Parallel()
	cases := []struct {
		action, path, response string
		input                  map[string]any
	}{
		{"stay_ai.get_account_settings", "/settings?accountId=a1", `{"emailSenderName":"Ops"}`, map[string]any{"accountId": "a1"}},
		{"stay_ai.list_subscriptions", "/subscriptions?status=active", `{"data":[{"id":"s1"}],"total":1}`, map[string]any{"status": "active"}},
		{"stay_ai.get_subscription", "/subscriptions/s1", `{"id":"s1"}`, map[string]any{"subscriptionId": "s1"}},
		{"stay_ai.list_orders", "/orders?page=2", `{"data":[{"id":"o1"}],"total":1}`, map[string]any{"page": 2}},
	}
	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			t.Parallel()
			executor := newStayAITestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method != http.MethodGet || r.URL.RequestURI() != tc.path {
					t.Errorf("request = %s %s, want GET %s", r.Method, r.URL.RequestURI(), tc.path)
				}
				if r.Header.Get("x-retextion-access-token") != "stay-ai-secret" {
					t.Errorf("token = %q", r.Header.Get("x-retextion-access-token"))
				}
				_, _ = w.Write([]byte(tc.response))
			})
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Credentials: stayAITestCredentials, Input: tc.input,
			})
			if err != nil {
				t.Fatalf("Execute: %v", err)
			}
			if out == nil {
				t.Fatalf("output = nil")
			}
		})
	}
}

func TestStayAIValidationAndErrors(t *testing.T) {
	t.Parallel()
	executor := newStayAITestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"message":"stay-ai-secret rejected"}`))
	})
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "stay_ai.get_account_settings", Credentials: `bad`})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "stay_ai.get_subscription", Credentials: stayAITestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "stay_ai.get_account_settings", Credentials: stayAITestCredentials})
	if err == nil || strings.Contains(err.Error(), "stay-ai-secret") || !strings.Contains(err.Error(), "[REDACTED]") {
		t.Fatalf("expected redacted upstream error, got %v", err)
	}
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "stay_ai.unknown", Credentials: stayAITestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)
}
