package devtools

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const statuspageTestCredentials = `{"apiKey":"statuspage-secret"}`

func newStatuspageTestExecutor(t *testing.T, handler http.HandlerFunc) *statuspageExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewStatuspageExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestStatuspageActions(t *testing.T) {
	t.Parallel()
	cases := []struct {
		action, method, path string
		input                map[string]any
		response             string
	}{
		{"statuspage.list_pages", http.MethodGet, "/pages", nil, `[{"id":"p1","name":"Main"}]`},
		{"statuspage.get_page", http.MethodGet, "/pages/p1", map[string]any{"pageId": "p1"}, `{"id":"p1","name":"Main"}`},
		{"statuspage.list_components", http.MethodGet, "/pages/p1/components", map[string]any{"pageId": "p1"}, `[{"id":"c1","name":"API","status":"operational"}]`},
		{"statuspage.create_component", http.MethodPost, "/pages/p1/components", map[string]any{"pageId": "p1", "component": map[string]any{"name": "API"}}, `{"id":"c1","name":"API","status":"operational"}`},
		{"statuspage.update_component", http.MethodPatch, "/pages/p1/components/c1", map[string]any{"pageId": "p1", "componentId": "c1", "component": map[string]any{"status": "degraded"}}, `{"id":"c1","status":"degraded"}`},
		{"statuspage.delete_component", http.MethodDelete, "/pages/p1/components/c1", map[string]any{"pageId": "p1", "componentId": "c1"}, ``},
		{"statuspage.list_incidents", http.MethodGet, "/pages/p1/incidents?limit=2", map[string]any{"pageId": "p1", "limit": 2}, `[{"id":"i1","name":"Outage","status":"resolved"}]`},
		{"statuspage.get_incident", http.MethodGet, "/pages/p1/incidents/i1", map[string]any{"pageId": "p1", "incidentId": "i1"}, `{"id":"i1","name":"Outage"}`},
		{"statuspage.create_incident", http.MethodPost, "/pages/p1/incidents", map[string]any{"pageId": "p1", "incident": map[string]any{"name": "Outage"}}, `{"id":"i1","name":"Outage"}`},
		{"statuspage.update_incident", http.MethodPatch, "/pages/p1/incidents/i1", map[string]any{"pageId": "p1", "incidentId": "i1", "incident": map[string]any{"status": "resolved"}}, `{"id":"i1","status":"resolved"}`},
		{"statuspage.delete_incident", http.MethodDelete, "/pages/p1/incidents/i1", map[string]any{"pageId": "p1", "incidentId": "i1"}, ``},
		{"statuspage.list_events", http.MethodGet, "/pages/p1/page_access_events", map[string]any{"pageId": "p1"}, `[{"id":"e1","type":"access"}]`},
		{"statuspage.get_automation_email", http.MethodGet, "/pages/p1/automation_email", map[string]any{"pageId": "p1"}, `{"automation_email":"ops@example.com"}`},
	}
	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			t.Parallel()
			executor := newStatuspageTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method != tc.method || r.URL.RequestURI() != tc.path {
					t.Errorf("request = %s %s, want %s %s", r.Method, r.URL.RequestURI(), tc.method, tc.path)
				}
				if r.Header.Get("authorization") != "OAuth statuspage-secret" {
					t.Errorf("authorization = %q", r.Header.Get("authorization"))
				}
				_, _ = w.Write([]byte(tc.response))
			})
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Credentials: statuspageTestCredentials, Input: tc.input,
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

func TestStatuspageValidationAndErrors(t *testing.T) {
	t.Parallel()
	executor := newStatuspageTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"error":"statuspage-secret rejected"}`))
	})
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "statuspage.list_pages", Credentials: `bad`})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "statuspage.get_page", Credentials: statuspageTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "statuspage.list_pages", Credentials: statuspageTestCredentials})
	if err == nil || strings.Contains(err.Error(), "statuspage-secret") || !strings.Contains(err.Error(), "[REDACTED]") {
		t.Fatalf("expected redacted upstream error, got %v", err)
	}
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "statuspage.unknown", Credentials: statuspageTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)
}
