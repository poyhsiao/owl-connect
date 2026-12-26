package security

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const securityScorecardTestCredentials = `{"apiKey":"ssc-secret"}`

func newSecurityScorecardTestExecutor(t *testing.T, handler http.HandlerFunc) *securityScorecardExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewSecurityScorecardExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestSecurityScorecardActions(t *testing.T) {
	t.Parallel()

	cases := []struct {
		action   string
		input    map[string]any
		method   string
		wantPath string
		wantBody string
	}{
		{"securityscorecard.list_portfolios", nil, http.MethodGet, "/portfolios", ""},
		{"securityscorecard.create_portfolio", map[string]any{"name": "Main"}, http.MethodPost, "/portfolios", `{"name":"Main"}`},
		{"securityscorecard.update_portfolio", map[string]any{"portfolio_id": "p1", "name": "New"}, http.MethodPut, "/portfolios/p1", `{"name":"New"}`},
		{"securityscorecard.delete_portfolio", map[string]any{"portfolio_id": "p1"}, http.MethodDelete, "/portfolios/p1", ""},
		{"securityscorecard.list_portfolio_companies", map[string]any{"portfolio_id": "p1", "grade": "A"}, http.MethodGet, "/portfolios/p1/companies", ""},
		{"securityscorecard.add_portfolio_company", map[string]any{"portfolio_id": "p1", "domain": "Example.COM"}, http.MethodPut, "/portfolios/p1/companies/example.com", ""},
		{"securityscorecard.remove_portfolio_company", map[string]any{"portfolio_id": "p1", "domain": "example.com"}, http.MethodDelete, "/portfolios/p1/companies/example.com", ""},
		{"securityscorecard.get_company", map[string]any{"scorecard_identifier": "example.com"}, http.MethodGet, "/companies/example.com", ""},
		{"securityscorecard.get_company_factors", map[string]any{"scorecard_identifier": "example.com"}, http.MethodGet, "/companies/example.com/factors", ""},
		{"securityscorecard.get_company_score_history", map[string]any{"scorecard_identifier": "example.com"}, http.MethodGet, "/companies/example.com/history/score", ""},
	}

	for _, tc := range cases {
		executor := newSecurityScorecardTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
			if r.Method != tc.method || r.URL.Path != tc.wantPath {
				t.Errorf("request = %s %s, want %s %s", r.Method, r.URL.Path, tc.method, tc.wantPath)
			}
			if r.Header.Get("Authorization") != "Token ssc-secret" {
				t.Errorf("authorization = %s", r.Header.Get("Authorization"))
			}
			if tc.wantBody != "" {
				raw, _ := io.ReadAll(r.Body)
				if strings.TrimSpace(string(raw)) != tc.wantBody {
					t.Errorf("body = %s, want %s", raw, tc.wantBody)
				}
			}
			_, _ = w.Write([]byte(`{"entries":[]}`))
		})
		out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: tc.action, Credentials: securityScorecardTestCredentials, Input: tc.input,
		})
		if err != nil {
			t.Fatalf("%s: %v", tc.action, err)
		}
		if tc.method == http.MethodDelete && out.(map[string]any)["success"] != true {
			t.Fatalf("%s = %#v", tc.action, out)
		}
		if tc.method != http.MethodDelete && out.(map[string]any)["entries"] == nil {
			t.Fatalf("%s = %#v", tc.action, out)
		}
	}
}

func TestSecurityScorecardValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newSecurityScorecardTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusBadRequest)
		_, _ = w.Write([]byte(`{"code":"bad_request","message":"invalid ssc-secret"}`))
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "securityscorecard.list_portfolios", Credentials: `bad`,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "securityscorecard.delete_portfolio", Credentials: securityScorecardTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "securityscorecard.add_portfolio_company", Credentials: securityScorecardTestCredentials,
		Input: map[string]any{"portfolio_id": "..", "domain": "example.com"},
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "securityscorecard.list_portfolios", Credentials: securityScorecardTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrProviderRequest.Code)
	if !strings.Contains(err.Error(), "[REDACTED]") || strings.Contains(err.Error(), "ssc-secret") {
		t.Fatalf("secret leaked: %v", err)
	}

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "securityscorecard.unknown", Credentials: securityScorecardTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)
}
