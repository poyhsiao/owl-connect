package devtools

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const motherDuckTestCredentials = `{"apiKey":"md-secret"}`

func newMotherDuckTestExecutor(t *testing.T, handler http.HandlerFunc) *motherDuckExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewMotherDuckExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	return executor
}

func TestMotherDuckActions(t *testing.T) {
	t.Parallel()

	var gotMethod, gotPath, gotAuth string
	var gotBody map[string]any
	executor := newMotherDuckTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		gotMethod, gotPath, gotAuth = r.Method, r.URL.Path, r.Header.Get("Authorization")
		if r.Body != nil {
			_ = json.NewDecoder(r.Body).Decode(&gotBody)
		}
		switch {
		case strings.HasSuffix(r.URL.Path, "/tokens") && r.Method == http.MethodGet:
			_, _ = io.WriteString(w, `{"tokens":[{"id":"t1","name":"tok"}]}`)
		case strings.HasSuffix(r.URL.Path, "/tokens") && r.Method == http.MethodPost:
			_, _ = io.WriteString(w, `{"id":"t2","name":"new"}`)
		case r.URL.Path == "/v1/active_accounts":
			_, _ = io.WriteString(w, `{"accounts":[{"username":"alice"}]}`)
		default:
			_, _ = io.WriteString(w, `{"username":"alice"}`)
		}
	})

	cases := []struct {
		action, method, path string
		input                map[string]any
	}{
		{"mother_duck.list_active_accounts", http.MethodGet, "/v1/active_accounts", map[string]any{}},
		{"mother_duck.create_user", http.MethodPost, "/v1/users", map[string]any{"username": "alice"}},
		{"mother_duck.delete_user", http.MethodDelete, "/v1/users/alice", map[string]any{"username": "alice"}},
		{"mother_duck.list_tokens", http.MethodGet, "/v1/users/alice/tokens", map[string]any{"username": "alice"}},
		{"mother_duck.create_token", http.MethodPost, "/v1/users/alice/tokens", map[string]any{"username": "alice", "name": "new"}},
		{"mother_duck.delete_token", http.MethodDelete, "/v1/users/alice/tokens/t1", map[string]any{"username": "alice", "token_id": "t1"}},
		{"mother_duck.get_user_duckling_config", http.MethodGet, "/v1/users/alice/instances", map[string]any{"username": "alice"}},
		{"mother_duck.set_user_duckling_config", http.MethodPut, "/v1/users/alice/instances", map[string]any{"username": "alice", "config": map[string]any{"size": "S"}}},
	}
	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			gotBody = nil
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Input: tc.input, Credentials: motherDuckTestCredentials,
			})
			if err != nil {
				t.Fatalf("%s: %v", tc.action, err)
			}
			if gotMethod != tc.method || gotPath != tc.path || gotAuth != "Bearer md-secret" {
				t.Errorf("got %s %s auth=%q, want %s %s", gotMethod, gotPath, gotAuth, tc.method, tc.path)
			}
			if out == nil {
				t.Errorf("%s returned nil", tc.action)
			}
		})
	}
}

func TestMotherDuckErrorsAndRedaction(t *testing.T) {
	t.Parallel()

	executor := newMotherDuckTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = io.WriteString(w, `{"message":"bad md-secret"}`)
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "mother_duck.create_user", Input: map[string]any{}, Credentials: motherDuckTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "mother_duck.list_active_accounts", Credentials: `not-json`,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "mother_duck.unknown", Credentials: motherDuckTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "mother_duck.list_active_accounts", Credentials: motherDuckTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, "provider_error")
	if !strings.Contains(err.Error(), "[REDACTED]") || strings.Contains(err.Error(), "md-secret") {
		t.Fatalf("secret leaked: %v", err)
	}
}
