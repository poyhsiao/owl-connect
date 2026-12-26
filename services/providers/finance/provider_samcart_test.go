package finance

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const samcartTestCredentials = `{"apiKey":"samcart-secret"}`

func newSamcartTestExecutor(t *testing.T, handler http.HandlerFunc) *samcartExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewSamcartExecutor()
	executor.baseURL = server.URL
	return executor
}

func TestSamcartActions(t *testing.T) {
	t.Parallel()

	cases := []struct {
		action    string
		input     map[string]any
		wantPath  string
		wantQuery map[string]string
		response  string
	}{
		{
			action: "samcart.list_customers", input: map[string]any{"limit": 5, "email": "a@example.com"},
			wantPath: "/customers", wantQuery: map[string]string{"limit": "5", "email": "a@example.com"},
			response: `{"data":[{"id":1}],"total":1}`,
		},
		{
			action: "samcart.get_customer", input: map[string]any{"id": 1},
			wantPath: "/customers/1", response: `{"id":1,"email":"a@example.com"}`,
		},
		{
			action: "samcart.list_products", wantPath: "/products",
			response: `{"data":[{"id":2,"name":"Course"}]}`,
		},
		{
			action: "samcart.get_order", input: map[string]any{"id": 3},
			wantPath: "/orders/3", response: `{"id":3,"total":99}`,
		},
	}

	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			t.Parallel()
			executor := newSamcartTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method != http.MethodGet || r.URL.Path != tc.wantPath || r.Header.Get("sc-api") != "samcart-secret" {
					t.Errorf("request = %s %s sc-api=%q", r.Method, r.URL.Path, r.Header.Get("sc-api"))
				}
				for key, want := range tc.wantQuery {
					if got := r.URL.Query().Get(key); got != want {
						t.Errorf("query[%s] = %q, want %q", key, got, want)
					}
				}
				_, _ = w.Write([]byte(tc.response))
			})
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Credentials: samcartTestCredentials, Input: tc.input,
			})
			if err != nil {
				t.Fatalf("Execute: %v", err)
			}
			if len(out.(map[string]any)) == 0 {
				t.Fatalf("empty result")
			}
		})
	}
}

func TestSamcartValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newSamcartTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"message":"samcart-secret throttled"}`))
	})
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "samcart.list_customers", Credentials: `bad`})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "samcart.get_product", Credentials: samcartTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "samcart.list_customers", Credentials: samcartTestCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)
	if !strings.Contains(err.Error(), "[REDACTED]") || strings.Contains(err.Error(), "samcart-secret") {
		t.Fatalf("secret leaked: %v", err)
	}

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "samcart.unknown", Credentials: samcartTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)

	invalid := newSamcartTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"unexpected":true}`))
	})
	_, err = invalid.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "samcart.list_products", Credentials: samcartTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrProviderRequest.Code)
}
