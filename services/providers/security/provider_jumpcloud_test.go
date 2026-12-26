package security

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const jumpcloudTestCredentials = `{"apiKey":"secret","region":"us","orgId":"org-1"}`

func newJumpcloudTestExecutor(t *testing.T, handler http.HandlerFunc) *JumpcloudExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	return &JumpcloudExecutor{Client: server.Client(), BaseURL: server.URL}
}

func TestJumpcloudActions(t *testing.T) {
	t.Parallel()

	executor := newJumpcloudTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if got := r.Header.Get("x-api-key"); got != "secret" {
			t.Errorf("x-api-key = %q", got)
		}
		if got := r.Header.Get("x-org-id"); got != "org-1" {
			t.Errorf("x-org-id = %q", got)
		}
		switch r.URL.Path {
		case "/systemusers":
			if r.URL.Query().Get("limit") != "10" {
				t.Errorf("query = %s", r.URL.RawQuery)
			}
			_, _ = w.Write([]byte(`{"results":[{"_id":"u1"}],"totalCount":1}`))
		case "/systemusers/u1":
			_, _ = w.Write([]byte(`{"_id":"u1","username":"ada"}`))
		case "/systems":
			_, _ = w.Write([]byte(`{"results":[{"_id":"s1"}]}`))
		case "/systems/s1":
			_, _ = w.Write([]byte(`{"_id":"s1","displayName":"host"}`))
		default:
			t.Errorf("path = %s", r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
		}
	})

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "jumpcloud.list_system_users", Credentials: jumpcloudTestCredentials,
		Input: map[string]any{"limit": 10},
	})
	if err != nil || out.(map[string]any)["meta"].(map[string]any)["totalCount"] != float64(1) {
		t.Fatalf("list_system_users = %#v, %v", out, err)
	}
	out, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "jumpcloud.get_system_user", Credentials: jumpcloudTestCredentials,
		Input: map[string]any{"id": "u1"},
	})
	if err != nil || out.(map[string]any)["systemUser"].(map[string]any)["username"] != "ada" {
		t.Fatalf("get_system_user = %#v, %v", out, err)
	}
	out, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "jumpcloud.list_systems", Credentials: jumpcloudTestCredentials,
	})
	if err != nil || len(out.(map[string]any)["results"].([]any)) != 1 {
		t.Fatalf("list_systems = %#v, %v", out, err)
	}
	out, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "jumpcloud.get_system", Credentials: jumpcloudTestCredentials,
		Input: map[string]any{"id": "s1"},
	})
	if err != nil || out.(map[string]any)["system"].(map[string]any)["displayName"] != "host" {
		t.Fatalf("get_system = %#v, %v", out, err)
	}
}

func TestJumpcloudValidationCredentialAndErrors(t *testing.T) {
	t.Parallel()

	executor := newJumpcloudTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"message":"secret rate limit"}`))
	})
	for _, req := range []contract.ExecuteRequest{
		{ActionID: "jumpcloud.get_system", Credentials: jumpcloudTestCredentials},
		{ActionID: "jumpcloud.get_system_user", Credentials: jumpcloudTestCredentials, Input: map[string]any{"id": "a/b"}},
		{ActionID: "jumpcloud.list_systems", Credentials: jumpcloudTestCredentials, Input: map[string]any{"region": "mars"}},
		{ActionID: "jumpcloud.list_system_users", Credentials: jumpcloudTestCredentials, Input: map[string]any{"limit": 0}},
	} {
		_, err := executor.Execute(context.Background(), req)
		providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)
	}
	for _, credentials := range []string{"", "not json", `{"apiKey":""}`} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "jumpcloud.list_systems", Credentials: credentials,
		})
		providertest.RequireRuntimeStatus(t, err, "connection_credential_invalid", http.StatusUnprocessableEntity)
	}
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "jumpcloud.list_systems", Credentials: jumpcloudTestCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)
	if strings.Contains(err.Error(), "secret") {
		t.Fatalf("secret leaked: %v", err)
	}
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "jumpcloud.unknown", Credentials: jumpcloudTestCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, contract.ErrActionNotFound.Code, http.StatusNotFound)
}
