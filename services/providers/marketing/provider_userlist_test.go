package marketing

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const userlistTestCredentials = `{"apiKey":"userlist-secret"}`

func newUserlistTestExecutor(t *testing.T, handler http.HandlerFunc) *userlistExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewUserlistExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestUserlistActions(t *testing.T) {
	t.Parallel()

	cases := []struct {
		action, path string
		input        map[string]any
	}{
		{action: "userlist.push_user", path: "/users", input: map[string]any{"email": "a@b.c"}},
		{action: "userlist.push_company", path: "/companies", input: map[string]any{"identifier": "acme"}},
		{action: "userlist.push_relationship", path: "/relationships", input: map[string]any{"user": "a@b.c", "company": "acme"}},
		{action: "userlist.create_event", path: "/events", input: map[string]any{"name": "signup", "user": "a@b.c"}},
		{action: "userlist.send_message", path: "/messages", input: map[string]any{"user": "a@b.c", "subject": "Hi", "body": map[string]any{"type": "html", "content": "<p>Hi</p>"}}},
	}

	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			t.Parallel()
			executor := newUserlistTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method != http.MethodPost || r.URL.Path != tc.path {
					t.Errorf("request = %s %s, want POST %s", r.Method, r.URL.Path, tc.path)
				}
				if got := r.Header.Get("Authorization"); got != "Push userlist-secret" {
					t.Errorf("Authorization = %q", got)
				}
				w.WriteHeader(http.StatusAccepted)
			})
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Credentials: userlistTestCredentials, Input: tc.input,
			})
			if err != nil {
				t.Fatalf("Execute: %v", err)
			}
			result, ok := out.(map[string]any)
			if !ok || result["accepted"] != true || result["status"] != http.StatusAccepted {
				t.Fatalf("output = %#v", out)
			}
		})
	}
}

func TestUserlistValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newUserlistTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusBadRequest)
		_, _ = w.Write([]byte(`{"errors":["invalid userlist-secret"]}`))
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "userlist.push_user", Credentials: `bad`})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "userlist.push_user", Credentials: userlistTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "userlist.create_event", Credentials: userlistTestCredentials,
		Input: map[string]any{"name": "signup"}})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "userlist.send_message", Credentials: userlistTestCredentials,
		Input: map[string]any{"channel": "web", "to": "a@b.c", "template": "t"}})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "userlist.unknown", Credentials: userlistTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "userlist.push_company", Credentials: userlistTestCredentials,
		Input: map[string]any{"identifier": "acme"}})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadRequest)
	if strings.Contains(err.Error(), "userlist-secret") || !strings.Contains(err.Error(), "[REDACTED]") {
		t.Fatalf("secret leaked: %v", err)
	}

	limited := newUserlistTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"error":"slow down"}`))
	})
	_, err = limited.Execute(context.Background(), contract.ExecuteRequest{ActionID: "userlist.push_company", Credentials: userlistTestCredentials,
		Input: map[string]any{"identifier": "acme"}})
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)
}
