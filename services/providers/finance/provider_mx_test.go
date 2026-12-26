package finance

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

const mxTestCredentials = `{"apiKey":"mx-secret","clientId":"mx-client"}`

func newMxTestExecutor(t *testing.T, handler http.HandlerFunc) *mxExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewMxExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	return executor
}

func TestMxActions(t *testing.T) {
	t.Parallel()

	var gotMethod, gotPath, gotAuth, gotAcceptVersion string
	var gotBody map[string]any
	executor := newMxTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		gotMethod, gotPath, gotAuth = r.Method, r.URL.Path, r.Header.Get("Authorization")
		gotAcceptVersion = r.Header.Get("accept-version")
		if r.Body != nil {
			_ = json.NewDecoder(r.Body).Decode(&gotBody)
		}
		if gotMethod == http.MethodDelete {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		if gotPath == "/users" && gotMethod == http.MethodGet {
			_, _ = io.WriteString(w, `{"users":[{"guid":"u1","email":"a@example.com"}],"pagination":{"current_page":1}}`)
			return
		}
		_, _ = io.WriteString(w, `{"user":{"guid":"u1","email":"a@example.com"}}`)
	})

	cases := []struct {
		action, method, path string
		input                map[string]any
	}{
		{"mx.list_users", http.MethodGet, "/users", map[string]any{"page": float64(1)}},
		{"mx.create_user", http.MethodPost, "/users", map[string]any{"user": map[string]any{"id": "u1", "email": "a@example.com"}}},
		{"mx.read_user", http.MethodGet, "/users/u1", map[string]any{"userIdentifier": "u1"}},
		{"mx.update_user", http.MethodPut, "/users/u1", map[string]any{"userIdentifier": "u1", "user": map[string]any{"email": "b@example.com"}}},
		{"mx.delete_user", http.MethodDelete, "/users/u1", map[string]any{"userIdentifier": "u1"}},
	}
	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			gotBody = nil
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Input: tc.input, Credentials: mxTestCredentials,
			})
			if err != nil {
				t.Fatalf("%s: %v", tc.action, err)
			}
			if gotMethod != tc.method || gotPath != tc.path || !strings.HasPrefix(gotAuth, "Basic ") || gotAcceptVersion != "v20250224" {
				t.Errorf("got %s %s auth=%q version=%q", gotMethod, gotPath, gotAuth, gotAcceptVersion)
			}
			if tc.action == "mx.list_users" && out.(map[string]any)["users"] == nil {
				t.Errorf("out=%#v", out)
			}
		})
	}
}

func TestMxErrorsAndRedaction(t *testing.T) {
	t.Parallel()

	executor := newMxTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = io.WriteString(w, `{"error":{"message":"bad mx-secret"}}`)
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "mx.create_user", Input: map[string]any{"user": map[string]any{}}, Credentials: mxTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "mx.list_users", Credentials: `{"apiKey":"mx-secret"}`,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "mx.unknown", Credentials: mxTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "mx.list_users", Credentials: mxTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, "provider_error")
	if !strings.Contains(err.Error(), "[REDACTED]") || strings.Contains(err.Error(), "mx-secret") {
		t.Fatalf("secret leaked: %v", err)
	}
}
