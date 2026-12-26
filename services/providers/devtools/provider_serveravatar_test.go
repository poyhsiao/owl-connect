package devtools

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const serveravatarTestCredentials = `{"apiKey":"serveravatar-secret"}`

func newServeravatarTestExecutor(t *testing.T, handler http.HandlerFunc) *serveravatarExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewServeravatarExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestServeravatarActions(t *testing.T) {
	t.Parallel()

	cases := []struct {
		action   string
		input    map[string]any
		wantPath string
		wantRaw  string
	}{
		{"serveravatar.list_organizations", nil, "/organizations", ""},
		{"serveravatar.get_organization", map[string]any{"organizationId": 12}, "/organizations/12", ""},
		{"serveravatar.list_servers", map[string]any{"organizationId": 12, "page": 2}, "/organizations/12/servers", "page=2&pagination=1"},
		{"serveravatar.list_applications", map[string]any{"organizationId": 12}, "/organizations/12/applications", ""},
		{"serveravatar.list_databases", map[string]any{"organizationId": 12, "search": "main"}, "/organizations/12/databases", "pagination=1&search=main"},
	}

	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			t.Parallel()
			executor := newServeravatarTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method != http.MethodGet || r.URL.Path != tc.wantPath {
					t.Errorf("request = %s %s, want GET %s", r.Method, r.URL.Path, tc.wantPath)
				}
				if got := r.Header.Get("Authorization"); got != "Bearer serveravatar-secret" {
					t.Errorf("authorization = %q", got)
				}
				if tc.wantRaw != "" && r.URL.RawQuery != tc.wantRaw {
					t.Errorf("query = %q, want %q", r.URL.RawQuery, tc.wantRaw)
				}
				_, _ = w.Write([]byte(`{"organizations":[]}`))
			})
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Credentials: serveravatarTestCredentials, Input: tc.input,
			})
			if err != nil {
				t.Fatalf("Execute: %v", err)
			}
			if _, ok := out.(map[string]any); !ok {
				t.Fatalf("output = %T, want object", out)
			}
		})
	}
}

func TestServeravatarValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newServeravatarTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"message":"serveravatar-secret rejected"}`))
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "serveravatar.list_organizations", Credentials: `bad`})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "serveravatar.get_organization", Credentials: serveravatarTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "serveravatar.list_servers", Credentials: serveravatarTestCredentials, Input: map[string]any{"organizationId": 0}})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "serveravatar.list_organizations", Credentials: serveravatarTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrProviderRequest.Code)
	if !strings.Contains(err.Error(), "[REDACTED]") || strings.Contains(err.Error(), "serveravatar-secret") {
		t.Fatalf("secret leaked: %v", err)
	}

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "serveravatar.unknown", Credentials: serveravatarTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)

	limited := newServeravatarTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"message":"slow down"}`))
	})
	_, err = limited.Execute(context.Background(), contract.ExecuteRequest{ActionID: "serveravatar.list_organizations", Credentials: serveravatarTestCredentials})
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)
}
