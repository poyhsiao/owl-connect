package devtools

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const statuspalTestCredentials = `{"apiKey":"statuspal-secret"}`

func newStatuspalTestExecutor(t *testing.T, handler http.HandlerFunc) *statuspalExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewStatuspalExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestStatuspalActions(t *testing.T) {
	t.Parallel()
	cases := []struct {
		action, path string
		input        map[string]any
		response     string
	}{
		{"statuspal.get_status_page_status", "/status_pages/acme/status", map[string]any{"subdomain": "acme"}, `{"status_page":{"name":"Acme"}}`},
		{"statuspal.get_status_page_summary", "/status_pages/acme/summary", map[string]any{"subdomain": "acme"}, `{"status_page":{"name":"Acme"},"services":[],"incidents":[],"maintenances":[]}`},
		{"statuspal.list_services", "/status_pages/acme/services", map[string]any{"subdomain": "acme"}, `[{"id":1,"name":"API"}]`},
		{"statuspal.get_service", "/status_pages/acme/services/1", map[string]any{"subdomain": "acme", "serviceId": 1}, `{"id":1,"name":"API"}`},
		{"statuspal.list_incidents", "/status_pages/acme/incidents?limit=5", map[string]any{"subdomain": "acme", "limit": 5}, `[{"id":2,"title":"Outage"}]`},
		{"statuspal.get_incident", "/status_pages/acme/incidents/2", map[string]any{"subdomain": "acme", "incidentId": 2}, `{"id":2,"title":"Outage"}`},
	}
	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			t.Parallel()
			executor := newStatuspalTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method != http.MethodGet || r.URL.RequestURI() != tc.path {
					t.Errorf("request = %s %s, want GET %s", r.Method, r.URL.RequestURI(), tc.path)
				}
				if strings.Contains(tc.action, "services") {
					if r.Header.Get("authorization") != "statuspal-secret" {
						t.Errorf("authorization = %q", r.Header.Get("authorization"))
					}
				}
				_, _ = w.Write([]byte(tc.response))
			})
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Credentials: statuspalTestCredentials, Input: tc.input,
			})
			if err != nil {
				t.Fatalf("Execute: %v", err)
			}
			if out == nil {
				t.Fatalf("output = nil")
			}
		})
	}
}

func TestStatuspalValidationAndErrors(t *testing.T) {
	t.Parallel()
	executor := newStatuspalTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"message":"statuspal-secret rejected"}`))
	})
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "statuspal.list_services", Credentials: `bad`})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "statuspal.get_service", Credentials: statuspalTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "statuspal.list_services", Credentials: statuspalTestCredentials, Input: map[string]any{"subdomain": "acme"}})
	if err == nil || strings.Contains(err.Error(), "statuspal-secret") || !strings.Contains(err.Error(), "[REDACTED]") {
		t.Fatalf("expected redacted upstream error, got %v", err)
	}
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "statuspal.unknown", Credentials: statuspalTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)
}
