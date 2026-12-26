package marketing

import (
	"context"
	"encoding/base64"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const partnerstackTestCredentials = `{"apiKey":"pstack-secret","publicKey":"pstack-public"}`

func newPartnerstackTestExecutor(t *testing.T, handler http.HandlerFunc) *partnerstackExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewPartnerstackExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestPartnerstackActions(t *testing.T) {
	t.Parallel()
	cases := []struct {
		action, method, path string
		input                map[string]any
		key                  string
	}{
		{"partnerstack.list_customers", http.MethodGet, "/v2/customers?limit=5", map[string]any{"limit": 5}, "customers"},
		{"partnerstack.get_customer", http.MethodGet, "/v2/customers/C1", map[string]any{"customerKey": "C1"}, "customer"},
		{"partnerstack.create_customer", http.MethodPost, "/v2/customers", map[string]any{"customerKey": "C1", "partnerKey": "P1", "email": "a@example.com"}, "customer"},
		{"partnerstack.list_deals", http.MethodGet, "/v2/deals", nil, "deals"},
		{"partnerstack.list_leads", http.MethodGet, "/v2/leads", nil, "leads"},
		{"partnerstack.list_partnerships", http.MethodGet, "/v2/partnerships", nil, "partnerships"},
		{"partnerstack.get_partnership", http.MethodGet, "/v2/partnerships/PS1", map[string]any{"uniqueIdentifier": "PS1"}, "partnership"},
	}
	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			t.Parallel()
			executor := newPartnerstackTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method != tc.method || r.URL.RequestURI() != tc.path {
					t.Errorf("request = %s %s, want %s %s", r.Method, r.URL.RequestURI(), tc.method, tc.path)
				}
				want := "Basic " + base64.StdEncoding.EncodeToString([]byte("pstack-public:pstack-secret"))
				if got := r.Header.Get("Authorization"); got != want {
					t.Errorf("authorization = %q, want %q", got, want)
				}
				_, _ = w.Write([]byte(`{"data":{"items":[],"has_more":false,"id":"1"}}`))
			})
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Credentials: partnerstackTestCredentials, Input: tc.input,
			})
			if err != nil {
				t.Fatalf("Execute: %v", err)
			}
			if _, ok := out.(map[string]any)[tc.key]; !ok {
				t.Fatalf("output = %v, want key %q", out, tc.key)
			}
		})
	}
}

func TestPartnerstackValidationAndErrors(t *testing.T) {
	t.Parallel()
	executor := newPartnerstackTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"message":"pstack-secret rejected"}`))
	})
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "partnerstack.list_customers", Credentials: `bad`})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "partnerstack.get_customer", Credentials: partnerstackTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "partnerstack.list_customers", Credentials: partnerstackTestCredentials})
	if !strings.Contains(err.Error(), "[REDACTED]") || strings.Contains(err.Error(), "pstack-secret") {
		t.Fatalf("secret leaked: %v", err)
	}
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "partnerstack.unknown", Credentials: partnerstackTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)
}
