package productivity

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

func freshteamTestExecutor(t *testing.T, handler http.HandlerFunc) *freshteamExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewFreshteamExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	executor.overrideBaseURL = true

	return executor
}

func freshteamExecute(executor *freshteamExecutor, action string, input map[string]any, credentials string) (any, error) {
	return executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    action,
		Input:       input,
		Credentials: credentials,
	})
}

func TestFreshteamListEmployees(t *testing.T) {
	t.Parallel()
	var path, authorization string
	var query map[string][]string
	executor := freshteamTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		path, authorization, query = r.URL.Path, r.Header.Get("Authorization"), r.URL.Query()
		w.Header().Set("total-pages", "3")
		w.Header().Set("total-objects", "60")
		_, _ = io.WriteString(w, `{"employees":[{"id":1,"first_name":"Ada"}]}`)
	})

	out, err := freshteamExecute(executor, "freshteam.list_employees", map[string]any{
		"firstName": "Ada", "departmentId": float64(4), "draft": false,
	}, `{"apiKey":"secret","domain":"acme"}`)
	if err != nil {
		t.Fatalf("execute: %v", err)
	}
	if path != "/api/employees" || authorization != "Bearer secret" {
		t.Fatalf("request = %s %q", path, authorization)
	}
	if query["first_name"][0] != "Ada" || query["department"][0] != "4" || query["draft"][0] != "false" || query["page"][0] != "1" {
		t.Fatalf("query = %#v", query)
	}
	pagination := out.(map[string]any)["pagination"].(map[string]any)
	if pagination["totalPages"] != 3 || pagination["hasMore"] != true || pagination["nextPage"] != 2 {
		t.Fatalf("pagination = %#v", pagination)
	}
	if out.(map[string]any)["employees"].([]any)[0].(map[string]any)["first_name"] != "Ada" {
		t.Fatalf("output = %#v", out)
	}
}

func TestFreshteamGetAndListActions(t *testing.T) {
	t.Parallel()
	var path string
	executor := freshteamTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		path = r.URL.Path
		_, _ = io.WriteString(w, `{"id":7,"name":"Engineer","employees":[],"employee_fields":[],"job_postings":[],"job_posting_fields":[],"applicant_fields":[],"candidate_sources":[],"candidate_source_categories":[]}`)
	})

	out, err := freshteamExecute(executor, "freshteam.get_job_posting", map[string]any{"jobPostingId": float64(7)}, `{"apiKey":"secret","domain":"acme"}`)
	if err != nil || path != "/api/job_postings/7" || out.(map[string]any)["jobPosting"].(map[string]any)["name"] != "Engineer" {
		t.Fatalf("get_job_posting: path=%s out=%#v err=%v", path, out, err)
	}
	for _, test := range []struct {
		action string
		input  map[string]any
		want   string
	}{
		{"freshteam.get_employee", map[string]any{"employeeId": float64(1)}, "/api/employees/1"},
		{"freshteam.list_employee_fields", nil, "/api/employee_fields"},
		{"freshteam.list_job_postings", nil, "/api/job_postings"},
		{"freshteam.list_job_posting_fields", nil, "/api/job_posting_fields"},
		{"freshteam.list_applicant_fields", map[string]any{"jobPostingId": float64(7)}, "/api/job_postings/7/applicant_fields"},
		{"freshteam.list_candidate_sources", nil, "/api/candidate_sources"},
		{"freshteam.list_candidate_source_categories", nil, "/api/candidate_source_categories"},
	} {
		if _, err := freshteamExecute(executor, test.action, test.input, `{"apiKey":"secret","domain":"acme"}`); err != nil {
			t.Errorf("%s: %v", test.action, err)
		}
		if path != test.want {
			t.Errorf("%s: path = %s, want %s", test.action, path, test.want)
		}
	}
}

func TestFreshteamValidationAndErrors(t *testing.T) {
	t.Parallel()
	executor := freshteamTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected upstream call")
	})
	for _, test := range []struct {
		action string
		input  map[string]any
	}{
		{"freshteam.get_employee", nil},
		{"freshteam.get_job_posting", nil},
		{"freshteam.list_applicant_fields", nil},
	} {
		_, err := freshteamExecute(executor, test.action, test.input, `{"apiKey":"secret","domain":"acme"}`)
		providertest.AssertRuntimeCode(t, err, "invalid_input")
	}
	_, err := freshteamExecute(executor, "freshteam.unknown", nil, `{"apiKey":"secret","domain":"acme"}`)
	providertest.AssertRuntimeCode(t, err, "action_not_found")
	for _, credentials := range []string{`{}`, `{"apiKey":"secret"}`} {
		_, err := freshteamExecute(executor, "freshteam.list_employees", nil, credentials)
		providertest.RequireRuntimeStatus(t, err, "connection_credential_invalid", http.StatusUnprocessableEntity)
	}

	for _, test := range []struct {
		status int
		body   string
		code   string
	}{
		{http.StatusTooManyRequests, `{"message":"slow down"}`, "rate_limited"},
		{http.StatusUnauthorized, `{"message":"bad secret"}`, "provider_error"},
		{http.StatusNotFound, `{"message":"missing employee"}`, "invalid_input"},
		{http.StatusOK, `not json`, "provider_error"},
	} {
		executor := freshteamTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(test.status)
			_, _ = io.WriteString(w, test.body)
		})
		_, err := freshteamExecute(executor, "freshteam.get_employee", map[string]any{"employeeId": float64(1)}, `{"apiKey":"secret","domain":"acme"}`)
		providertest.AssertRuntimeCode(t, err, test.code)
		if err != nil && strings.Contains(err.Error(), "secret") {
			t.Fatalf("secret leaked: %v", err)
		}
	}
}
