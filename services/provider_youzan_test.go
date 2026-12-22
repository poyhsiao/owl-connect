package services

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestYouzanActions(t *testing.T) {
	t.Parallel()
	apiStatus := http.StatusOK
	tokenOK := true
	var lastPath, lastQuery string
	var lastBody map[string]any
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		lastPath, lastQuery = r.URL.Path, r.URL.RawQuery
		raw, _ := io.ReadAll(r.Body)
		lastBody = nil
		_ = json.Unmarshal(raw, &lastBody)
		if r.URL.Path == "/auth/token" {
			if !tokenOK {
				_, _ = io.WriteString(w, `{"success":false,"message":"bad app","code":40001}`)
				return
			}
			if lastBody["authorize_type"] != "silent" || lastBody["grant_id"] != "123" {
				t.Errorf("token body = %#v", lastBody)
			}
			_, _ = io.WriteString(w, `{"success":true,"code":200,"data":{"access_token":"token","scope":"a b","authority_id":"store1"}}`)
			return
		}
		if apiStatus != http.StatusOK {
			w.WriteHeader(apiStatus)
			_, _ = io.WriteString(w, `{"message":"denied","code":40010}`)
			return
		}
		switch r.URL.Path {
		case "/api/youzan.shop.basic.get/3.0.0":
			_, _ = io.WriteString(w, `{"success":true,"code":200,"data":{"shop_name":"S"}}`)
		case "/api/youzan.items.inventory.get/3.0.0":
			_, _ = io.WriteString(w, `{"success":true,"code":200,"data":{"items":[{"id":1}],"count":1}}`)
		case "/api/youzan.trades.sold.get/4.0.4":
			_, _ = io.WriteString(w, `{"success":true,"code":200,"data":{"full_order_info_list":[{"full_order_info":{"tid":"T1"}}],"total_results":1}}`)
		case "/api/youzan.trade.refund.get/3.0.1":
			_, _ = io.WriteString(w, `{"success":true,"code":200,"data":{"refund_id":"R1"}}`)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(server.Close)
	executor := &youzanExecutor{client: server.Client(), apiURL: server.URL}
	credentials := `{"clientId":"id","clientSecret":"secret","grantId":"123"}`
	ctx := context.Background()

	out, err := executor.Execute(ctx, ExecuteRequest{ActionID: "youzan.get_shop", Input: map[string]any{}, Credentials: credentials})
	if err != nil {
		t.Fatalf("get shop: %v", err)
	}
	if lastPath != "/api/youzan.shop.basic.get/3.0.0" || lastQuery != "access_token=token" {
		t.Fatalf("request = %s?%s", lastPath, lastQuery)
	}
	if out.(map[string]any)["shop"].(map[string]any)["shop_name"] != "S" {
		t.Fatalf("out = %#v", out)
	}

	out, err = executor.Execute(ctx, ExecuteRequest{ActionID: "youzan.list_inventory_items", Input: map[string]any{"page": float64(1), "pageSize": float64(10)}, Credentials: credentials})
	if err != nil {
		t.Fatalf("inventory: %v", err)
	}
	if out.(map[string]any)["total"] != int64(1) || out.(map[string]any)["page"] != 1 {
		t.Fatalf("out = %#v", out)
	}

	_, err = executor.Execute(ctx, ExecuteRequest{ActionID: "youzan.list_inventory_items", Input: map[string]any{"page": float64(400), "pageSize": float64(40)}, Credentials: credentials})
	assertRuntimeCode(t, err, "invalid_input")

	out, err = executor.Execute(ctx, ExecuteRequest{ActionID: "youzan.list_orders", Input: map[string]any{"page": float64(1)}, Credentials: credentials})
	if err != nil {
		t.Fatalf("orders: %v", err)
	}
	orders := out.(map[string]any)["orders"].([]any)
	if orders[0].(map[string]any)["tid"] != "T1" {
		t.Fatalf("orders = %#v", orders)
	}

	_, err = executor.Execute(ctx, ExecuteRequest{ActionID: "youzan.list_orders", Input: map[string]any{"createdAfter": "2026-01-01"}, Credentials: credentials})
	assertRuntimeCode(t, err, "invalid_input")

	if _, err := executor.Execute(ctx, ExecuteRequest{ActionID: "youzan.get_refund", Input: map[string]any{"refundId": "R1", "includeAllConsultMessages": true}, Credentials: credentials}); err != nil {
		t.Fatalf("refund: %v", err)
	}
	if option := lastBody["query_option"].(map[string]any); option["include_all_consult_message"] != true {
		t.Fatalf("body = %#v", lastBody)
	}

	apiStatus = http.StatusUnauthorized
	_, err = executor.Execute(ctx, ExecuteRequest{ActionID: "youzan.get_shop", Input: map[string]any{}, Credentials: credentials})
	assertRuntimeCode(t, err, "provider_error")
}

func TestYouzanIdentity(t *testing.T) {
	t.Parallel()
	tokenOK := true
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !tokenOK {
			_, _ = io.WriteString(w, `{"success":false,"message":"bad app","code":40001}`)
			return
		}
		_, _ = io.WriteString(w, `{"success":true,"code":200,"data":{"access_token":"token","authority_id":"store1"}}`)
	}))
	t.Cleanup(server.Close)
	executor := &youzanExecutor{client: server.Client(), apiURL: server.URL}
	credentials := `{"clientId":"id","clientSecret":"secret","grantId":"123"}`

	identity, err := executor.QueryIdentity(context.Background(), credentials)
	if err != nil || identity != "store1" {
		t.Fatalf("identity = %q, %v", identity, err)
	}

	tokenOK = false
	_, err = executor.QueryIdentity(context.Background(), credentials)
	assertRuntimeCode(t, err, "connection_credential_invalid")
}
