package marketing

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const userflowTestCredentials = `{"apiKey":"userflow-secret"}`

func newUserflowTestExecutor(t *testing.T, handler http.HandlerFunc) *userflowExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewUserflowExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestUserflowActions(t *testing.T) {
	t.Parallel()

	cases := []struct {
		action, method, path, wantKey, response string
		input                                   map[string]any
	}{
		{action: "userflow.list_users", method: http.MethodGet, path: "/users", response: `{"data":[{"id":"u1"}]}`,
			input: map[string]any{"limit": 5}},
		{action: "userflow.get_user", method: http.MethodGet, path: "/users/u1", wantKey: "user", response: `{"id":"u1"}`,
			input: map[string]any{"user_id": "u1", "expand": []any{"groups"}}},
		{action: "userflow.upsert_user", method: http.MethodPost, path: "/users", wantKey: "user", response: `{"id":"u1"}`,
			input: map[string]any{"user_id": "u1", "email": "a@b.c"}},
		{action: "userflow.delete_user", method: http.MethodDelete, path: "/users/u1", wantKey: "deleted", response: ``,
			input: map[string]any{"user_id": "u1"}},
		{action: "userflow.upsert_group", method: http.MethodPost, path: "/groups", wantKey: "group", response: `{"id":"g1"}`,
			input: map[string]any{"group_id": "g1", "name": "Acme"}},
		{action: "userflow.get_group", method: http.MethodGet, path: "/groups/g1", wantKey: "group", response: `{"id":"g1"}`,
			input: map[string]any{"group_id": "g1"}},
		{action: "userflow.delete_group", method: http.MethodDelete, path: "/groups/g1", wantKey: "deleted", response: ``,
			input: map[string]any{"group_id": "g1"}},
		{action: "userflow.track_event", method: http.MethodPost, path: "/events", wantKey: "event", response: `{"name":"signup"}`,
			input: map[string]any{"name": "signup", "user_id": "u1"}},
	}

	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			t.Parallel()
			executor := newUserflowTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method != tc.method || r.URL.Path != tc.path {
					t.Errorf("request = %s %s, want %s %s", r.Method, r.URL.Path, tc.method, tc.path)
				}
				if got := r.Header.Get("Authorization"); got != "Bearer userflow-secret" {
					t.Errorf("Authorization = %q", got)
				}
				if got := r.Header.Get("userflow-version"); got != userflowAPIVersion {
					t.Errorf("userflow-version = %q", got)
				}
				_, _ = w.Write([]byte(tc.response))
			})
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Credentials: userflowTestCredentials, Input: tc.input,
			})
			if err != nil {
				t.Fatalf("Execute: %v", err)
			}
			result, ok := out.(map[string]any)
			if !ok {
				t.Fatalf("output = %T, want object", out)
			}
			if tc.wantKey != "" {
				if _, ok := result[tc.wantKey]; !ok {
					t.Fatalf("missing %q in %#v", tc.wantKey, result)
				}
			}
		})
	}
}

func TestUserflowValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newUserflowTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusBadRequest)
		_, _ = w.Write([]byte(`{"error":{"message":"invalid userflow-secret"}}`))
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "userflow.list_users", Credentials: `bad`})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "userflow.get_user", Credentials: userflowTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "userflow.unknown", Credentials: userflowTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "userflow.list_users", Credentials: userflowTestCredentials})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadRequest)
	if strings.Contains(err.Error(), "userflow-secret") || !strings.Contains(err.Error(), "[REDACTED]") {
		t.Fatalf("secret leaked: %v", err)
	}

	limited := newUserflowTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"message":"slow down"}`))
	})
	_, err = limited.Execute(context.Background(), contract.ExecuteRequest{ActionID: "userflow.list_users", Credentials: userflowTestCredentials})
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)
}
