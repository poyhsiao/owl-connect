package marketing

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const semrushTestCredentials = `{"apiKey":"semrush-secret"}`

func newSemrushTestExecutor(t *testing.T, handler http.HandlerFunc) *semrushExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewSemrushExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestSemrushActions(t *testing.T) {
	t.Parallel()

	cases := []struct {
		action, reportType, columns, response string
		input                                 map[string]any
	}{
		{"semrush.get_domain_overview", "domain_ranks", semrushDomainRanksColumns, "Dn;Rk\r\nexample.com;42\r\n", map[string]any{"domain": "example.com", "database": "us"}},
		{"semrush.list_domain_organic_keywords", "domain_organic", semrushDomainOrganicColumns, "Ph;Po\r\nshoes;3\r\n", map[string]any{"domain": "example.com", "database": "us", "display_limit": 10}},
		{"semrush.list_organic_competitors", "domain_organic_organic", semrushOrganicCompetitorsColumns, "ERROR 50 :: NOTHING FOUND", map[string]any{"domain": "example.com", "database": "us"}},
	}
	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			t.Parallel()
			executor := newSemrushTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				if got := r.URL.Query().Get("key"); got != "semrush-secret" {
					t.Errorf("key = %q", got)
				}
				if got := r.URL.Query().Get("type"); got != tc.reportType {
					t.Errorf("type = %q, want %q", got, tc.reportType)
				}
				if got := r.URL.Query().Get("export_columns"); got != tc.columns {
					t.Errorf("export_columns = %q, want %q", got, tc.columns)
				}
				_, _ = w.Write([]byte(tc.response))
			})
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Credentials: semrushTestCredentials, Input: tc.input,
			})
			if err != nil {
				t.Fatalf("Execute: %v", err)
			}
			record := out.(map[string]any)
			if _, ok := record["rows"].([]any); !ok {
				t.Fatalf("output = %#v", out)
			}
		})
	}
}

func TestSemrushValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newSemrushTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte("semrush-secret rejected"))
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "semrush.get_domain_overview", Credentials: `bad`})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "semrush.get_domain_overview", Credentials: semrushTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "semrush.get_domain_overview", Credentials: semrushTestCredentials, Input: map[string]any{"domain": "example.com", "database": "us"}})
	if err == nil || strings.Contains(err.Error(), "semrush-secret") || !strings.Contains(err.Error(), "[REDACTED]") {
		t.Fatalf("error = %v, want redacted upstream error", err)
	}

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "semrush.unknown", Credentials: semrushTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)

	limited := newSemrushTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte("slow down"))
	})
	_, err = limited.Execute(context.Background(), contract.ExecuteRequest{ActionID: "semrush.get_domain_overview", Credentials: semrushTestCredentials, Input: map[string]any{"domain": "example.com", "database": "us"}})
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)
}
