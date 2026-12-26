package devtools

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

func TestInstatusExecutorMainActions(t *testing.T) {
	t.Parallel()
	var calls []string
	var lastBody map[string]any
	executor := NewInstatusExecutor()
	server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		calls = append(calls, r.Method+" "+r.URL.Path+"?"+r.URL.RawQuery)
		if (r.Method == http.MethodPost || r.Method == http.MethodPut) && r.Body != nil {
			lastBody = nil
			_ = json.NewDecoder(r.Body).Decode(&lastBody)
		}
		if strings.HasSuffix(r.URL.Path, "/delete") {
			_, _ = io.WriteString(w, `{"id":"d1"}`)
			return
		}
		_, _ = io.WriteString(w, `{"id":"p1","name":"Status"}`)
	})
	executor.client = server.Client()
	executor.baseURL = server.URL

	creds := `{"apiKey":"secret"}`
	cases := []struct {
		action string
		input  map[string]any
		key    string
	}{
		{"instatus.list_status_pages", map[string]any{"page": float64(2), "perPage": float64(10)}, "statusPages"},
		{"instatus.list_components", map[string]any{"pageId": "p1"}, "components"},
		{"instatus.get_component", map[string]any{"pageId": "p1", "componentId": "c1"}, "component"},
		{"instatus.create_component", map[string]any{"pageId": "p1", "name": "API", "status": "operational"}, "component"},
		{"instatus.update_component", map[string]any{"pageId": "p1", "componentId": "c1", "name": "API v2"}, "component"},
		{"instatus.delete_component", map[string]any{"pageId": "p1", "componentId": "c1"}, "deleted"},
		{"instatus.list_incidents", map[string]any{"pageId": "p1", "statuses": []any{"investigating"}}, "incidents"},
		{"instatus.get_incident", map[string]any{"pageId": "p1", "incidentId": "i1"}, "incident"},
		{"instatus.create_incident", map[string]any{"pageId": "p1", "name": "Outage", "status": "investigating"}, "incident"},
		{"instatus.update_incident", map[string]any{"pageId": "p1", "incidentId": "i1", "status": "resolved"}, "incident"},
		{"instatus.delete_incident", map[string]any{"pageId": "p1", "incidentId": "i1"}, "deleted"},
		{"instatus.get_incident_update", map[string]any{"pageId": "p1", "incidentId": "i1", "incidentUpdateId": "u1"}, "incidentUpdate"},
		{"instatus.create_incident_update", map[string]any{"pageId": "p1", "incidentId": "i1", "message": "Fixed"}, "incidentUpdate"},
		{"instatus.update_incident_update", map[string]any{"pageId": "p1", "incidentId": "i1", "incidentUpdateId": "u1", "message": "Fixed"}, "incidentUpdate"},
		{"instatus.delete_incident_update", map[string]any{"pageId": "p1", "incidentId": "i1", "incidentUpdateId": "u1"}, "deleted"},
	}
	for _, test := range cases {
		out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: test.action, Input: test.input, Credentials: creds,
		})
		if err != nil {
			t.Fatalf("%s: %v", test.action, err)
		}
		if result, ok := out.(map[string]any); !ok || result[test.key] == nil {
			t.Fatalf("%s output = %#v, want key %q", test.action, out, test.key)
		}
	}
	if len(calls) != len(cases) {
		t.Fatalf("calls = %d, want %d", len(calls), len(cases))
	}
	if lastBody["message"] != "Fixed" {
		t.Fatalf("body = %#v", lastBody)
	}
}

func TestInstatusExecutorValidationAndCredentialErrors(t *testing.T) {
	t.Parallel()
	executor := NewInstatusExecutor()
	executor.client = providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected upstream call: %s", r.URL.Path)
	}).Client()

	for _, credentials := range []string{"", "not-json", `{}`} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID:    "instatus.get_component",
			Input:       map[string]any{"pageId": "p1", "componentId": "c1"},
			Credentials: credentials,
		})
		providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
	}
	for _, input := range []map[string]any{
		{"componentId": "c1"},
		{"pageId": "p1"},
	} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "instatus.get_component", Input: input, Credentials: `{"apiKey":"secret"}`,
		})
		providertest.AssertRuntimeCode(t, err, "invalid_input")
	}
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "instatus.unknown", Credentials: `{"apiKey":"secret"}`,
	})
	providertest.AssertRuntimeCode(t, err, "action_not_found")
}

func TestInstatusExecutorUpstreamErrorsRedactKey(t *testing.T) {
	t.Parallel()
	executor := NewInstatusExecutor()
	executor.client = providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = io.WriteString(w, `{"error":{"message":"bad key secret"}}`)
	}).Client()

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "instatus.list_status_pages", Credentials: `{"apiKey":"secret"}`,
	})
	providertest.AssertRuntimeCode(t, err, "provider_error")
	if strings.Contains(err.Error(), "secret") {
		t.Fatalf("secret leaked in error: %v", err)
	}
}
