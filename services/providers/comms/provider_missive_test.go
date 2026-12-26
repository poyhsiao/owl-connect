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

const missiveTestCredentials = `{"apiKey":"missive-secret"}`

func newMissiveTestExecutor(t *testing.T, handler http.HandlerFunc) *missiveExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewMissiveExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	return executor
}

func TestMissiveActions(t *testing.T) {
	t.Parallel()

	cases := []struct {
		action, path string
		input        map[string]any
	}{
		{"missive.list_users", "/v1/users", map[string]any{}},
		{"missive.list_organizations", "/v1/organizations", map[string]any{"limit": 5}},
		{"missive.list_teams", "/v1/teams", map[string]any{}},
		{"missive.list_contact_books", "/v1/contact_books", map[string]any{"offset": 2}},
		{"missive.list_contacts", "/v1/contacts", map[string]any{"search": "Ada"}},
		{"missive.get_contact", "/v1/contacts/c-1", map[string]any{"id": "c-1"}},
		{"missive.list_conversations", "/v1/conversations", map[string]any{"inbox": true}},
		{"missive.get_conversation", "/v1/conversations/v-1", map[string]any{"id": "v-1"}},
	}

	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			var gotPath, gotAuth string
			executor := newMissiveTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				gotPath, gotAuth = r.URL.Path, r.Header.Get("Authorization")
				_, _ = io.WriteString(w, `{"contacts":[{"id":"c-1"}],"conversations":[{"id":"v-1"}]}`)
			})
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Input: tc.input, Credentials: missiveTestCredentials,
			})
			if err != nil {
				t.Fatalf("%s: %v", tc.action, err)
			}
			if gotPath != tc.path || gotAuth != "Bearer missive-secret" {
				t.Errorf("request = %s auth=%q", gotPath, gotAuth)
			}
			if out == nil {
				t.Fatal("nil output")
			}
		})
	}
}

func TestMissiveValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newMissiveTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusForbidden)
		_, _ = io.WriteString(w, `{"message":"bad missive-secret"}`)
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "missive.list_conversations", Input: map[string]any{"email": "a@example.com", "domain": "example.com"}, Credentials: missiveTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "missive.get_contact", Credentials: missiveTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "missive.list_users", Credentials: `{}`,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "missive.unknown", Credentials: missiveTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "missive.list_users", Credentials: missiveTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, "provider_error")
	if !strings.Contains(err.Error(), "[REDACTED]") || strings.Contains(err.Error(), "missive-secret") {
		t.Fatalf("secret leaked: %v", err)
	}
}
