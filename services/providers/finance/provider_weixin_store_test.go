package finance

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers"
	"app/services/providers/providertest"
)

const weixinStoreTestCredential = `{"appId":"wx-store-app","appSecret":"wx-store-secret"}`

func newWeixinStoreTestExecutor(t *testing.T, handler http.HandlerFunc) *weixinStoreExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	return &weixinStoreExecutor{client: server.Client(), baseURL: server.URL}
}

func TestWeixinStoreActions(t *testing.T) {
	t.Parallel()

	tokenCalls := 0
	executor := newWeixinStoreTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/cgi-bin/stable_token" {
			tokenCalls++
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			if body["appid"] != "wx-store-app" || body["secret"] != "wx-store-secret" {
				t.Errorf("token body = %#v", body)
			}
			if tokenCalls == 1 {
				_, _ = w.Write([]byte(`{"errcode":0,"access_token":"store-token-1","expires_in":7200}`))
			} else {
				_, _ = w.Write([]byte(`{"errcode":0,"access_token":"store-token-2","expires_in":7200}`))
			}
			return
		}
		if r.URL.Query().Get("access_token") == "" {
			t.Errorf("missing access_token")
		}
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		switch r.URL.Path {
		case "/channels/ec/basics/info/get":
			_, _ = w.Write([]byte(`{"errcode":0,"nickname":"My Shop"}`))
		case "/channels/ec/product/add":
			method, _ := providers.ProviderInteger(body["deliver_method"])
			if body["title"] != "Shirt" || method != 1 {
				t.Errorf("add_product body = %#v", body)
			}
			_, _ = w.Write([]byte(`{"errcode":0,"product_id":"P1"}`))
		case "/channels/ec/order/list/get":
			if body["create_time_range"] == nil || body["next_key"] != "" {
				t.Errorf("list_orders body = %#v", body)
			}
			_, _ = w.Write([]byte(`{"errcode":0,"order_list":[{"order_id":"O1"}]}`))
		case "/channels/ec/order/get":
			if body["order_id"] != "O1" {
				t.Errorf("get_order body = %#v", body)
			}
			if r.URL.Query().Get("access_token") == "store-token-1" {
				_, _ = w.Write([]byte(`{"errcode":40001,"errmsg":"token expired"}`))
			} else {
				_, _ = w.Write([]byte(`{"errcode":0,"order":{"order_id":"O1"}}`))
			}
		case "/channels/ec/order/delivery/send":
			list, _ := body["delivery_list"].([]any)
			deliverType, _ := providers.ProviderInteger(list[0].(map[string]any)["deliver_type"])
			if len(list) != 1 || deliverType != 1 {
				t.Errorf("send_delivery body = %#v", body)
			}
			_, _ = w.Write([]byte(`{"errcode":0}`))
		case "/channels/ec/aftersale/acceptapply":
			acceptType, _ := providers.ProviderInteger(body["accept_type"])
			if body["after_sale_order_id"] != "A1" || acceptType != 1 {
				t.Errorf("accept_aftersale body = %#v", body)
			}
			_, _ = w.Write([]byte(`{"errcode":0}`))
		default:
			t.Errorf("unexpected path %s", r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
		}
	})

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "weixin_store.get_shop_info", Credentials: weixinStoreTestCredential,
	})
	if err != nil || out.(map[string]any)["nickname"] != "My Shop" {
		t.Fatalf("get_shop_info = %#v, %v", out, err)
	}
	out, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "weixin_store.add_product", Credentials: weixinStoreTestCredential,
		Input: map[string]any{"title": "Shirt", "deliverMethod": 1, "headImgs": []any{"https://example.com/a.png"}},
	})
	if err != nil || out.(map[string]any)["product_id"] != "P1" {
		t.Fatalf("add_product = %#v, %v", out, err)
	}
	out, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "weixin_store.list_orders", Credentials: weixinStoreTestCredential,
		Input: map[string]any{"createTimeStart": 1000, "createTimeEnd": 2000},
	})
	if err != nil || len(out.(map[string]any)["order_list"].([]any)) != 1 {
		t.Fatalf("list_orders = %#v, %v", out, err)
	}
	out, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "weixin_store.get_order", Credentials: weixinStoreTestCredential,
		Input: map[string]any{"orderId": "O1"},
	})
	if err != nil || tokenCalls != 2 || out.(map[string]any)["order"].(map[string]any)["order_id"] != "O1" {
		t.Fatalf("get_order = %#v, %v (tokenCalls=%d)", out, err, tokenCalls)
	}
	out, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "weixin_store.send_delivery", Credentials: weixinStoreTestCredential,
		Input: map[string]any{"orderId": "O1", "deliveries": []any{map[string]any{
			"deliverType": 1, "waybillId": "W1", "deliveryId": "D1",
			"productInfos": []any{map[string]any{"productId": "P1", "skuId": "S1", "productCnt": 1}},
		}}},
	})
	if err != nil || len(out.(map[string]any)) != 0 {
		t.Fatalf("send_delivery = %#v, %v", out, err)
	}
	out, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "weixin_store.accept_aftersale", Credentials: weixinStoreTestCredential,
		Input: map[string]any{"afterSaleOrderId": "A1", "acceptType": 1},
	})
	if err != nil || len(out.(map[string]any)) != 0 {
		t.Fatalf("accept_aftersale = %#v, %v", out, err)
	}
}

func TestWeixinStoreErrors(t *testing.T) {
	t.Parallel()

	executor := newWeixinStoreTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"errcode":40013,"errmsg":"invalid appid wx-store-secret"}`))
	})
	for _, credential := range []string{``, `not-json`, `{}`, `{"appId":"wx-store-app"}`} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "weixin_store.get_shop_info", Credentials: credential,
		})
		providertest.RequireRuntimeStatus(t, err, "connection_credential_invalid", 422)
	}
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "weixin_store.list_orders", Credentials: weixinStoreTestCredential,
	})
	providertest.AssertRuntimeCode(t, err, "invalid_input")
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "weixin_store.get_shop_info", Credentials: weixinStoreTestCredential,
	})
	providertest.AssertRuntimeCode(t, err, "invalid_input")
	if strings.Contains(err.Error(), "wx-store-secret") {
		t.Fatalf("credential leaked: %v", err)
	}
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "weixin_store.unknown"})
	providertest.AssertRuntimeCode(t, err, "action_not_found")
}
