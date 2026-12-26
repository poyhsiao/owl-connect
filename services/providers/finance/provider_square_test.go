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

const squareTestCredentials = `{"apiKey":"square-secret"}`

func newSquareTestExecutor(t *testing.T, handler http.HandlerFunc) *squareExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewSquareExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestSquareActions(t *testing.T) {
	t.Parallel()
	cases := []struct {
		action, method, path string
		input                map[string]any
		wantBody             string
	}{
		{"square.list_locations", http.MethodGet, "/v2/locations", nil, ""},
		{"square.list_customers", http.MethodGet, "/v2/customers?cursor=c1&limit=10&sort_field=created_at", map[string]any{"cursor": "c1", "limit": 10, "sort_field": "created_at"}, ""},
		{"square.get_customer", http.MethodGet, "/v2/customers/cust1", map[string]any{"customer_id": "cust1"}, ""},
		{"square.create_customer", http.MethodPost, "/v2/customers", map[string]any{"customer": map[string]any{"given_name": "Ada"}, "idempotency_key": "k1"}, `"given_name":"Ada"`},
		{"square.update_customer", http.MethodPut, "/v2/customers/cust1", map[string]any{"customer_id": "cust1", "customer": map[string]any{"given_name": "Grace"}}, `"given_name":"Grace"`},
		{"square.search_customers", http.MethodPost, "/v2/customers/search", map[string]any{"limit": 5}, `"limit":5`},
	}
	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			t.Parallel()
			executor := newSquareTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method != tc.method || r.URL.RequestURI() != tc.path {
					t.Errorf("request = %s %s, want %s %s", r.Method, r.URL.RequestURI(), tc.method, tc.path)
				}
				if r.Header.Get("authorization") != "Bearer square-secret" || r.Header.Get("square-version") != squareAPIVersion {
					t.Errorf("headers = %v", r.Header)
				}
				if tc.wantBody != "" {
					var raw map[string]any
					_ = json.NewDecoder(r.Body).Decode(&raw)
					encoded, _ := json.Marshal(raw)
					if !strings.Contains(string(encoded), tc.wantBody) {
						t.Errorf("body = %s, want %q", encoded, tc.wantBody)
					}
				}
				_, _ = w.Write([]byte(`{"locations":[{"id":"loc1"}],"customers":[{"id":"cust1"}],"cursor":"c2","customer":{"id":"cust1"}}`))
			})
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Credentials: squareTestCredentials, Input: tc.input,
			})
			if err != nil {
				t.Fatalf("Execute: %v", err)
			}
			result, ok := out.(map[string]any)
			if !ok {
				t.Fatalf("output = %v, want object", out)
			}
			switch tc.action {
			case "square.list_locations":
				if len(result["locations"].([]any)) != 1 {
					t.Fatalf("output = %v, want one location", out)
				}
			case "square.list_customers", "square.search_customers":
				if result["nextCursor"] != "c2" {
					t.Fatalf("output = %v, want nextCursor c2", out)
				}
			default:
				if _, ok := result["customer"].(map[string]any); !ok {
					t.Fatalf("output = %v, want customer object", out)
				}
			}
		})
	}
}

func TestSquareValidationAndErrors(t *testing.T) {
	t.Parallel()
	executor := newSquareTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"errors":[{"detail":"square-secret rejected"}]}`))
	})
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "square.list_locations", Credentials: `bad`})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "square.get_customer", Credentials: squareTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "square.list_locations", Credentials: squareTestCredentials})
	if err == nil || strings.Contains(err.Error(), "square-secret") || !strings.Contains(err.Error(), "[REDACTED]") {
		t.Fatalf("expected redacted upstream error, got %v", err)
	}
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "square.unknown", Credentials: squareTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)
}
