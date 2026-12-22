package productivity

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const acculynxTestCredentials = `{"apiKey":"test-key"}`

func newAccuLynxTestExecutor(t *testing.T, handler http.HandlerFunc) *acculynxExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewAccuLynxExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	return executor
}

func TestAccuLynxActions(t *testing.T) {
	t.Parallel()

	var gotAuth string
	var gotQuery url.Values
	var putBody map[string]any
	executor := newAccuLynxTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		gotAuth = r.Header.Get("Authorization")
		gotQuery = r.URL.Query()
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/api/v2/company-settings":
			_, _ = w.Write([]byte(`{"id":"c1","name":"Company","hasInsurance":true,"timeZoneInfo":{"name":"UTC"}}`))
		case r.Method == http.MethodGet && r.URL.Path == "/api/v2/contacts/contact-types":
			_, _ = w.Write([]byte(`{"count":1,"pageSize":10,"pageStartIndex":0,"items":[{"id":"t1","name":"Customer","isDefault":true}]}`))
		case r.Method == http.MethodPost && r.URL.Path == "/api/v2/contacts":
			_, _ = w.Write([]byte(`{"id":"ct1","_link":"https://api.acculynx.com/api/v2/contacts/ct1"}`))
		case r.Method == http.MethodGet && r.URL.Path == "/api/v2/jobs/j1/initial-appointment":
			_, _ = w.Write([]byte(`{"_link":"https://api.acculynx.com/api/v2/jobs/j1/initial-appointment","startDate":"2026-01-01"}`))
		case r.Method == http.MethodPut && r.URL.Path == "/api/v2/jobs/j1/initial-appointment":
			raw, _ := io.ReadAll(r.Body)
			_ = json.Unmarshal(raw, &putBody)
			w.WriteHeader(http.StatusNoContent)
		default:
			t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
		}
	})

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "acculynx.get_company_settings",
		Credentials: acculynxTestCredentials,
	})
	if err != nil {
		t.Fatalf("get_company_settings: %v", err)
	}
	if out.(map[string]any)["name"] != "Company" || gotAuth != "Bearer test-key" {
		t.Fatalf("out = %#v auth = %q", out, gotAuth)
	}

	out, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "acculynx.list_contact_types",
		Input:       map[string]any{"pageSize": float64(10), "pageStartIndex": float64(0)},
		Credentials: acculynxTestCredentials,
	})
	if err != nil {
		t.Fatalf("list_contact_types: %v", err)
	}
	collection := out.(map[string]any)
	contactType := collection["items"].([]any)[0].(map[string]any)
	if collection["count"] != 1 || contactType["isDefault"] != true {
		t.Fatalf("collection = %#v", collection)
	}
	if gotQuery.Get("pageSize") != "10" || gotQuery.Get("pageStartIndex") != "0" {
		t.Fatalf("query = %#v", gotQuery)
	}

	out, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "acculynx.create_contact",
		Input:       map[string]any{"contactTypeIds": []any{"t1"}},
		Credentials: acculynxTestCredentials,
	})
	if err != nil {
		t.Fatalf("create_contact: %v", err)
	}
	contact := out.(map[string]any)["contact"].(map[string]any)
	if contact["id"] != "ct1" {
		t.Fatalf("contact = %#v", contact)
	}

	out, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "acculynx.get_initial_appointment",
		Input:       map[string]any{"jobId": "j1"},
		Credentials: acculynxTestCredentials,
	})
	if err != nil {
		t.Fatalf("get_initial_appointment: %v", err)
	}
	appointment := out.(map[string]any)["initialAppointment"].(map[string]any)
	if appointment["startDate"] != "2026-01-01" || appointment["notes"] != nil {
		t.Fatalf("appointment = %#v", appointment)
	}

	out, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "acculynx.upsert_initial_appointment",
		Input:       map[string]any{"jobId": "j1", "startDate": "2026-02-01T10:00:00Z", "notes": "note"},
		Credentials: acculynxTestCredentials,
	})
	if err != nil {
		t.Fatalf("upsert_initial_appointment: %v", err)
	}
	if putBody["startDate"] != "2026-02-01T10:00:00Z" || putBody["notes"] != "note" {
		t.Fatalf("put body = %#v", putBody)
	}
	if out.(map[string]any)["initialAppointment"].(map[string]any)["notes"] != "note" {
		t.Fatalf("out = %#v", out)
	}
}

func TestAccuLynxInvalidInput(t *testing.T) {
	t.Parallel()

	executor := newAccuLynxTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected request %s", r.URL.Path)
	})
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "acculynx.list_calendar_appointments",
		Input:       map[string]any{"startDate": "2026-01-01", "endDate": "2026-01-02"},
		Credentials: acculynxTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, "invalid_input")
}

func TestAccuLynxUpstreamErrors(t *testing.T) {
	t.Parallel()

	executor := newAccuLynxTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = w.Write([]byte(`{"title":"boom"}`))
	})
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "acculynx.get_company_settings",
		Credentials: acculynxTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, "provider_error")

	executor = newAccuLynxTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"detail":"slow down"}`))
	})
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "acculynx.get_company_settings",
		Credentials: acculynxTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, "rate_limited")
}

func TestAccuLynxCredentialErrors(t *testing.T) {
	t.Parallel()

	executor := newAccuLynxTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected request %s", r.URL.Path)
	})
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "acculynx.get_company_settings",
		Credentials: `{}`,
	})
	providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "acculynx.unknown",
		Credentials: acculynxTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, "action_not_found")
}
