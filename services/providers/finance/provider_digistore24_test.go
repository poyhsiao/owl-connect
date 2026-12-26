package finance

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const digistore24TestCredentials = `{"apiKey":"ds-secret"}`

func newDigistore24TestExecutor(t *testing.T, handler http.HandlerFunc) *digistore24Executor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	return &digistore24Executor{client: server.Client(), baseURL: server.URL}
}

func TestDigistore24Actions(t *testing.T) {
	t.Parallel()

	tests := []struct {
		action    string
		path      string
		method    string
		input     map[string]any
		wantQuery string
		response  string
	}{
		{"digistore24.get_user_info", "/getUserInfo", http.MethodGet, map[string]any{}, "", `{"data":{"user_id":7,"user_name":"alice"}}`},
		{"digistore24.list_products", "/listProducts", http.MethodGet, map[string]any{"sortBy": "name"}, "sort_by=name", `{"data":[{"id":1,"name":"P"}]}`},
		{"digistore24.get_product", "/getProduct", http.MethodGet, map[string]any{"productId": 1}, "product_id=1", `{"data":{"product":{"id":1}}}`},
		{"digistore24.list_buyers", "/listBuyers", http.MethodGet, map[string]any{"pageNo": 1}, "page_no=1", `{"data":{"items":[{"id":2}],"page_no":1}}`},
		{"digistore24.get_buyer", "/getBuyer", http.MethodGet, map[string]any{"buyerId": 2}, "buyer_id=2", `{"data":{"buyer":{"id":2}}}`},
		{"digistore24.list_purchases", "/listPurchases", http.MethodGet, map[string]any{"from": "2026-01-01"}, "from=2026-01-01", `{"data":{"purchase_list":[{"id":"P1"}]}}`},
		{"digistore24.get_purchase", "/getPurchase", http.MethodGet, map[string]any{"purchaseId": "P1"}, "purchase_id=P1", `{"data":{"P1":{"id":"P1"}}}`},
	}
	for _, test := range tests {
		t.Run(test.action, func(t *testing.T) {
			t.Parallel()

			executor := newDigistore24TestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method != test.method || r.URL.Path != test.path {
					t.Errorf("request = %s %s, want %s %s", r.Method, r.URL.Path, test.method, test.path)
				}
				if got := r.URL.RawQuery; got != test.wantQuery {
					t.Errorf("query = %q, want %q", got, test.wantQuery)
				}
				if got := r.Header.Get("X-DS-API-KEY"); got != "ds-secret" {
					t.Errorf("X-DS-API-KEY = %q", got)
				}
				_, _ = io.WriteString(w, test.response)
			})
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: test.action, Credentials: digistore24TestCredentials, Input: test.input,
			})
			if err != nil {
				t.Fatalf("%s: %v", test.action, err)
			}
			if out == nil {
				t.Errorf("%s returned nil", test.action)
			}
		})
	}
}

func TestDigistore24ValidationCredentialAndUpstreamErrors(t *testing.T) {
	t.Parallel()

	executor := newDigistore24TestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusBadRequest)
		_, _ = io.WriteString(w, `{"result":"error","message":"bad ds-secret"}`)
	})
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "digistore24.get_user_info", Credentials: digistore24TestCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadRequest)
	if strings.Contains(err.Error(), "ds-secret") {
		t.Errorf("secret leaked: %v", err)
	}

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "digistore24.get_product", Credentials: digistore24TestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "digistore24.get_user_info", Credentials: "",
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)
}
