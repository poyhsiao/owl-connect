package finance

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"app/services/contract"
	"app/services/providers"
	"app/services/providers/providertest"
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

	out, err := executor.Execute(ctx, contract.ExecuteRequest{ActionID: "youzan.get_shop", Input: map[string]any{}, Credentials: credentials})
	if err != nil {
		t.Fatalf("get shop: %v", err)
	}
	if lastPath != "/api/youzan.shop.basic.get/3.0.0" || lastQuery != "access_token=token" {
		t.Fatalf("request = %s?%s", lastPath, lastQuery)
	}
	if out.(map[string]any)["shop"].(map[string]any)["shop_name"] != "S" {
		t.Fatalf("out = %#v", out)
	}

	out, err = executor.Execute(ctx, contract.ExecuteRequest{ActionID: "youzan.list_inventory_items", Input: map[string]any{"page": float64(1), "pageSize": float64(10)}, Credentials: credentials})
	if err != nil {
		t.Fatalf("inventory: %v", err)
	}
	if out.(map[string]any)["total"] != int64(1) || out.(map[string]any)["page"] != 1 {
		t.Fatalf("out = %#v", out)
	}

	_, err = executor.Execute(ctx, contract.ExecuteRequest{ActionID: "youzan.list_inventory_items", Input: map[string]any{"page": float64(400), "pageSize": float64(40)}, Credentials: credentials})
	providertest.AssertRuntimeCode(t, err, "invalid_input")

	out, err = executor.Execute(ctx, contract.ExecuteRequest{ActionID: "youzan.list_orders", Input: map[string]any{"page": float64(1)}, Credentials: credentials})
	if err != nil {
		t.Fatalf("orders: %v", err)
	}
	orders := out.(map[string]any)["orders"].([]any)
	if orders[0].(map[string]any)["tid"] != "T1" {
		t.Fatalf("orders = %#v", orders)
	}

	_, err = executor.Execute(ctx, contract.ExecuteRequest{ActionID: "youzan.list_orders", Input: map[string]any{"createdAfter": "2026-01-01"}, Credentials: credentials})
	providertest.AssertRuntimeCode(t, err, "invalid_input")

	if _, err := executor.Execute(ctx, contract.ExecuteRequest{ActionID: "youzan.get_refund", Input: map[string]any{"refundId": "R1", "includeAllConsultMessages": true}, Credentials: credentials}); err != nil {
		t.Fatalf("refund: %v", err)
	}
	if option := lastBody["query_option"].(map[string]any); option["include_all_consult_message"] != true {
		t.Fatalf("body = %#v", lastBody)
	}

	apiStatus = http.StatusUnauthorized
	_, err = executor.Execute(ctx, contract.ExecuteRequest{ActionID: "youzan.get_shop", Input: map[string]any{}, Credentials: credentials})
	providertest.AssertRuntimeCode(t, err, "provider_error")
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
	providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
}

