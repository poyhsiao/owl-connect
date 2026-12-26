package productivity

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const recruitcrmTestCredentials = `{"apiKey":"recruitcrm-secret"}`

func newRecruitcrmTestExecutor(t *testing.T, handler http.HandlerFunc) *recruitcrmExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewRecruitcrmExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestRecruitcrmActions(t *testing.T) {
	t.Parallel()

	cases := []struct {
		action string
		input  map[string]any
		path   string
		key    string
		list   bool
	}{
		{"recruitcrm.list_candidates", map[string]any{"page": 1}, "/candidates", "candidates", true},
		{"recruitcrm.get_candidate", map[string]any{"candidate": "c1"}, "/candidates/c1", "candidate", false},
		{"recruitcrm.list_contacts", nil, "/contacts", "contacts", true},
		{"recruitcrm.get_contact", map[string]any{"contact": "ct1"}, "/contacts/ct1", "contact", false},
		{"recruitcrm.list_companies", nil, "/companies", "companies", true},
		{"recruitcrm.get_company", map[string]any{"company": "co1"}, "/companies/co1", "company", false},
		{"recruitcrm.list_jobs", nil, "/jobs", "jobs", true},
		{"recruitcrm.get_job", map[string]any{"job": "j1"}, "/jobs/j1", "job", false},
	}

	for _, tc := range cases {
		executor := newRecruitcrmTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path != tc.path {
				t.Errorf("%s: path = %q, want %q", tc.action, r.URL.Path, tc.path)
			}
			if r.Header.Get("Authorization") != "Bearer recruitcrm-secret" {
				t.Errorf("%s: missing auth", tc.action)
			}
			w.Header().Set("content-type", "application/json")
			if tc.list {
				_, _ = w.Write([]byte(`{"candidates":[],"contacts":[],"companies":[],"jobs":[],"pagination":{"total":0}}`))
			} else {
				_, _ = w.Write([]byte(`{"candidate":{"id":1},"contact":{"id":1},"company":{"id":1},"job":{"id":1}}`))
			}
		})
		out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: tc.action, Credentials: recruitcrmTestCredentials, Input: tc.input,
		})
		if err != nil {
			t.Fatalf("%s: %v", tc.action, err)
		}
		if _, ok := out.(map[string]any)[tc.key]; !ok {
			t.Fatalf("%s: missing %s in %#v", tc.action, tc.key, out)
		}
	}
}

func TestRecruitcrmValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newRecruitcrmTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"message":"invalid recruitcrm-secret"}`))
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "recruitcrm.list_candidates", Credentials: `bad`})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "recruitcrm.get_candidate", Credentials: recruitcrmTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "recruitcrm.list_candidates", Credentials: recruitcrmTestCredentials})
	if err == nil || strings.Contains(err.Error(), "recruitcrm-secret") || !strings.Contains(err.Error(), "[REDACTED]") {
		t.Fatalf("expected redacted upstream error, got %v", err)
	}
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "recruitcrm.unknown", Credentials: recruitcrmTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)
}
