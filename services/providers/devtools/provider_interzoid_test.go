package devtools

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

func TestInterzoidExecutorActions(t *testing.T) {
	t.Parallel()
	var calls []string
	executor := NewInterzoidExecutor()
	server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		calls = append(calls, r.URL.Path+"?"+r.URL.RawQuery)
		_, _ = io.WriteString(w, `{"Code":"Success","Credits":10,"SimKey":"key","Score":95,"Standard":"ACME","Email":"a@b.com"}`)
	})
	executor.client = server.Client()
	executor.baseURL = server.URL

	creds := `{"apiKey":"secret"}`
	for _, test := range []struct {
		action string
		input  map[string]any
	}{
		{"interzoid.get_company_match_key", map[string]any{"company": "Acme", "algorithm": "basic"}},
		{"interzoid.get_full_name_match_key", map[string]any{"fullName": "Jane Doe"}},
		{"interzoid.get_full_name_match_score", map[string]any{"fullName1": "Jane Doe", "fullName2": "J. Doe"}},
		{"interzoid.standardize_organization_name", map[string]any{"organization": "Acme Inc"}},
		{"interzoid.get_email_info", map[string]any{"email": "a@b.com"}},
		{"interzoid.get_ip_profile", map[string]any{"ip": "8.8.8.8"}},
		{"interzoid.get_remaining_credits", map[string]any{}},
	} {
		if _, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: test.action, Input: test.input, Credentials: creds,
		}); err != nil {
			t.Fatalf("%s: %v", test.action, err)
		}
	}
	if len(calls) != 7 || !strings.Contains(calls[0], "license=secret") {
		t.Fatalf("calls = %#v", calls)
	}
}

func TestInterzoidExecutorValidationAndCredentialErrors(t *testing.T) {
	t.Parallel()
	executor := NewInterzoidExecutor()
	executor.client = providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected upstream call")
	}).Client()

	for _, credentials := range []string{"", "not-json", `{}`} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "interzoid.get_remaining_credits", Credentials: credentials,
		})
		providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
	}
	for _, test := range []struct {
		action string
		input  map[string]any
	}{
		{"interzoid.get_company_match_key", map[string]any{"company": "Acme"}},
		{"interzoid.get_full_name_match_key", map[string]any{}},
		{"interzoid.get_email_info", map[string]any{"email": ""}},
		{"interzoid.unknown", map[string]any{}},
	} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: test.action, Input: test.input, Credentials: `{"apiKey":"secret"}`,
		})
		if strings.HasSuffix(test.action, "unknown") {
			providertest.AssertRuntimeCode(t, err, "action_not_found")
		} else {
			providertest.AssertRuntimeCode(t, err, "invalid_input")
		}
	}
}

func TestInterzoidExecutorUpstreamErrorsRedactKey(t *testing.T) {
	t.Parallel()
	executor := NewInterzoidExecutor()
	server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = io.WriteString(w, `{"Code":"InvalidLicense","Message":"invalid license secret"}`)
	})
	executor.client = server.Client()
	executor.baseURL = server.URL

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "interzoid.get_remaining_credits", Credentials: `{"apiKey":"secret"}`,
	})
	providertest.AssertRuntimeCode(t, err, "provider_error")
	if strings.Contains(err.Error(), "secret") {
		t.Fatalf("secret leaked: %v", err)
	}
}
