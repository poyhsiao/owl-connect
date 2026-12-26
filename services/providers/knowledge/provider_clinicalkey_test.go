package knowledge

import (
	"context"
	"io"
	"net/http"
	"net/url"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const clinicalKeyTestCredentials = `{"apiKey":"test-key","requestorId":"req-1","customerId":"cust-1"}`

func newClinicalKeyTestExecutor(t *testing.T, handler http.HandlerFunc) *clinicalKeyExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewClinicalKeyExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	return executor
}

func TestClinicalKeyGetUsageReport(t *testing.T) {
	t.Parallel()

	var gotPath string
	var gotQuery url.Values
	executor := newClinicalKeyTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		gotPath, gotQuery = r.URL.EscapedPath(), r.URL.Query()
		_, _ = io.WriteString(w, `{"Report_Header":{"Report_Name":"PR"}}`)
	})

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "clinicalkey.get_usage_report",
		Input: map[string]any{
			"reportId":    "PR_P1",
			"beginDate":   "2024-01-01",
			"endDate":     "2024-01-31",
			"dataTypes":   []any{"Book", "Journal"},
			"granularity": "Month",
		},
		Credentials: clinicalKeyTestCredentials,
	})
	if err != nil {
		t.Fatalf("get_usage_report: %v", err)
	}
	if gotPath != "/reports/pr_p1" {
		t.Errorf("path = %q", gotPath)
	}
	for name, want := range map[string]string{
		"requestor_id": "req-1",
		"customer_id":  "cust-1",
		"api_key":      "test-key",
		"platform":     "ck",
		"begin_date":   "2024-01-01",
		"end_date":     "2024-01-31",
		"data_type":    "Book|Journal",
		"granularity":  "Month",
	} {
		if got := gotQuery.Get(name); got != want {
			t.Errorf("query %s = %q, want %q", name, got, want)
		}
	}
	if out.(map[string]any)["report"].(map[string]any)["Report_Header"] == nil {
		t.Fatalf("payload = %#v", out)
	}
}

func TestClinicalKeyGetServiceStatus(t *testing.T) {
	t.Parallel()

	var gotPath string
	executor := newClinicalKeyTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		_, _ = io.WriteString(w, `[{"Service":"ClinicalKey","Status":"OK"}]`)
	})

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "clinicalkey.get_service_status",
		Credentials: clinicalKeyTestCredentials,
	})
	if err != nil {
		t.Fatalf("get_service_status: %v", err)
	}
	if gotPath != "/status" {
		t.Errorf("path = %q", gotPath)
	}
	status, ok := out.(map[string]any)["status"].([]any)
	if !ok || len(status) != 1 || status[0].(map[string]any)["Status"] != "OK" {
		t.Fatalf("status = %#v", out)
	}
}

func TestClinicalKeyServiceStatusInvalidShape(t *testing.T) {
	t.Parallel()

	executor := newClinicalKeyTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, `{"Status":"OK"}`)
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "clinicalkey.get_service_status",
		Credentials: clinicalKeyTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, "provider_error")
}

func TestClinicalKeyListReports(t *testing.T) {
	t.Parallel()

	executor := newClinicalKeyTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/reports" {
			t.Errorf("path = %q", r.URL.Path)
		}
		_, _ = io.WriteString(w, `[{"Report_Id":"PR"},{"Report_Id":"TR"}]`)
	})

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "clinicalkey.list_reports",
		Credentials: clinicalKeyTestCredentials,
	})
	if err != nil {
		t.Fatalf("list_reports: %v", err)
	}
	if reports := out.(map[string]any)["reports"].([]any); len(reports) != 2 {
		t.Fatalf("reports = %#v", reports)
	}
}

func TestClinicalKeyInputErrors(t *testing.T) {
	t.Parallel()

	executor := newClinicalKeyTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected request %s", r.URL.Path)
	})

	for _, test := range []struct {
		name  string
		input map[string]any
	}{
		{"missing report", map[string]any{"beginDate": "2024-01-01", "endDate": "2024-01-31"}},
		{"missing dates", map[string]any{"reportId": "PR"}},
		{"reversed dates", map[string]any{"reportId": "PR", "beginDate": "2024-02-01", "endDate": "2024-01-31"}},
		{"invalid begin date", map[string]any{"reportId": "PR", "beginDate": "2024-13-01", "endDate": "2024-01-31"}},
		{"invalid end date", map[string]any{"reportId": "PR", "beginDate": "2024-01-01", "endDate": "Jan 31, 2024"}},
		{"invalid granularity", map[string]any{"reportId": "PR", "beginDate": "2024-01-01", "endDate": "2024-01-31", "granularity": "Day"}},
		{"granularity not string", map[string]any{"reportId": "PR", "beginDate": "2024-01-01", "endDate": "2024-01-31", "granularity": float64(1)}},
		{"data type with separator", map[string]any{"reportId": "PR", "beginDate": "2024-01-01", "endDate": "2024-01-31", "dataTypes": []any{"Book|Journal"}}},
		{"empty data types", map[string]any{"reportId": "PR", "beginDate": "2024-01-01", "endDate": "2024-01-31", "dataTypes": []any{}}},
		{"filter not array", map[string]any{"reportId": "PR", "beginDate": "2024-01-01", "endDate": "2024-01-31", "dataTypes": "Book"}},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: "clinicalkey.get_usage_report", Input: test.input, Credentials: clinicalKeyTestCredentials,
			})
			providertest.RequireRuntimeStatus(t, err, "invalid_input", http.StatusUnprocessableEntity)
		})
	}
}

func TestClinicalKeyUpstreamError(t *testing.T) {
	t.Parallel()

	executor := newClinicalKeyTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = io.WriteString(w, `{"Message":"boom test-key"}`)
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "clinicalkey.get_service_status",
		Credentials: clinicalKeyTestCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
	if got := err.Error(); got != "boom [REDACTED]" {
		t.Fatalf("message = %q", got)
	}
}

func TestClinicalKeyCredentialErrors(t *testing.T) {
	t.Parallel()

	executor := newClinicalKeyTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected request %s", r.URL.Path)
	})

	for _, credentials := range []string{"", "not json", `{"apiKey":" "}`, `{"apiKey":"k","requestorId":"r"}`, `{"apiKey":"k","requestorId":" ","customerId":"c"}`} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "clinicalkey.list_reports", Credentials: credentials,
		})
		providertest.RequireRuntimeStatus(t, err, "connection_credential_invalid", http.StatusUnprocessableEntity)
	}
}

func TestClinicalKeyUnknownAction(t *testing.T) {
	t.Parallel()

	executor := NewClinicalKeyExecutor()
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "clinicalkey.nope"})
	providertest.AssertRuntimeCode(t, err, "action_not_found")
}
