package marketing

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const theirstackTestCredentials = `{"apiKey":"theirstack-secret"}`

func newTheirStackTestExecutor(t *testing.T, handler http.HandlerFunc) *theirstackExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewTheirStackExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestTheirStackActions(t *testing.T) {
	t.Parallel()

	cases := []struct {
		action     string
		input      map[string]any
		wantMethod string
		wantPath   string
		wantKey    string
	}{
		{action: "theirstack.get_credit_balance", wantPath: "/v0/billing/credit-balance"},
		{action: "theirstack.search_jobs", input: map[string]any{"posted_at_max_age_days": float64(7)}, wantMethod: http.MethodPost, wantPath: "/v1/jobs/search", wantKey: "jobs"},
		{action: "theirstack.search_companies", input: map[string]any{"limit": float64(10)}, wantMethod: http.MethodPost, wantPath: "/v1/companies/search", wantKey: "companies"},
		{action: "theirstack.list_technographics", input: map[string]any{"company_domain": "example.com"}, wantMethod: http.MethodPost, wantPath: "/v1/companies/technologies", wantKey: "technologies"},
	}

	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			t.Parallel()
			method := tc.wantMethod
			if method == "" {
				method = http.MethodGet
			}
			executor := newTheirStackTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method != method || r.URL.Path != tc.wantPath {
					t.Errorf("request = %s %s, want %s %s", r.Method, r.URL.Path, method, tc.wantPath)
				}
				if got := r.Header.Get("Authorization"); got != "Bearer theirstack-secret" {
					t.Errorf("authorization = %q", got)
				}
				if tc.wantKey == "" {
					_, _ = w.Write([]byte(`{"api_credits":100}`))
					return
				}
				_, _ = w.Write([]byte(`{"data":[{"id":1}],"metadata":{"total_results":1}}`))
			})
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Credentials: theirstackTestCredentials, Input: tc.input,
			})
			if err != nil {
				t.Fatalf("Execute: %v", err)
			}
			record, ok := out.(map[string]any)
			if !ok {
				t.Fatalf("output = %T, want object", out)
			}
			if tc.wantKey != "" {
				if items, ok := record[tc.wantKey].([]any); !ok || len(items) != 1 {
					t.Errorf("%s = %v", tc.wantKey, record[tc.wantKey])
				}
			}
		})
	}
}

func TestTheirStackValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newTheirStackTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"detail":"theirstack-secret rejected"}`))
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "theirstack.get_credit_balance", Credentials: "bad"})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "theirstack.search_jobs", Credentials: theirstackTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "theirstack.list_technographics", Credentials: theirstackTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "theirstack.get_credit_balance", Credentials: theirstackTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrProviderRequest.Code)
	if !strings.Contains(err.Error(), "[REDACTED]") || strings.Contains(err.Error(), "theirstack-secret") {
		t.Fatalf("secret leaked: %v", err)
	}

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "theirstack.unknown", Credentials: theirstackTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)
}
