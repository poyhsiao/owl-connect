package comms

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const dixaTestCredentials = `{"apiKey":"dx-secret"}`

func newDixaTestExecutor(t *testing.T, handler http.HandlerFunc) *dixaExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	return &dixaExecutor{client: server.Client(), baseURL: server.URL}
}

func TestDixaActions(t *testing.T) {
	t.Parallel()

	tests := []struct {
		action   string
		path     string
		input    map[string]any
		response string
		wantKey  string
	}{
		{"dixa.list_agents", "/v1/agents", map[string]any{"pageLimit": 5}, `{"data":[{"id":"a1"}],"meta":{}}`, "data"},
		{"dixa.get_agent", "/v1/agents/a1", map[string]any{"id": "a1"}, `{"data":{"id":"a1"}}`, "data"},
		{"dixa.list_presence", "/v1/agents/presence", map[string]any{}, `[{"agentId":"a1"}]`, "data"},
		{"dixa.list_end_users", "/v1/endusers", map[string]any{"email": "a@b.c"}, `{"data":[]}`, "data"},
		{"dixa.get_end_user", "/v1/endusers/e1", map[string]any{"id": "e1"}, `{"data":{"id":"e1"}}`, "data"},
		{"dixa.get_conversation", "/v1/conversations/42", map[string]any{"conversationId": 42}, `{"data":{"id":42}}`, "data"},
		{"dixa.list_conversation_messages", "/v1/conversations/42/messages", map[string]any{"conversationId": 42}, `{"data":[]}`, "data"},
	}
	for _, test := range tests {
		t.Run(test.action, func(t *testing.T) {
			t.Parallel()

			executor := newDixaTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method != http.MethodGet || r.URL.Path != test.path {
					t.Errorf("request = %s %s, want GET %s", r.Method, r.URL.Path, test.path)
				}
				if got := r.Header.Get("Authorization"); got != "Bearer dx-secret" {
					t.Errorf("Authorization = %q", got)
				}
				_, _ = io.WriteString(w, test.response)
			})
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: test.action, Credentials: dixaTestCredentials, Input: test.input,
			})
			if err != nil {
				t.Fatalf("%s: %v", test.action, err)
			}
			if _, ok := out.(map[string]any)[test.wantKey]; !ok {
				t.Errorf("output = %#v, want key %q", out, test.wantKey)
			}
		})
	}
}

func TestDixaValidationCredentialAndUpstreamErrors(t *testing.T) {
	t.Parallel()

	executor := newDixaTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = io.WriteString(w, `{"message":"bad dx-secret"}`)
	})
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "dixa.list_agents", Credentials: dixaTestCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
	if strings.Contains(err.Error(), "dx-secret") {
		t.Errorf("secret leaked: %v", err)
	}

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "dixa.get_conversation", Credentials: dixaTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "dixa.list_agents", Credentials: `{}`,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)
}
