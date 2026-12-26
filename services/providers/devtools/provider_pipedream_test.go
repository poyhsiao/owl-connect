package devtools

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const pipedreamTestCredentials = `{"apiKey":"pipedream-secret"}`

func newPipedreamTestExecutor(t *testing.T, handler http.HandlerFunc) *pipedreamExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewPipedreamExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL+"/v1"
	return executor
}

func TestPipedreamActions(t *testing.T) {
	t.Parallel()
	cases := []struct {
		action   string
		input    map[string]any
		wantPath string
		response string
		check    func(t *testing.T, out any)
	}{
		{
			action: "pipedream.get_current_user", wantPath: "/v1/users/me",
			response: `{"data":{"id":"u1","email":"alice@example.com","orgs":[{"id":"o1","name":"Team"}]}}`,
			check: func(t *testing.T, out any) {
				user := out.(map[string]any)["user"].(map[string]any)
				if user["email"] != "alice@example.com" || len(user["workspaces"].([]any)) != 1 {
					t.Fatalf("user = %v", user)
				}
			},
		},
		{
			action: "pipedream.list_apps", input: map[string]any{"q": "slack"}, wantPath: "/v1/apps",
			response: `{"data":[{"id":"slack","name":"Slack"}],"page_info":{"total_count":1}}`,
		},
		{
			action: "pipedream.get_app", input: map[string]any{"appId": "slack"}, wantPath: "/v1/apps/slack",
			response: `{"data":{"id":"slack","name":"Slack"}}`,
		},
		{
			action: "pipedream.get_workflow", input: map[string]any{"workflowId": "wf1"},
			wantPath: "/v1/workflows/wf1", response: `{"data":{"id":"wf1","name":"Flow","active":true}}`,
		},
		{
			action: "pipedream.get_workflow_emits", input: map[string]any{"workflowId": "wf1"},
			wantPath: "/v1/workflows/wf1/event_summaries", response: `{"data":[{"id":"e1"}]}`,
		},
		{
			action: "pipedream.get_workspace", input: map[string]any{"workspaceId": "o1"},
			wantPath: "/v1/workspaces/o1", response: `{"data":{"id":"o1","name":"Team"}}`,
		},
	}
	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			t.Parallel()
			executor := newPipedreamTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path != tc.wantPath || r.Header.Get("authorization") != "Bearer pipedream-secret" {
					t.Errorf("request = %s %s auth=%q", r.Method, r.URL.Path, r.Header.Get("authorization"))
				}
				_, _ = w.Write([]byte(tc.response))
			})
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Credentials: pipedreamTestCredentials, Input: tc.input,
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

func TestPipedreamErrors(t *testing.T) {
	t.Parallel()
	executor := newPipedreamTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"error":"bad pipedream-secret"}`))
	})
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "pipedream.get_current_user", Credentials: pipedreamTestCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
	if !strings.Contains(err.Error(), "[REDACTED]") || strings.Contains(err.Error(), "pipedream-secret") {
		t.Fatalf("secret leaked: %v", err)
	}
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "pipedream.get_current_user"})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "pipedream.get_app", Credentials: pipedreamTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "pipedream.unknown", Credentials: pipedreamTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)
}
