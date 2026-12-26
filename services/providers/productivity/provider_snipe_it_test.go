package productivity

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const snipeItTestCredentials = `{"apiKey":"snipe-it-secret","instanceUrl":"https://snipe.example.com"}`

func newSnipeItTestExecutor(t *testing.T, handler http.HandlerFunc) *snipeItExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewSnipeItExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL+"/api/v1"
	return executor
}

func TestSnipeItActions(t *testing.T) {
	t.Parallel()

	cases := []struct {
		action   string
		input    map[string]any
		wantPath string
		wantKey  string
		response string
	}{
		{action: "snipe_it.get_current_user", wantPath: "/api/v1/users/me", wantKey: "user", response: `{"id":1,"username":"admin"}`},
		{action: "snipe_it.list_hardware", input: map[string]any{"limit": 10}, wantPath: "/api/v1/hardware", wantKey: "hardware", response: `{"total":1,"rows":[{"id":1}]}`},
		{action: "snipe_it.list_users", input: map[string]any{"username": "admin"}, wantPath: "/api/v1/users", wantKey: "users", response: `{"total":1,"rows":[{"id":1}]}`},
		{action: "snipe_it.list_companies", wantPath: "/api/v1/companies", wantKey: "companies", response: `{"total":1,"rows":[{"id":1}]}`},
		{action: "snipe_it.list_categories", wantPath: "/api/v1/categories", wantKey: "categories", response: `{"total":1,"rows":[{"id":1}]}`},
		{action: "snipe_it.list_status_labels", wantPath: "/api/v1/statuslabels", wantKey: "statusLabels", response: `{"total":1,"rows":[{"id":1}]}`},
	}

	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			t.Parallel()
			executor := newSnipeItTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path != tc.wantPath {
					t.Errorf("path = %s, want %s", r.URL.Path, tc.wantPath)
				}
				if got := r.Header.Get("Authorization"); got != "Bearer snipe-it-secret" {
					t.Errorf("authorization = %q", got)
				}
				_, _ = w.Write([]byte(tc.response))
			})
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Credentials: snipeItTestCredentials, Input: tc.input,
			})
			if err != nil {
				t.Fatalf("Execute: %v", err)
			}
			result, ok := out.(map[string]any)
			if !ok {
				t.Fatalf("output = %T, want object", out)
			}
			if _, ok := result[tc.wantKey]; !ok {
				t.Fatalf("missing %q in %#v", tc.wantKey, result)
			}
		})
	}
}

func TestSnipeItValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newSnipeItTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"status":"error","messages":["invalid snipe-it-secret"]}`))
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "snipe_it.get_current_user", Credentials: `bad`})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = NewSnipeItExecutor().Execute(context.Background(), contract.ExecuteRequest{ActionID: "snipe_it.get_current_user", Credentials: `{"apiKey":"k"}`})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "snipe_it.unknown", Credentials: snipeItTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "snipe_it.get_current_user", Credentials: snipeItTestCredentials})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
	if strings.Contains(err.Error(), "snipe-it-secret") || !strings.Contains(err.Error(), "[REDACTED]") {
		t.Fatalf("secret leaked: %v", err)
	}

	limited := newSnipeItTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"messages":"slow down"}`))
	})
	_, err = limited.Execute(context.Background(), contract.ExecuteRequest{ActionID: "snipe_it.get_current_user", Credentials: snipeItTestCredentials})
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)
}
