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

func newQuadernoTestExecutor(t *testing.T, handler http.HandlerFunc) (*quadernoExecutor, string) {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewQuadernoExecutor()
	executor.client, executor.authBaseURL, executor.baseURL = server.Client(), server.URL+"/api", server.URL+"/api"
	return executor, `{"apiKey":"quaderno-secret","accountUrl":"` + server.URL + `/api"}`
}

func TestQuadernoActions(t *testing.T) {
	t.Parallel()

	cases := []struct {
		action     string
		input      map[string]any
		wantMethod string
		wantPath   string
	}{
		{action: "quaderno.get_account", wantPath: "/api/authorization"},
		{action: "quaderno.list_contacts", wantPath: "/api/contacts"},
		{action: "quaderno.get_contact", input: map[string]any{"id": 11}, wantPath: "/api/contacts/11"},
		{action: "quaderno.create_contact", input: map[string]any{"contact": map[string]any{"first_name": "Ada"}}, wantMethod: http.MethodPost, wantPath: "/api/contacts"},
		{action: "quaderno.update_contact", input: map[string]any{"id": 11, "contact": map[string]any{"first_name": "Ada"}}, wantMethod: http.MethodPut, wantPath: "/api/contacts/11"},
		{action: "quaderno.delete_contact", input: map[string]any{"id": 11}, wantMethod: http.MethodDelete, wantPath: "/api/contacts/11"},
		{action: "quaderno.list_products", wantPath: "/api/items"},
		{action: "quaderno.get_product", input: map[string]any{"id": 22}, wantPath: "/api/items/22"},
		{action: "quaderno.create_product", input: map[string]any{"product": map[string]any{"name": "Book"}}, wantMethod: http.MethodPost, wantPath: "/api/items"},
		{action: "quaderno.update_product", input: map[string]any{"id": 22, "product": map[string]any{"name": "Book"}}, wantMethod: http.MethodPut, wantPath: "/api/items/22"},
		{action: "quaderno.delete_product", input: map[string]any{"id": 22}, wantMethod: http.MethodDelete, wantPath: "/api/items/22"},
		{action: "quaderno.calculate_tax_rate", input: map[string]any{"country": "US"}, wantPath: "/api/tax_rates/calculate"},
	}

	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			t.Parallel()
			method := tc.wantMethod
			if method == "" {
				method = http.MethodGet
			}
			executor, credentials := newQuadernoTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method != method || r.URL.Path != tc.wantPath {
					t.Errorf("request = %s %s, want %s %s", r.Method, r.URL.Path, method, tc.wantPath)
				}
				if got := r.Header.Get("Authorization"); !strings.HasPrefix(got, "Basic ") {
					t.Errorf("authorization = %q", got)
				}
				if tc.wantPath == "/api/authorization" {
					_, _ = w.Write([]byte(`{"identity":{"id":"1","name":"Acme","email":"a@b.com","href":"https://acme.quadernoapp.com/api"}}`))
					return
				}
				if method == http.MethodDelete {
					w.WriteHeader(http.StatusNoContent)
					return
				}
				if method == http.MethodGet && (tc.wantPath == "/api/contacts" || tc.wantPath == "/api/items") {
					w.Header().Set("Link", `<https://acme.quadernoapp.com/api/contacts?page=2>; rel="next"`)
					w.Header().Set("X-RateLimit-Limit", "100")
					_, _ = w.Write([]byte(`[{"id":1,"first_name":"Ada","name":"Book"}]`))
					return
				}
				if tc.wantPath == "/api/tax_rates/calculate" {
					var query map[string]any
					_ = json.NewDecoder(r.Body).Decode(&query)
					_, _ = w.Write([]byte(`{"name":"VAT","rate":21,"country":"US"}`))
					return
				}
				_, _ = w.Write([]byte(`{"id":1,"first_name":"Ada","name":"Book"}`))
			})
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Credentials: credentials, Input: tc.input,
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

func TestQuadernoValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor, credentials := newQuadernoTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"message":"quaderno-secret rejected"}`))
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "quaderno.get_account", Credentials: `bad`})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	originalBase := executor.baseURL
	executor.baseURL = ""
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "quaderno.list_contacts", Credentials: `{"apiKey":"quaderno-secret"}`})
	executor.baseURL = originalBase
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "quaderno.get_contact", Credentials: credentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "quaderno.get_account", Credentials: credentials})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
	if !strings.Contains(err.Error(), "[REDACTED]") || strings.Contains(err.Error(), "quaderno-secret") {
		t.Fatalf("secret leaked: %v", err)
	}

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "quaderno.unknown", Credentials: credentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)

	limited, limitedCredentials := newQuadernoTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"message":"slow down"}`))
	})
	_, err = limited.Execute(context.Background(), contract.ExecuteRequest{ActionID: "quaderno.get_account", Credentials: limitedCredentials})
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)
}
