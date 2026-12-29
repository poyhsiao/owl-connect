package marketing

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const peecTestCredentials = `{"apiKey":"peecsecret"}`

func newPeecTestExecutor(t *testing.T, handler http.HandlerFunc) *peecExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewPeecExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestPeecActions(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name     string
		action   string
		input    map[string]any
		method   string
		wantPath string
	}{
		{"list projects", "peec.list_projects", map[string]any{"limit": 5}, http.MethodGet, "/projects"},
		{"brands report", "peec.get_brands_report", map[string]any{"projectId": "p1"}, http.MethodPost, "/reports/brands"},
		{"domains report", "peec.get_domains_report", map[string]any{"projectId": "p1"}, http.MethodPost, "/reports/domains"},
		{"urls report", "peec.get_urls_report", map[string]any{"projectId": "p1"}, http.MethodPost, "/reports/urls"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			executor := newPeecTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method != tc.method || r.URL.Path != tc.wantPath {
					t.Errorf("request = %s %s, want %s %s", r.Method, r.URL.Path, tc.method, tc.wantPath)
				}
				if r.Header.Get("x-api-key") != "peecsecret" {
					t.Errorf("x-api-key = %q", r.Header.Get("x-api-key"))
				}
				if tc.wantPath == "/projects" {
					_, _ = w.Write([]byte(`{"data":[{"id":"p1","name":"Project","country_code":"US"}]}`))
					return
				}
				_, _ = w.Write([]byte(`{"data":[{"brand":"Acme"}]}`))
			})
			result, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Credentials: peecTestCredentials, Input: tc.input,
			})
			if err != nil {
				t.Fatalf("Execute(%s) error = %v", tc.action, err)
			}
			if tc.wantPath == "/projects" {
				projects := result.(map[string]any)["projects"].([]any)
				if projects[0].(map[string]any)["countryCode"] != "US" {
					t.Fatalf("projects = %v", projects)
				}
			} else if rows := result.(map[string]any)["rows"].([]any); len(rows) != 1 {
				t.Fatalf("rows = %v", rows)
			}
		})
	}
}

func TestPeecValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newPeecTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"message":"bad peecsecret"}`))
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "peec.list_projects", Credentials: `bad`})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "peec.unknown", Credentials: peecTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "peec.list_projects", Credentials: peecTestCredentials})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
	if !strings.Contains(err.Error(), "[REDACTED]") || strings.Contains(err.Error(), "peecsecret") {
		t.Fatalf("secret leaked: %v", err)
	}

	limited := newPeecTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"message":"slow down"}`))
	})
	_, err = limited.Execute(context.Background(), contract.ExecuteRequest{ActionID: "peec.list_projects", Credentials: peecTestCredentials})
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)
}
