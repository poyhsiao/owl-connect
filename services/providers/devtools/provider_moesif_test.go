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

const moesifTestCredentials = `{"apiKey":"moesif-secret"}`

func newMoesifTestExecutor(t *testing.T, handler http.HandlerFunc) *moesifExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewMoesifExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	return executor
}

func TestMoesifActions(t *testing.T) {
	t.Parallel()

	cases := []struct {
		action, path, query, field, body string
		input                            map[string]any
	}{
		{"moesif.list_apps", "/~/apps", "app_id=~&take=20", "apps", `[{"id":"a1","name":"Demo"}]`, map[string]any{}},
		{"moesif.list_workspaces", "/~/workspaces", "access=read&access=write&app_id=~&take=20", "workspaces", `[{"_id":"w1","name":"WS"}]`, map[string]any{"access": []any{"read", "write"}}},
		{"moesif.get_workspace", "/~/workspaces/ws-1", "app_id=~", "workspace", `{"_id":"ws-1","name":"WS"}`, map[string]any{"workspaceId": "ws-1"}},
		{"moesif.list_workspace_templates", "/~/workspaces/templates", "app_id=~", "templates", `[{"_id":"t1","name":"Template"}]`, map[string]any{}},
	}

	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			var gotPath, gotQuery, gotAuth string
			executor := newMoesifTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				gotPath, gotQuery, gotAuth = r.URL.Path, r.URL.RawQuery, r.Header.Get("Authorization")
				_, _ = io.WriteString(w, tc.body)
			})
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Input: tc.input, Credentials: moesifTestCredentials,
			})
			if err != nil {
				t.Fatalf("%s: %v", tc.action, err)
			}
			if gotPath != tc.path || gotQuery != tc.query || gotAuth != "Bearer moesif-secret" {
				t.Errorf("request = %s?%s auth=%q", gotPath, gotQuery, gotAuth)
			}
			payload, ok := out.(map[string]any)
			if !ok || payload[tc.field] == nil {
				t.Fatalf("payload = %#v", out)
			}
		})
	}
}

func TestMoesifValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newMoesifTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusForbidden)
		_, _ = io.WriteString(w, `{"message":"denied moesif-secret"}`)
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "moesif.list_workspaces", Input: map[string]any{}, Credentials: moesifTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "moesif.get_workspace", Input: map[string]any{}, Credentials: moesifTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "moesif.list_apps", Credentials: `{}`,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "moesif.unknown", Credentials: moesifTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "moesif.list_apps", Credentials: moesifTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, "provider_error")
	if !strings.Contains(err.Error(), "[REDACTED]") || strings.Contains(err.Error(), "moesif-secret") {
		t.Fatalf("secret leaked: %v", err)
	}
}
