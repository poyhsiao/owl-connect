package marketing

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const peopledatalabsTestCredentials = `{"apiKey":"pdlsecret"}`

func newPeopledatalabsTestExecutor(t *testing.T, handler http.HandlerFunc) *peopledatalabsExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewPeopledatalabsExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestPeopledatalabsActions(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name     string
		action   string
		input    map[string]any
		method   string
		wantPath string
	}{
		{"enrich person", "peopledatalabs.enrich_person", map[string]any{"email": "a@b.com"}, http.MethodGet, "/v5/person/enrich"},
		{"enrich company", "peopledatalabs.enrich_company", map[string]any{"website": "acme.com"}, http.MethodGet, "/v5/company/enrich"},
		{"search people", "peopledatalabs.search_people", map[string]any{"sql": "SELECT * FROM person"}, http.MethodPost, "/v5/person/search"},
		{"search companies", "peopledatalabs.search_companies", map[string]any{"query": "acme"}, http.MethodPost, "/v5/company/search"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			executor := newPeopledatalabsTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method != tc.method || r.URL.Path != tc.wantPath {
					t.Errorf("request = %s %s, want %s %s", r.Method, r.URL.Path, tc.method, tc.wantPath)
				}
				if r.Header.Get("x-api-key") != "pdlsecret" {
					t.Errorf("x-api-key = %q", r.Header.Get("x-api-key"))
				}
				if tc.method == http.MethodGet {
					_, _ = w.Write([]byte(`{"status":200,"likelihood":9,"data":{"name":"Acme"}}`))
					return
				}
				_, _ = w.Write([]byte(`{"status":200,"total":1,"data":[{"name":"Acme"}],"scroll_token":"tok"}`))
			})
			result, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Credentials: peopledatalabsTestCredentials, Input: tc.input,
			})
			if err != nil {
				t.Fatalf("Execute(%s) error = %v", tc.action, err)
			}
			if result.(map[string]any)["status"] != float64(200) {
				t.Fatalf("result = %v", result)
			}
		})
	}
}

func TestPeopledatalabsValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newPeopledatalabsTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"error":"bad pdlsecret"}`))
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "peopledatalabs.enrich_person", Credentials: `bad`})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "peopledatalabs.enrich_person", Credentials: peopledatalabsTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "peopledatalabs.enrich_company", Credentials: peopledatalabsTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "peopledatalabs.search_people", Credentials: peopledatalabsTestCredentials, Input: map[string]any{"query": "a", "sql": "SELECT 1"}})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "peopledatalabs.unknown", Credentials: peopledatalabsTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "peopledatalabs.enrich_person", Credentials: peopledatalabsTestCredentials, Input: map[string]any{"email": "a@b.com"}})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)
	if strings.Contains(err.Error(), "pdlsecret") {
		t.Fatalf("secret leaked: %v", err)
	}

	limited := newPeopledatalabsTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusPaymentRequired)
		_, _ = w.Write([]byte(`{"error":"credits exhausted"}`))
	})
	_, err = limited.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "peopledatalabs.enrich_person", Credentials: peopledatalabsTestCredentials, Input: map[string]any{"email": "a@b.com"},
	})
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)
}
