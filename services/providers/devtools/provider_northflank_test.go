package devtools

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const northflankTestCredentials = `{"apiKey":"northflank-secret"}`

func newNorthflankTestExecutor(t *testing.T, handler http.HandlerFunc) *northflankExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewNorthflankExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestNorthflankActions(t *testing.T) {
	t.Parallel()

	cases := []struct {
		action string
		input  map[string]any
		path   string
		query  string
		output string
	}{
		{"northflank.list_projects", map[string]any{"per_page": 10, "page": 2, "cursor": "c"}, "/v1/projects", "cursor=c&page=2&per_page=10", `{"data":{"projects":[]},"pagination":{}}`},
		{"northflank.get_project", map[string]any{"projectId": "p1"}, "/v1/projects/p1", "", `{"data":{"id":"p1"}}`},
		{"northflank.list_services", map[string]any{"projectId": "p1", "per_page": 5}, "/v1/projects/p1/services", "per_page=5", `{"data":{"services":[]},"pagination":{}}`},
		{"northflank.get_service", map[string]any{"projectId": "p1", "serviceId": "web"}, "/v1/projects/p1/services/web", "", `{"data":{"id":"web"}}`},
	}

	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			called := false
			executor := newNorthflankTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				called = true
				if r.Method != http.MethodGet || r.URL.Path != tc.path || r.URL.RawQuery != tc.query {
					t.Errorf("%s %s?%s, want GET %s?%s", r.Method, r.URL.Path, r.URL.RawQuery, tc.path, tc.query)
				}
				if r.Header.Get("Authorization") != "Bearer northflank-secret" {
					t.Errorf("missing bearer auth")
				}
				w.Header().Set("Content-Type", "application/json")
				_, _ = w.Write([]byte(tc.output))
			})
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Input: tc.input, Credentials: northflankTestCredentials,
			})
			if err != nil {
				t.Fatalf("Execute: %v", err)
			}
			if !called || out == nil {
				t.Fatal("upstream not called or nil output")
			}
		})
	}
}

func TestNorthflankValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newNorthflankTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusBadRequest)
		_, _ = w.Write([]byte(`{"message":"northflank-secret rejected"}`))
	})

	for _, action := range []string{"northflank.get_project", "northflank.list_services"} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: action, Credentials: northflankTestCredentials,
		})
		providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)
	}
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "northflank.get_service", Input: map[string]any{"projectId": "p1"}, Credentials: northflankTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "northflank.list_projects", Credentials: `bad`,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "northflank.list_projects", Credentials: northflankTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, "provider_error")
	if !strings.Contains(err.Error(), "[REDACTED]") || strings.Contains(err.Error(), "northflank-secret") {
		t.Fatalf("secret leaked: %v", err)
	}

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "northflank.unknown", Credentials: northflankTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)

	limited := newNorthflankTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"message":"slow down"}`))
	})
	_, err = limited.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "northflank.list_projects", Credentials: northflankTestCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)
}