// TestYouzanActionRequestShapes covers the item, on-sale item, order, refund,
// and logistics actions: request method, path, query, headers, body, and the
// normalized output.
func TestYouzanActionRequestShapes(t *testing.T) {
	t.Parallel()
	responses := map[string]string{
		"/api/youzan.item.detail.get/1.0.1":             `{"success":true,"code":200,"data":{"item_id":123,"title":"Item"}}`,
		"/api/youzan.item.base.search/1.0.0":            `{"success":true,"code":200,"data":{"items":[{"item_id":1}],"paginator":{"total_count":7}}}`,
		"/api/youzan.trade.get/4.0.2":                   `{"success":true,"code":200,"data":{"full_order_info":{"tid":"T1","status":"TRADE_SUCCESS"}}}`,
		"/api/youzan.trade.refund.search/3.0.1":         `{"success":true,"code":200,"data":{"refunds":[{"refund_id":"R1"}],"total":3}}`,
		"/api/youzan.logistics.order.batch.query/1.0.0": `{"success":true,"code":200,"data":[{"package_id":"P1"}]}`,
	}
	var method, path, query string
	var headers http.Header
	var body map[string]any
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/auth/token" {
			_, _ = io.WriteString(w, `{"success":true,"code":200,"data":{"access_token":"token","authority_id":"store1"}}`)
			return
		}
		raw, _ := io.ReadAll(r.Body)
		method, path, query, headers = r.Method, r.URL.Path, r.URL.RawQuery, r.Header.Clone()
		body = nil
		_ = json.Unmarshal(raw, &body)
		response, ok := responses[r.URL.Path]
		if !ok {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		_, _ = io.WriteString(w, response)
	}))
	t.Cleanup(server.Close)
	executor := &youzanExecutor{client: server.Client(), apiURL: server.URL}
	credentials := `{"clientId":"id","clientSecret":"secret","grantId":"123"}`

	cases := []struct {
		name     string
		actionID string
		input    map[string]any
		wantPath string
		wantBody string
		check    func(t *testing.T, out any)
	}{
		{
			name:     "get item",
			actionID: "youzan.get_item",
			input:    map[string]any{"itemId": float64(123)},
			wantPath: "/api/youzan.item.detail.get/1.0.1",
			wantBody: `{"item_id":123}`,
			check: func(t *testing.T, out any) {
				if title := out.(map[string]any)["item"].(map[string]any)["title"]; title != "Item" {
					t.Fatalf("item = %#v", out)
				}
			},
		},
		{
			name:     "list on-sale items defaults",
			actionID: "youzan.list_onsale_items",
			input:    map[string]any{"page": float64(1), "pageSize": float64(5)},
			wantPath: "/api/youzan.item.base.search/1.0.0",
			wantBody: `{"channel":0,"is_displays":[1],"kdt_id":123,"page_no":1,"page_size":5,"sold_status_list":[0,1,3]}`,
			check: func(t *testing.T, out any) {
				result := out.(map[string]any)
				if result["total"] != int64(7) || result["page"] != 1 || result["pageSize"] != 5 {
					t.Fatalf("out = %#v", out)
				}
				if len(result["items"].([]any)) != 1 {
					t.Fatalf("items = %#v", result["items"])
				}
			},
		},
		{
			name:     "list on-sale items filters",
			actionID: "youzan.list_onsale_items",
			input: map[string]any{
				"kdtId":         float64(456),
				"channel":       float64(1),
				"title":         "T",
				"itemIds":       []any{float64(1), float64(2)},
				"itemCodes":     []any{"A", "B"},
				"updatedAfter":  float64(1000),
				"updatedBefore": float64(2000),
				"page":          float64(2),
				"pageSize":      float64(10),
			},
			wantPath: "/api/youzan.item.base.search/1.0.0",
			wantBody: `{"channel":1,"is_displays":[1],"item_codes":["A","B"],"item_ids":[1,2],"item_range_query":{"max_update_time":2000,"min_update_time":1000},"kdt_id":456,"page_no":2,"page_size":10,"sold_status_list":[0,1,3],"title":"T"}`,
			check:    func(t *testing.T, out any) {},
		},
		{
			name:     "get order",
			actionID: "youzan.get_order",
			input:    map[string]any{"orderId": "T1"},
			wantPath: "/api/youzan.trade.get/4.0.2",
			wantBody: `{"tid":"T1"}`,
			check: func(t *testing.T, out any) {
				if status := out.(map[string]any)["order"].(map[string]any)["status"]; status != "TRADE_SUCCESS" {
					t.Fatalf("order = %#v", out)
				}
			},
		},
		{
			name:     "list refunds",
			actionID: "youzan.list_refunds",
			input: map[string]any{
				"orderId":       "O1",
				"refundId":      "R1",
				"status":        "SUCCESS",
				"demand":        float64(2),
				"createdAfter":  float64(100),
				"createdBefore": float64(200),
				"updatedAfter":  float64(300),
				"updatedBefore": float64(400),
				"nodeKdtId":     float64(9),
				"page":          float64(2),
				"pageSize":      float64(5),
			},
			wantPath: "/api/youzan.trade.refund.search/3.0.1",
			wantBody: `{"create_time_end":200,"create_time_start":100,"demand":2,"node_kdt_id":9,"page_no":2,"page_size":5,"refund_id":"R1","status":"SUCCESS","tid":"O1","update_time_end":400,"update_time_start":300}`,
			check: func(t *testing.T, out any) {
				result := out.(map[string]any)
				if result["total"] != int64(3) || len(result["refunds"].([]any)) != 1 {
					t.Fatalf("out = %#v", out)
				}
			},
		},
		{
			name:     "get order logistics default source",
			actionID: "youzan.get_order_logistics",
			input:    map[string]any{"orderId": "O1"},
			wantPath: "/api/youzan.logistics.order.batch.query/1.0.0",
			wantBody: `{"order_detail_params":[{"order_id":"O1","source_id":1002}]}`,
			check: func(t *testing.T, out any) {
				if packages := out.(map[string]any)["packages"].([]any); len(packages) != 1 || packages[0].(map[string]any)["package_id"] != "P1" {
					t.Fatalf("packages = %#v", packages)
				}
			},
		},
		{
			name:     "get order logistics explicit source",
			actionID: "youzan.get_order_logistics",
			input:    map[string]any{"orderId": "O2", "sourceId": float64(1001)},
			wantPath: "/api/youzan.logistics.order.batch.query/1.0.0",
			wantBody: `{"order_detail_params":[{"order_id":"O2","source_id":1001}]}`,
			check:    func(t *testing.T, out any) {},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: tc.actionID, Input: tc.input, Credentials: credentials})
			if err != nil {
				t.Fatalf("%s: %v", tc.actionID, err)
			}
			if method != http.MethodPost {
				t.Fatalf("method = %q", method)
			}
			if path != tc.wantPath {
				t.Fatalf("path = %q, want %q", path, tc.wantPath)
			}
			if query != "access_token=token" {
				t.Fatalf("query = %q", query)
			}
			if headers.Get("accept") != "application/json" || headers.Get("content-type") != "application/json" || headers.Get("user-agent") != providers.ProviderUserAgent {
				t.Fatalf("headers = %#v", headers)
			}
			encoded, err := json.Marshal(body)
			if err != nil {
				t.Fatalf("encode body: %v", err)
			}
			if string(encoded) != tc.wantBody {
				t.Fatalf("body = %s, want %s", encoded, tc.wantBody)
			}
			tc.check(t, out)
		})
	}

	for _, tc := range []struct {
		actionID string
		input    map[string]any
	}{
		{"youzan.list_onsale_items", map[string]any{"page": float64(251), "pageSize": float64(20)}},
		{"youzan.list_refunds", map[string]any{"page": float64(151), "pageSize": float64(20)}},
	} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: tc.actionID, Input: tc.input, Credentials: credentials})
		providertest.AssertRuntimeCode(t, err, "invalid_input")
	}
}
