package productivity

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const repairshoprTestCredentials = `{"apiKey":"repair-secret","subdomain":"acme"}`

func newRepairshoprTestExecutor(t *testing.T, handler http.HandlerFunc) *repairshoprExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewRepairshoprExecutor()
	executor.client, executor.baseURL, executor.hostSuffix = server.Client(), server.URL, ""
	return executor
}

func TestRepairshoprActions(t *testing.T) {
	t.Parallel()

	cases := []struct {
		action    string
		input     map[string]any
		wantPath  string
		wantQuery map[string]string
	}{
		{action: "repairshopr.get_current_user", wantPath: "/me"},
		{action: "repairshopr.list_customers", input: map[string]any{"email": "ada@example.com", "page": float64(2)}, wantPath: "/customers", wantQuery: map[string]string{"email": "ada@example.com", "page": "2"}},
		{action: "repairshopr.get_customer", input: map[string]any{"id": float64(12)}, wantPath: "/customers/12"},
		{action: "repairshopr.list_tickets", input: map[string]any{"status": "open", "mine": true}, wantPath: "/tickets", wantQuery: map[string]string{"status": "open", "mine": "true"}},
		{action: "repairshopr.get_ticket", input: map[string]any{"id": float64(9)}, wantPath: "/tickets/9"},
	}

	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			t.Parallel()
			executor := newRepairshoprTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method != http.MethodGet || r.URL.Path != tc.wantPath {
					t.Errorf("request = %s %s, want GET %s", r.Method, r.URL.Path, tc.wantPath)
				}
				if got := r.Header.Get("Authorization"); got != "repair-secret" {
					t.Errorf("authorization = %q", got)
				}
				for key, want := range tc.wantQuery {
					if got := r.URL.Query().Get(key); got != want {
						t.Errorf("query[%s] = %q, want %q", key, got, want)
					}
				}
				_, _ = w.Write([]byte(`{"id":1}`))
			})
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Credentials: repairshoprTestCredentials, Input: tc.input,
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

func TestRepairshoprValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newRepairshoprTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"message":"repair-secret rejected"}`))
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "repairshopr.get_current_user", Credentials: "bad"})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "repairshopr.get_current_user", Credentials: `{"apiKey":"a","subdomain":"bad!"}`})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "repairshopr.get_customer", Credentials: repairshoprTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "repairshopr.get_current_user", Credentials: repairshoprTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrProviderRequest.Code)
	if !strings.Contains(err.Error(), "[REDACTED]") || strings.Contains(err.Error(), "repair-secret") {
		t.Fatalf("secret leaked: %v", err)
	}

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "repairshopr.unknown", Credentials: repairshoprTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)
}
