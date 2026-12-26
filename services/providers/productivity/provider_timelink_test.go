package productivity

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const timelinkTestCredentials = `{"apiKey":"timelink-secret"}`

func newTimelinkTestExecutor(t *testing.T, handler http.HandlerFunc) *timelinkExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewTimelinkExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestTimelinkActions(t *testing.T) {
	t.Parallel()

	cases := []struct {
		action    string
		input     map[string]any
		wantPath  string
		wantQuery map[string]string
	}{
		{action: "timelink.get_client", input: map[string]any{"id": "c1"}, wantPath: "/clients/c1"},
		{action: "timelink.get_company", wantPath: "/company"},
		{action: "timelink.get_current_token", wantPath: "/token"},
		{action: "timelink.get_project", input: map[string]any{"id": "p1"}, wantPath: "/projects/p1"},
		{action: "timelink.get_service", input: map[string]any{"id": "s1"}, wantPath: "/services/s1"},
		{action: "timelink.get_time_entry", input: map[string]any{"id": "e1"}, wantPath: "/timeEntries/e1"},
		{action: "timelink.get_user", input: map[string]any{"id": "u1"}, wantPath: "/users/u1"},
		{action: "timelink.list_active_time_entries", input: map[string]any{"limit": float64(5)}, wantPath: "/timeEntries/active", wantQuery: map[string]string{"limit": "5"}},
		{action: "timelink.list_clients", input: map[string]any{"search": "Acme", "active": true}, wantPath: "/clients", wantQuery: map[string]string{"search": "Acme", "active": "true"}},
		{action: "timelink.list_projects", input: map[string]any{"clientId": "c1"}, wantPath: "/projects", wantQuery: map[string]string{"clientId": "c1"}},
		{action: "timelink.list_services", wantPath: "/services"},
		{action: "timelink.list_time_entries", input: map[string]any{"userIds": []any{"u1", "u2"}}, wantPath: "/timeEntries", wantQuery: map[string]string{"userIds": "u1"}},
		{action: "timelink.list_time_entry_required_fields", wantPath: "/timeEntries/fieldsRequired"},
		{action: "timelink.list_users", wantPath: "/users"},
	}

	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			t.Parallel()
			executor := newTimelinkTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method != http.MethodGet || r.URL.Path != tc.wantPath {
					t.Errorf("request = %s %s, want GET %s", r.Method, r.URL.Path, tc.wantPath)
				}
				if got := r.Header.Get("Authorization"); got != "Bearer timelink-secret" {
					t.Errorf("authorization = %q", got)
				}
				for key, want := range tc.wantQuery {
					if got := r.URL.Query().Get(key); got != want {
						t.Errorf("query[%s] = %q, want %q", key, got, want)
					}
				}
				if tc.action == "timelink.list_time_entry_required_fields" {
					_, _ = w.Write([]byte(`{"data":["description"]}`))
					return
				}
				if strings.HasPrefix(tc.action, "timelink.list_") {
					_, _ = w.Write([]byte(`{"data":[{"id":"1"}],"meta":{"current_page":1,"total":1,"links":[]}}`))
					return
				}
				_, _ = w.Write([]byte(`{"data":{"id":"1"}}`))
			})
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Credentials: timelinkTestCredentials, Input: tc.input,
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

func TestTimelinkValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newTimelinkTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"message":"timelink-secret rejected"}`))
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "timelink.get_company", Credentials: "bad"})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "timelink.get_client", Credentials: timelinkTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "timelink.get_company", Credentials: timelinkTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrProviderRequest.Code)
	if !strings.Contains(err.Error(), "[REDACTED]") || strings.Contains(err.Error(), "timelink-secret") {
		t.Fatalf("secret leaked: %v", err)
	}

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "timelink.unknown", Credentials: timelinkTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)
}
