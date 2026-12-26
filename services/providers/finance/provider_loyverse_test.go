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

func loyverseTestExecutor(t *testing.T, handler http.HandlerFunc) *loyverseExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewLoyverseExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	return executor
}

func TestLoyverseExecutorActions(t *testing.T) {
	t.Parallel()
	var calls []string
	executor := loyverseTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		calls = append(calls, r.Method+" "+r.URL.RequestURI())
		if r.Header.Get("Authorization") != "Bearer secret" {
			t.Errorf("authorization = %q", r.Header.Get("Authorization"))
		}
		if strings.Contains(r.URL.Path, "/stores") || strings.Contains(r.URL.Path, "/items") ||
			strings.Contains(r.URL.Path, "/categories") || strings.Contains(r.URL.Path, "/customers") ||
			strings.Contains(r.URL.Path, "/receipts") {
			prop := "stores"
			switch {
			case strings.Contains(r.URL.Path, "/items"):
				prop = "items"
			case strings.Contains(r.URL.Path, "/categories"):
				prop = "categories"
			case strings.Contains(r.URL.Path, "/customers"):
				prop = "customers"
			case strings.Contains(r.URL.Path, "/receipts"):
				prop = "receipts"
			}
			_, _ = io.WriteString(w, `{"`+prop+`":[{"id":"1"}],"cursor":"c2"}`)
			return
		}
		_, _ = io.WriteString(w, `{"id":"1","name":"Demo"}`)
	})
	cases := []struct {
		action string
		input  map[string]any
	}{
		{"loyverse.get_merchant", nil},
		{"loyverse.list_stores", map[string]any{"ids": []any{"s1", "s2"}, "limit": 10, "showDeleted": true}},
		{"loyverse.get_store", map[string]any{"id": "s1"}},
		{"loyverse.list_items", map[string]any{"ids": []any{"i1"}}},
		{"loyverse.get_item", map[string]any{"id": "i1"}},
		{"loyverse.list_categories", map[string]any{"limit": 5}},
		{"loyverse.get_category", map[string]any{"id": "c1"}},
		{"loyverse.list_customers", map[string]any{"email": "a@b.co"}},
		{"loyverse.get_customer", map[string]any{"id": "cu1"}},
		{"loyverse.list_receipts", map[string]any{"receiptNumbers": []any{"R1"}, "storeId": "s1"}},
		{"loyverse.get_receipt", map[string]any{"receiptNumber": "R1"}},
	}
	for _, test := range cases {
		if _, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: test.action, Input: test.input, Credentials: `{"apiKey":"secret"}`,
		}); err != nil {
			t.Fatalf("%s: %v", test.action, err)
		}
	}
	want := "GET /merchant/,GET /stores?limit=10&show_deleted=true&store_ids=s1%2Cs2,GET /stores/s1,GET /items?items_ids=i1,GET /items/i1,GET /categories?limit=5,GET /categories/c1,GET /customers?email=a%40b.co,GET /customers/cu1,GET /receipts?receipt_numbers=R1&store_id=s1,GET /receipts/R1"
	if strings.Join(calls, ",") != want {
		t.Fatalf("calls = %v, want %s", calls, want)
	}
}

func TestLoyverseExecutorValidationAndErrors(t *testing.T) {
	t.Parallel()
	executor := loyverseTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected upstream call")
	})
	for _, credentials := range []string{"", "bad", `{}`} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "loyverse.get_merchant", Credentials: credentials,
		})
		providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
	}
	for _, test := range []struct {
		action string
		input  map[string]any
		code   string
	}{
		{"loyverse.get_item", nil, "invalid_input"},
		{"loyverse.get_store", map[string]any{"id": ""}, "invalid_input"},
		{"loyverse.get_receipt", nil, "invalid_input"},
		{"loyverse.list_items", map[string]any{"ids": "not-array"}, "invalid_input"},
		{"loyverse.unknown", nil, "action_not_found"},
	} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: test.action, Input: test.input, Credentials: `{"apiKey":"secret"}`,
		})
		providertest.AssertRuntimeCode(t, err, test.code)
	}

	executor = loyverseTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = io.WriteString(w, `{"errors":[{"code":"RATE_LIMIT","details":"slow down secret"}]}`)
	})
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "loyverse.get_merchant", Credentials: `{"apiKey":"secret"}`,
	})
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)
	if strings.Contains(err.Error(), "secret") {
		t.Fatalf("credential leaked in error: %v", err)
	}
}
