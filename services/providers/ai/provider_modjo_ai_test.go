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

const modjoAiTestCredentials = `{"apiKey":"modjo-secret"}`

func newModjoAiTestExecutor(t *testing.T, handler http.HandlerFunc) *modjoAiExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewModjoAiExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	return executor
}

func TestModjoAiActions(t *testing.T) {
	t.Parallel()

	cases := []struct {
		action, path, query string
		input               map[string]any
	}{
		{"modjo_ai.list_users", "/users", "page=1&size=10", map[string]any{"page": 1, "size": 10}},
		{"modjo_ai.get_user", "/users/12", "", map[string]any{"id": 12}},
		{"modjo_ai.list_team_members", "/teams/5/members", "", map[string]any{"id": 5}},
		{"modjo_ai.list_deals", "/deals", "status=open", map[string]any{"status": "open"}},
		{"modjo_ai.get_call", "/calls/call-1", "expand=transcript", map[string]any{"id": "call-1", "expand": "transcript"}},
		{"modjo_ai.get_call_transcript", "/calls/call-1/transcript", "", map[string]any{"id": "call-1"}},
		{"modjo_ai.list_call_next_steps", "/calls/call-1/next-steps", "", map[string]any{"id": "call-1"}},
		{"modjo_ai.list_topics", "/topics", "", map[string]any{}},
	}

	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			var gotPath, gotQuery, gotAuth string
			executor := newModjoAiTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				gotPath, gotQuery, gotAuth = r.URL.Path, r.URL.RawQuery, r.Header.Get("Authorization")
				_, _ = io.WriteString(w, `{"ok":true}`)
			})
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Input: tc.input, Credentials: modjoAiTestCredentials,
			})
			if err != nil {
				t.Fatalf("%s: %v", tc.action, err)
			}
			if gotPath != tc.path || gotQuery != tc.query || gotAuth != "Bearer modjo-secret" {
				t.Errorf("request = %s?%s auth=%q", gotPath, gotQuery, gotAuth)
			}
			payload, ok := out.(map[string]any)
			if !ok || payload["ok"] != true {
				t.Fatalf("payload = %#v", out)
			}
		})
	}
}

func TestModjoAiAllActionsRouted(t *testing.T) {
	t.Parallel()

	executor := newModjoAiTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, `{}`)
	})
	for action := range modjoAiRoutes {
		input := map[string]any{}
		if strings.Contains(action, "_get_") || action == "modjo_ai.list_team_members" ||
			action == "modjo_ai.get_deal_summary" || strings.HasPrefix(action, "modjo_ai.get_call") ||
			strings.HasPrefix(action, "modjo_ai.list_call_") {
			input["id"] = 1
		}
		if _, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: action, Input: input, Credentials: modjoAiTestCredentials,
		}); err != nil {
			t.Errorf("%s: %v", action, err)
		}
	}
}

func TestModjoAiValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newModjoAiTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusForbidden)
		_, _ = io.WriteString(w, `{"message":"denied modjo-secret"}`)
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "modjo_ai.get_user", Input: map[string]any{"id": "abc"}, Credentials: modjoAiTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "modjo_ai.get_user", Credentials: `{}`,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "modjo_ai.unknown", Credentials: modjoAiTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "modjo_ai.list_users", Credentials: modjoAiTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, "provider_error")
	if !strings.Contains(err.Error(), "[REDACTED]") || strings.Contains(err.Error(), "modjo-secret") {
		t.Fatalf("secret leaked: %v", err)
	}
}
