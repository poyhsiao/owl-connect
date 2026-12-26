package finance

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const paddleTestCredentials = `{"apiKey":"paddle-secret"}`

func newPaddleTestExecutor(t *testing.T, handler http.HandlerFunc) *paddleExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewPaddleExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestPaddleActions(t *testing.T) {
	t.Parallel()

	cases := []struct {
		action     string
		input      map[string]any
		wantMethod string
		wantPath   string
		wantQuery  string
		wantBody   map[string]any
	}{
		{action: "paddle.list_products", input: map[string]any{"perPage": 5, "ids": []any{"prod_1", "prod_2"}, "skipCount": true}, wantPath: "/products", wantQuery: "id=prod_1%2Cprod_2&per_page=5"},
		{action: "paddle.get_product", input: map[string]any{"id": "prod_1"}, wantPath: "/products/prod_1"},
		{action: "paddle.create_product", input: map[string]any{"name": "Pro"}, wantMethod: http.MethodPost, wantPath: "/products", wantBody: map[string]any{"name": "Pro"}},
		{action: "paddle.update_product", input: map[string]any{"id": "prod_1", "name": "Pro 2"}, wantMethod: http.MethodPatch, wantPath: "/products/prod_1", wantBody: map[string]any{"name": "Pro 2"}},
		{action: "paddle.list_prices", input: map[string]any{"productIds": []any{"prod_1"}}, wantPath: "/prices", wantQuery: "product_id=prod_1"},
		{action: "paddle.get_price", input: map[string]any{"id": "pri_1"}, wantPath: "/prices/pri_1"},
		{action: "paddle.create_price", input: map[string]any{"product_id": "prod_1", "description": "Monthly", "unit_price": map[string]any{"amount": "1000", "currency_code": "USD"}}, wantMethod: http.MethodPost, wantPath: "/prices"},
		{action: "paddle.update_price", input: map[string]any{"id": "pri_1", "description": "Yearly"}, wantMethod: http.MethodPatch, wantPath: "/prices/pri_1", wantBody: map[string]any{"description": "Yearly"}},
		{action: "paddle.list_customers", input: map[string]any{"emails": []any{"a@example.com"}}, wantPath: "/customers", wantQuery: "email=a%40example.com"},
		{action: "paddle.get_customer", input: map[string]any{"id": "ctm_1"}, wantPath: "/customers/ctm_1"},
		{action: "paddle.create_customer", input: map[string]any{"email": "a@example.com"}, wantMethod: http.MethodPost, wantPath: "/customers", wantBody: map[string]any{"email": "a@example.com"}},
		{action: "paddle.update_customer", input: map[string]any{"id": "ctm_1", "name": "Ada"}, wantMethod: http.MethodPatch, wantPath: "/customers/ctm_1", wantBody: map[string]any{"name": "Ada"}},
	}

	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			t.Parallel()
			executor := newPaddleTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				method := tc.wantMethod
				if method == "" {
					method = http.MethodGet
				}
				if r.Method != method || r.URL.Path != tc.wantPath {
					t.Errorf("request = %s %s, want %s %s", r.Method, r.URL.Path, method, tc.wantPath)
				}
				if got := r.Header.Get("Authorization"); got != "Bearer paddle-secret" {
					t.Errorf("authorization = %q", got)
				}
				if tc.wantQuery != "" && r.URL.RawQuery != tc.wantQuery {
					t.Errorf("query = %q, want %q", r.URL.RawQuery, tc.wantQuery)
				}
				if r.URL.Path == "/products" && r.URL.Query().Get("per_page") == "5" && r.Header.Get("Skip-Count") != "true" {
					t.Errorf("missing Skip-Count header")
				}
				if tc.wantBody != nil {
					var body map[string]any
					if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
						t.Errorf("decode body: %v", err)
					}
					for key, want := range tc.wantBody {
						if body[key] != want {
							t.Errorf("body[%s] = %v, want %v", key, body[key], want)
						}
					}
					if _, ok := body["id"]; ok {
						t.Errorf("body must omit id")
					}
				}
				_, _ = w.Write([]byte(`{"data":{"id":"1"},"meta":{"request_id":"r1"}}`))
			})
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Credentials: paddleTestCredentials, Input: tc.input,
			})
			if err != nil {
				t.Fatalf("Execute: %v", err)
			}
			if _, ok := out.(map[string]any); !ok {
				t.Fatalf("output = %T, want object", out)
			}
		})
	}
}

func TestPaddleValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newPaddleTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"error":{"message":"paddle-secret rejected"}}`))
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "paddle.list_products", Credentials: `bad`})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "paddle.get_product", Credentials: paddleTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "paddle.create_customer", Credentials: paddleTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "paddle.list_products", Credentials: paddleTestCredentials})
	if !strings.Contains(err.Error(), "[REDACTED]") || strings.Contains(err.Error(), "paddle-secret") {
		t.Fatalf("secret leaked: %v", err)
	}

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "paddle.unknown", Credentials: paddleTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)

	limited := newPaddleTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"error":{"message":"slow down"}}`))
	})
	_, err = limited.Execute(context.Background(), contract.ExecuteRequest{ActionID: "paddle.list_products", Credentials: paddleTestCredentials})
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)
}
