package finance

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const jumpsellerTestCredentials = `{"apiKey":"secret","login":"ada"}`

func newJumpsellerTestExecutor(t *testing.T, handler http.HandlerFunc) *JumpsellerExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	return &JumpsellerExecutor{Client: server.Client(), BaseURL: server.URL}
}

func TestJumpsellerActions(t *testing.T) {
	t.Parallel()

	executor := newJumpsellerTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		want := "Basic " + base64.StdEncoding.EncodeToString([]byte("ada:secret"))
		if got := r.Header.Get("Authorization"); got != want {
			t.Errorf("Authorization = %q, want %q", got, want)
		}
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/store/info.json":
			_, _ = w.Write([]byte(`{"store":{"name":"Ada Shop"}}`))
		case r.Method == http.MethodGet && r.URL.Path == "/products.json":
			_, _ = w.Write([]byte(`{"products":[{"id":1}]}`))
		case r.Method == http.MethodGet && r.URL.Path == "/products/1.json":
			_, _ = w.Write([]byte(`{"product":{"id":1,"name":"Hat"}}`))
		case r.Method == http.MethodPost && r.URL.Path == "/products.json":
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			if _, ok := body["product"].(map[string]any); !ok {
				t.Errorf("body = %#v", body)
			}
			_, _ = w.Write([]byte(`{"product":{"id":2}}`))
		case r.Method == http.MethodPut && r.URL.Path == "/products/1.json":
			_, _ = w.Write([]byte(`{"product":{"id":1,"name":"Cap"}}`))
		case r.Method == http.MethodGet && r.URL.Path == "/orders.json":
			_, _ = w.Write([]byte(`{"orders":[{"id":3}]}`))
		case r.Method == http.MethodGet && r.URL.Path == "/customers/search.json":
			if r.URL.Query().Get("query") != "ada" {
				t.Errorf("query = %s", r.URL.RawQuery)
			}
			_, _ = w.Write([]byte(`{"customers":[{"id":4}]}`))
		case r.Method == http.MethodGet && r.URL.Path == "/categories.json":
			_, _ = w.Write([]byte(`{"categories":[{"id":5}]}`))
		default:
			t.Errorf("request = %s %s", r.Method, r.URL.String())
			w.WriteHeader(http.StatusNotFound)
		}
	})

	cases := []struct {
		action string
		input  map[string]any
		key    string
	}{
		{"jumpseller.get_store_info", nil, "store"},
		{"jumpseller.list_products", nil, "products"},
		{"jumpseller.get_product", map[string]any{"id": 1}, "product"},
		{"jumpseller.create_product", map[string]any{"product": map[string]any{"name": "Hat"}}, "product"},
		{"jumpseller.update_product", map[string]any{"id": 1, "product": map[string]any{"name": "Cap"}}, "product"},
		{"jumpseller.list_orders", nil, "orders"},
		{"jumpseller.search_customers", map[string]any{"query": "ada"}, "customers"},
		{"jumpseller.list_categories", nil, "categories"},
	}
	for _, test := range cases {
		out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: test.action, Credentials: jumpsellerTestCredentials, Input: test.input,
		})
		if err != nil || out.(map[string]any)[test.key] == nil {
			t.Fatalf("%s = %#v, %v", test.action, out, err)
		}
	}
}

func TestJumpsellerValidationCredentialAndErrors(t *testing.T) {
	t.Parallel()

	executor := newJumpsellerTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"error":"secret rejected"}`))
	})
	for _, req := range []contract.ExecuteRequest{
		{ActionID: "jumpseller.get_product", Credentials: jumpsellerTestCredentials},
		{ActionID: "jumpseller.create_product", Credentials: jumpsellerTestCredentials},
		{ActionID: "jumpseller.list_orders", Credentials: jumpsellerTestCredentials, Input: map[string]any{"status": "bogus"}},
		{ActionID: "jumpseller.get_category", Credentials: jumpsellerTestCredentials, Input: map[string]any{"id": "a/b"}},
	} {
		_, err := executor.Execute(context.Background(), req)
		providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)
	}
	for _, credentials := range []string{"", "not json", `{"apiKey":"secret"}`, `{"apiKey":""}`} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "jumpseller.get_store_info", Credentials: credentials,
		})
		providertest.RequireRuntimeStatus(t, err, "connection_credential_invalid", http.StatusUnprocessableEntity)
	}
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "jumpseller.get_store_info", Credentials: jumpsellerTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrProviderRequest.Code)
	if strings.Contains(err.Error(), "secret") {
		t.Fatalf("secret leaked: %v", err)
	}
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "jumpseller.unknown", Credentials: jumpsellerTestCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, contract.ErrActionNotFound.Code, http.StatusNotFound)
}
