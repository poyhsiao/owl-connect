package finance

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

func TestPaypalActions(t *testing.T) {
	t.Parallel()
	var tokenStatus, apiStatus int
	var lastPath, lastQuery, lastBody string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		lastPath, lastQuery = r.URL.Path, r.URL.RawQuery
		raw, _ := io.ReadAll(r.Body)
		lastBody = string(raw)
		switch r.URL.Path {
		case "/v1/oauth2/token":
			if user, pass, ok := r.BasicAuth(); !ok || user != "id" || pass != "secret" {
				t.Errorf("basic auth = %q, %q, %v", user, pass, ok)
			}
			if tokenStatus != 0 {
				w.WriteHeader(tokenStatus)
				_, _ = io.WriteString(w, `{"error":"invalid_client"}`)
				return
			}
			_, _ = io.WriteString(w, `{"access_token":"token","app_id":"APP","scope":"a b"}`)
		case "/v1/reporting/transactions":
			_, _ = io.WriteString(w, `{"transaction_details":[{"transaction_info":{"transaction_id":"t1"}}],"account_number":"A","total_items":1,"total_pages":1,"page":1}`)
		case "/v2/checkout/orders":
			if apiStatus != 0 {
				w.WriteHeader(apiStatus)
				_, _ = io.WriteString(w, `{"name":"INVALID_REQUEST","details":[{"issue":"FIELD","description":"bad field"}]}`)
				return
			}
			_, _ = io.WriteString(w, `{"id":"ORDER1","status":"CREATED"}`)
		case "/v2/checkout/orders/ORDER1":
			if apiStatus != 0 {
				w.WriteHeader(apiStatus)
				_, _ = io.WriteString(w, `{"name":"INVALID_REQUEST","details":[{"issue":"FIELD","description":"bad field"}]}`)
				return
			}
			_, _ = io.WriteString(w, `{"id":"ORDER1"}`)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(server.Close)
	executor := &paypalExecutor{client: server.Client(), sandboxURL: server.URL, liveURL: server.URL}
	credentials := `{"clientId":"id","clientSecret":"secret","environment":"sandbox"}`
	ctx := context.Background()

	out, err := executor.Execute(ctx, contract.ExecuteRequest{
		ActionID: "paypal.list_transactions",
		Input: map[string]any{
			"startDate": "2026-01-01T00:00:00Z", "endDate": "2026-01-31T00:00:00Z",
			"fields": []any{"transaction_info", "payer_info"}, "balanceAffectingRecordsOnly": true,
			"pageSize": float64(10),
		},
		Credentials: credentials,
	})
	if err != nil {
		t.Fatalf("list transactions: %v", err)
	}
	if lastPath != "/v1/reporting/transactions" {
		t.Fatalf("path = %q", lastPath)
	}
	query, _ := url.ParseQuery(lastQuery)
	if query.Get("fields") != "transaction_info,payer_info" || query.Get("balance_affecting_records_only") != "Y" || query.Get("page_size") != "10" {
		t.Fatalf("query = %v", query)
	}
	record, _ := out.(map[string]any)
	if record["accountNumber"] != "A" || record["totalItems"] != int64(1) {
		t.Fatalf("out = %#v", out)
	}

	out, err = executor.Execute(ctx, contract.ExecuteRequest{
		ActionID: "paypal.create_order",
		Input: map[string]any{
			"intent": "CAPTURE",
			"purchaseUnits": []any{map[string]any{
				"referenceId": "r1",
				"amount":      map[string]any{"currencyCode": "USD", "value": "10.00"},
				"items": []any{map[string]any{
					"name": "x", "quantity": float64(2),
					"unitAmount": map[string]any{"currencyCode": "USD", "value": "1.00"},
				}},
			}},
			"paypalExperience": map[string]any{"brandName": "Acme"},
			"requestId":        "request-1",
		},
		Credentials: credentials,
	})
	if err != nil {
		t.Fatalf("create order: %v", err)
	}
	var body map[string]any
	if err := json.Unmarshal([]byte(lastBody), &body); err != nil {
		t.Fatalf("body: %v", err)
	}
	units := body["purchase_units"].([]any)
	unit := units[0].(map[string]any)
	amount := unit["amount"].(map[string]any)
	item := unit["items"].([]any)[0].(map[string]any)
	experience := body["payment_source"].(map[string]any)["paypal"].(map[string]any)["experience_context"].(map[string]any)
	if amount["currency_code"] != "USD" || item["quantity"] != "2" || experience["brand_name"] != "Acme" {
		t.Fatalf("body = %#v", body)
	}
	if order, _ := out.(map[string]any)["order"].(map[string]any); order["id"] != "ORDER1" {
		t.Fatalf("out = %#v", out)
	}

	if _, err := executor.Execute(ctx, contract.ExecuteRequest{
		ActionID:    "paypal.get_order",
		Input:       map[string]any{"orderId": "ORDER1", "includePaymentSource": true},
		Credentials: credentials,
	}); err != nil {
		t.Fatalf("get order: %v", err)
	}
	if lastQuery != "fields=payment_source" {
		t.Fatalf("query = %q", lastQuery)
	}

	apiStatus = http.StatusBadRequest
	_, err = executor.Execute(ctx, contract.ExecuteRequest{
		ActionID:    "paypal.get_order",
		Input:       map[string]any{"orderId": "ORDER1"},
		Credentials: credentials,
	})
	providertest.AssertRuntimeCode(t, err, "invalid_input")
	if err == nil || err.Error() != "FIELD: bad field" {
		t.Fatalf("err = %v", err)
	}
}

func TestPaypalIdentityAndErrors(t *testing.T) {
	t.Parallel()
	tokenStatus := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if tokenStatus != 0 {
			w.WriteHeader(tokenStatus)
			_, _ = io.WriteString(w, `{"error":"invalid_client","error_description":"bad"}`)
			return
		}
		_, _ = io.WriteString(w, `{"access_token":"token","app_id":"APP","scope":"a b"}`)
	}))
	t.Cleanup(server.Close)
	executor := &paypalExecutor{client: server.Client(), sandboxURL: server.URL, liveURL: server.URL}
	credentials := `{"clientId":"id","clientSecret":"secret","environment":"live"}`

	identity, err := executor.QueryIdentity(context.Background(), credentials)
	if err != nil || identity != "live:id" {
		t.Fatalf("identity = %q, %v", identity, err)
	}

	tokenStatus = http.StatusUnauthorized
	_, err = executor.QueryIdentity(context.Background(), credentials)
	providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")

	tokenStatus = http.StatusTooManyRequests
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "paypal.get_order", Input: map[string]any{"orderId": "ORDER1"}, Credentials: credentials,
	})
	providertest.AssertRuntimeCode(t, err, "rate_limited")
}
