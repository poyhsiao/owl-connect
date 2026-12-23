package ai

import (
	"context"
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const anthropicAdminTestCredentials = `{"apiKey":"admin-secret"}`

func newAnthropicAdminTestExecutor(t *testing.T, handler http.HandlerFunc) *anthropicAdminExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	return &anthropicAdminExecutor{client: server.Client(), baseURL: server.URL}
}

func TestAnthropicAdminGetOrganization(t *testing.T) {
	t.Parallel()

	var gotKey, gotVersion string
	executor := newAnthropicAdminTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.URL.Path != "/v1/organizations/me" {
			t.Errorf("request = %s %s", r.Method, r.URL.Path)
		}
		gotKey, gotVersion = r.Header.Get("x-api-key"), r.Header.Get("anthropic-version")
		_, _ = io.WriteString(w, `{"id":"org_1","type":"organization","name":"Owl"}`)
	})

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "anthropic_admin.get_organization",
		Credentials: anthropicAdminTestCredentials,
	})
	if err != nil {
		t.Fatalf("get_organization: %v", err)
	}
	if gotKey != "admin-secret" || gotVersion != anthropicAdminAPIVersion {
		t.Fatalf("headers = key %q, version %q", gotKey, gotVersion)
	}
	if out.(map[string]any)["name"] != "Owl" {
		t.Fatalf("payload = %#v", out)
	}
}

func TestAnthropicAdminListUsers(t *testing.T) {
	t.Parallel()

	var gotQuery url.Values
	executor := newAnthropicAdminTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/organizations/users" {
			t.Errorf("path = %q", r.URL.Path)
		}
		gotQuery = r.URL.Query()
		_, _ = io.WriteString(w, `{"data":[{"id":"user_1","email":"a@b.c"}],"has_more":false,"first_id":"user_1","last_id":"user_1"}`)
	})

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "anthropic_admin.list_users",
		Credentials: anthropicAdminTestCredentials,
		Input:       map[string]any{"before_id": "b", "after_id": "a", "limit": float64(10)},
	})
	if err != nil {
		t.Fatalf("list_users: %v", err)
	}
	for name, want := range map[string]string{"before_id": "b", "after_id": "a", "limit": "10"} {
		if got := gotQuery.Get(name); got != want {
			t.Errorf("query %s = %q, want %q", name, got, want)
		}
	}
	data := out.(map[string]any)["data"].([]any)
	if data[0].(map[string]any)["id"] != "user_1" {
		t.Fatalf("payload = %#v", out)
	}
}

func TestAnthropicAdminListAPIKeysFiltersWorkspace(t *testing.T) {
	t.Parallel()

	var gotQuery url.Values
	executor := newAnthropicAdminTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		gotQuery = r.URL.Query()
		_, _ = io.WriteString(w, `{"data":[]}`)
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "anthropic_admin.list_api_keys",
		Credentials: anthropicAdminTestCredentials,
		Input:       map[string]any{"workspace_id": "wrkspc_1"},
	})
	if err != nil {
		t.Fatalf("list_api_keys: %v", err)
	}
	if got := gotQuery.Get("workspace_id"); got != "wrkspc_1" {
		t.Fatalf("workspace_id query = %q", got)
	}
}

func TestAnthropicAdminListWorkspaceMembers(t *testing.T) {
	t.Parallel()

	var gotQuery url.Values
	executor := newAnthropicAdminTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/organizations/workspaces/wrkspc_1/members" {
			t.Errorf("path = %q", r.URL.Path)
		}
		gotQuery = r.URL.Query()
		_, _ = io.WriteString(w, `{"data":[]}`)
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "anthropic_admin.list_workspace_members",
		Credentials: anthropicAdminTestCredentials,
		Input:       map[string]any{"workspace_id": "wrkspc_1", "limit": float64(2)},
	})
	if err != nil {
		t.Fatalf("list_workspace_members: %v", err)
	}
	if _, present := gotQuery["workspace_id"]; present {
		t.Errorf("workspace_id must be removed from the query: %v", gotQuery)
	}
	if got := gotQuery.Get("limit"); got != "2" {
		t.Errorf("limit = %q", got)
	}
}

func TestAnthropicAdminListWorkspaceMembersRequiresWorkspaceID(t *testing.T) {
	t.Parallel()

	executor := newAnthropicAdminTestExecutor(t, func(http.ResponseWriter, *http.Request) {
		t.Error("invalid input must not reach the upstream")
	})
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "anthropic_admin.list_workspace_members",
		Credentials: anthropicAdminTestCredentials,
		Input:       map[string]any{},
	})
	providertest.RequireRuntimeStatus(t, err, "invalid_input", http.StatusUnprocessableEntity)
}

func TestAnthropicAdminUpstreamErrors(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name       string
		status     int
		payload    string
		wantCode   string
		wantStatus int
	}{
		{"rate limited", http.StatusTooManyRequests, `{"error":{"message":"slow down"}}`, "rate_limited", http.StatusTooManyRequests},
		{"unauthorized", http.StatusUnauthorized, `{"error":{"message":"bad key admin-secret"}}`, "provider_error", http.StatusBadGateway},
		{"bad request", http.StatusBadRequest, `{"message":"bad input"}`, "provider_error", http.StatusBadRequest},
		{"server error", http.StatusInternalServerError, ``, "provider_error", http.StatusBadGateway},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			executor := newAnthropicAdminTestExecutor(t, func(w http.ResponseWriter, _ *http.Request) {
				w.WriteHeader(test.status)
				_, _ = io.WriteString(w, test.payload)
			})
			_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID:    "anthropic_admin.get_organization",
				Credentials: anthropicAdminTestCredentials,
			})
			providertest.RequireRuntimeStatus(t, err, test.wantCode, test.wantStatus)
			if err != nil && strings.Contains(err.Error(), "admin-secret") {
				t.Errorf("error %q leaks the api key", err)
			}
		})
	}
}

func TestAnthropicAdminInvalidResponse(t *testing.T) {
	t.Parallel()

	executor := newAnthropicAdminTestExecutor(t, func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, `not json`)
	})
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "anthropic_admin.get_organization",
		Credentials: anthropicAdminTestCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
}

func TestAnthropicAdminCredentialErrors(t *testing.T) {
	t.Parallel()

	executor := newAnthropicAdminTestExecutor(t, func(http.ResponseWriter, *http.Request) {
		t.Error("credential failures must not reach the upstream")
	})

	for _, credentials := range []string{"", "not json", `{"apiKey":""}`} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID:    "anthropic_admin.get_organization",
			Credentials: credentials,
		})
		providertest.RequireRuntimeStatus(t, err, "connection_credential_invalid", http.StatusUnprocessableEntity)
	}
}
