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

const workosTestCredentials = `{"apiKey":"workos-secret"}`

func newWorkosTestExecutor(t *testing.T, handler http.HandlerFunc) *workosExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewWorkosExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestWorkosActions(t *testing.T) {
	t.Parallel()
	var gotMethod, gotPath, gotAuth, gotBody string
	executor := newWorkosTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		gotMethod, gotPath, gotAuth = r.Method, r.URL.Path, r.Header.Get("Authorization")
		raw, _ := io.ReadAll(r.Body)
		gotBody = string(raw)
		switch {
		case r.URL.Path == "/user_management/users" && r.Method == http.MethodGet:
			_, _ = w.Write([]byte(`{"data":[{"id":"u1"}],"list_metadata":{"after":"a"}}`))
		case r.URL.Path == "/user_management/users" && r.Method == http.MethodPost:
			_, _ = w.Write([]byte(`{"user":{"id":"u2","email":"a@example.com"}}`))
		case r.URL.Path == "/user_management/users/u1":
			if r.Method == http.MethodGet {
				_, _ = w.Write([]byte(`{"user":{"id":"u1"}}`))
				return
			}
			_, _ = w.Write([]byte(`{"user":{"id":"u1","first_name":"Ada"}}`))
		case r.URL.Path == "/organizations" && r.Method == http.MethodGet:
			_, _ = w.Write([]byte(`{"data":[{"id":"o1"}]}`))
		case r.URL.Path == "/organizations" && r.Method == http.MethodPost:
			_, _ = w.Write([]byte(`{"organization":{"id":"o2"}}`))
		case r.URL.Path == "/organizations/o1":
			_, _ = w.Write([]byte(`{"organization":{"id":"o1"}}`))
		case r.URL.Path == "/user_management/organization_memberships" && r.Method == http.MethodGet:
			_, _ = w.Write([]byte(`{"data":[{"id":"m1"}]}`))
		case r.URL.Path == "/user_management/organization_memberships" && r.Method == http.MethodPost:
			_, _ = w.Write([]byte(`{"organization_membership":{"id":"m2"}}`))
		case strings.HasSuffix(r.URL.Path, "/deactivate") || strings.HasSuffix(r.URL.Path, "/reactivate"):
			_, _ = w.Write([]byte(`{"organization_membership":{"id":"m1","status":"active"}}`))
		case strings.HasPrefix(r.URL.Path, "/user_management/organization_memberships/"):
			_, _ = w.Write([]byte(`{"organization_membership":{"id":"m1"}}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	})

	checks := []struct {
		action, method, path, body string
		input                      map[string]any
	}{
		{"workos.list_users", http.MethodGet, "/user_management/users", "", map[string]any{"email": "a@example.com", "limit": float64(5)}},
		{"workos.get_user", http.MethodGet, "/user_management/users/u1", "", map[string]any{"id": "u1"}},
		{"workos.create_user", http.MethodPost, "/user_management/users", `"email":"a@example.com"`, map[string]any{"email": "a@example.com"}},
		{"workos.update_user", http.MethodPut, "/user_management/users/u1", `"first_name":"Ada"`, map[string]any{"id": "u1", "first_name": "Ada"}},
		{"workos.list_organizations", http.MethodGet, "/organizations", "", map[string]any{}},
		{"workos.get_organization", http.MethodGet, "/organizations/o1", "", map[string]any{"id": "o1"}},
		{"workos.create_organization", http.MethodPost, "/organizations", `"name":"Acme"`, map[string]any{"name": "Acme"}},
		{"workos.update_organization", http.MethodPut, "/organizations/o1", `"name":"Acme"`, map[string]any{"id": "o1", "name": "Acme"}},
		{"workos.list_organization_memberships", http.MethodGet, "/user_management/organization_memberships", "", map[string]any{}},
		{"workos.get_organization_membership", http.MethodGet, "/user_management/organization_memberships/m1", "", map[string]any{"id": "m1"}},
		{"workos.create_organization_membership", http.MethodPost, "/user_management/organization_memberships", `"user_id":"u1"`, map[string]any{"user_id": "u1", "organization_id": "o1"}},
		{"workos.update_organization_membership", http.MethodPut, "/user_management/organization_memberships/m1", `"role_slug":"admin"`, map[string]any{"id": "m1", "role_slug": "admin"}},
		{"workos.deactivate_organization_membership", http.MethodPut, "/user_management/organization_memberships/m1/deactivate", "", map[string]any{"id": "m1"}},
		{"workos.reactivate_organization_membership", http.MethodPut, "/user_management/organization_memberships/m1/reactivate", "", map[string]any{"id": "m1"}},
	}
	for _, check := range checks {
		out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: check.action, Input: check.input, Credentials: workosTestCredentials,
		})
		if err != nil {
			t.Fatalf("%s: %v", check.action, err)
		}
		if gotMethod != check.method || gotPath != check.path || gotAuth != "Bearer workos-secret" ||
			(check.body != "" && !strings.Contains(gotBody, check.body)) || out == nil {
			t.Fatalf("%s: method=%s path=%s auth=%s body=%s out=%#v", check.action, gotMethod, gotPath, gotAuth, gotBody, out)
		}
	}
}

func TestWorkosValidationAndErrors(t *testing.T) {
	t.Parallel()
	executor := newWorkosTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"error":{"message":"invalid key workos-secret"}}`))
	})

	for _, action := range []string{"workos.get_user", "workos.update_organization", "workos.deactivate_organization_membership"} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: action, Credentials: workosTestCredentials,
		})
		providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)
	}
	for _, action := range []string{"workos.create_user", "workos.create_organization", "workos.create_organization_membership"} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: action, Credentials: workosTestCredentials,
		})
		providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)
	}
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "workos.list_users", Credentials: workosTestCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
	if strings.Contains(err.Error(), "workos-secret") || !strings.Contains(err.Error(), "[REDACTED]") {
		t.Fatalf("secret leaked: %v", err)
	}
	for _, credentials := range []string{"", "not-json", `{"apiKey":" "}`} {
		_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "workos.list_users", Credentials: credentials,
		})
		providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)
	}
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "workos.unknown", Credentials: workosTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)
}
