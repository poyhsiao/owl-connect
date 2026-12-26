package productivity

import (
	"context"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

func TestHrPartnerActionsAndValidation(t *testing.T) {
	t.Parallel()
	const secret = "hrp-key"
	seen := map[string]url.Values{}
	server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		if got := r.Header.Get("X-API-Key"); got != secret {
			t.Errorf("x-api-key = %q", got)
		}
		seen[r.URL.Path] = r.URL.Query()
		switch {
		case r.URL.Path == "/company", strings.HasPrefix(r.URL.Path, "/employee/"),
			strings.HasPrefix(r.URL.Path, "/job/"), strings.HasPrefix(r.URL.Path, "/applicant/"),
			strings.HasPrefix(r.URL.Path, "/application/"):
			_, _ = w.Write([]byte(`{"id":"1","name":"Acme"}`))
		default:
			_, _ = w.Write([]byte(`[{"id":"1"}]`))
		}
	})
	executor := NewHrPartnerExecutor()
	executor.baseURL = server.URL
	creds := `{"apiKey":"` + secret + `"}`

	cases := []struct {
		action, key string
		input       map[string]any
	}{
		{"get_company", "company", map[string]any{"custom_fields": "true"}},
		{"list_employees", "employees", map[string]any{"active": "true"}},
		{"get_employee", "employee", map[string]any{"employee_code": "E1"}},
		{"list_lookups", "lookups", map[string]any{"lookup_name": "departments"}},
		{"list_job_listings", "jobs", map[string]any{}},
		{"get_job_listing", "job", map[string]any{"job_id": "J1"}},
		{"list_applicants", "applicants", map[string]any{}},
		{"get_applicant", "applicant", map[string]any{"applicant_id": "A1"}},
		{"list_applications", "applications", map[string]any{"job_id": "J1", "stage": "interview"}},
		{"get_application", "application", map[string]any{"application_id": 12}},
	}
	for _, tc := range cases {
		out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "hr_partner." + tc.action, Credentials: creds, Input: tc.input,
		})
		if err != nil {
			t.Fatalf("%s: %v", tc.action, err)
		}
		if _, ok := out.(map[string]any)[tc.key]; !ok {
			t.Errorf("%s missing %s", tc.action, tc.key)
		}
	}
	if seen["/company"].Get("custom_fields") != "true" || seen["/applications/J1"].Get("stage") != "interview" {
		t.Fatalf("query = %v", seen)
	}
	for _, tc := range []struct {
		action string
		input  map[string]any
	}{
		{"get_employee", map[string]any{}},
		{"list_lookups", map[string]any{}},
		{"get_application", map[string]any{"application_id": 0}},
		{"list_applications", map[string]any{}},
	} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "hr_partner." + tc.action, Credentials: creds, Input: tc.input,
		})
		providertest.AssertRuntimeCode(t, err, "invalid_input")
	}
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "hr_partner.get_company"})
	providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "hr_partner.unknown", Credentials: creds})
	providertest.AssertRuntimeCode(t, err, "action_not_found")
}

func TestHrPartnerErrorRedaction(t *testing.T) {
	t.Parallel()
	const secret = "hrp-echo-key"
	server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"error":"Bad ` + secret + `"}`))
	})
	executor := NewHrPartnerExecutor()
	executor.baseURL = server.URL
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "hr_partner.get_company", Credentials: `{"apiKey":"` + secret + `"}`,
	})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
	if strings.Contains(err.Error(), secret) {
		t.Fatalf("secret leaked: %v", err)
	}
}
