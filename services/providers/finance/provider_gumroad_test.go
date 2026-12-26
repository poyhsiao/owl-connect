package finance

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const gumroadTestCredentials = `{"apiKey":"gr_secret_token"}`

func newGumroadTestExecutor(t *testing.T, handler http.HandlerFunc) *gumroadExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewGumroadExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	return executor
}

func TestGumroadReadsAndWrites(t *testing.T) {
	t.Parallel()

	var seen []string
	executor := newGumroadTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		seen = append(seen, r.Method+" "+r.URL.RequestURI())
		if r.Method == http.MethodGet {
			if r.URL.Query().Get("access_token") != "gr_secret_token" {
				t.Errorf("query = %s", r.URL.RawQuery)
			}
		} else {
			if err := r.ParseForm(); err != nil || r.Form.Get("access_token") != "gr_secret_token" {
				t.Errorf("form = %#v, %v", r.Form, err)
			}
		}
		_, _ = io.WriteString(w, `{"success":true,"user":{"email":"a@example.com"}}`)
	})

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "gumroad.get_current_user", Credentials: gumroadTestCredentials,
	})
	if err != nil || out.(map[string]any)["user"] == nil {
		t.Fatalf("get_current_user = %#v, %v", out, err)
	}
	out, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "gumroad.list_sales", Credentials: gumroadTestCredentials,
		Input: map[string]any{"productId": "p_1"},
	})
	if err != nil || out.(map[string]any)["next_page_key"] != nil {
		t.Fatalf("list_sales = %#v, %v", out, err)
	}
	out, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "gumroad.refund_sale", Credentials: gumroadTestCredentials,
		Input: map[string]any{"saleId": "s_1", "amountCents": 500},
	})
	if err != nil || out.(map[string]any)["success"] != true {
		t.Fatalf("refund_sale = %#v, %v", out, err)
	}
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "gumroad.resend_sale_receipt", Credentials: gumroadTestCredentials,
		Input: map[string]any{"saleId": "s 1"},
	})
	if err != nil {
		t.Fatalf("resend_sale_receipt: %v", err)
	}
	if len(seen) != 4 || !strings.Contains(seen[1], "product_id=p_1") ||
		seen[2] != "PUT /sales/s_1/refund" || seen[3] != "POST /sales/s%201/resend_receipt" {
		t.Fatalf("seen = %#v", seen)
	}
}

func TestGumroadValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newGumroadTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = io.WriteString(w, `{"success":false,"message":"invalid token gr_secret_token"}`)
	})

	for _, credentials := range []string{"", "not-json", `{"apiKey":""}`} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "gumroad.get_current_user", Credentials: credentials,
		})
		providertest.RequireRuntimeStatus(t, err, contract.ErrCredentialInvalid.Code, http.StatusUnprocessableEntity)
	}
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "gumroad.get_current_user", Credentials: gumroadTestCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
	var runtimeError *contract.RuntimeError
	if !errors.As(err, &runtimeError) || strings.Contains(runtimeError.Message, "gr_secret_token") ||
		!strings.Contains(runtimeError.Message, "[REDACTED]") {
		t.Fatalf("error leaked secret: %v", err)
	}
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "gumroad.get_product", Credentials: gumroadTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "gumroad.unknown", Credentials: gumroadTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)
}
