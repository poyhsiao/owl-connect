package finance

import (
	"context"
	"crypto/md5"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers"
	"app/services/providers/providertest"
)

const xiaohongshuTestCredential = `{"appId":"app-123","appSecret":"app-secret","accessToken":"access-secret","refreshToken":"refresh-secret"}`

func newXiaohongshuTestExecutor(t *testing.T, handler http.HandlerFunc) *xiaohongshuExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	return &xiaohongshuExecutor{client: server.Client(), baseURL: server.URL}
}

func TestXiaohongshuStoreActions(t *testing.T) {
	t.Parallel()

	executor := newXiaohongshuTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Fatalf("decode body: %v", err)
		}
		method, _ := body["method"].(string)
		timestamp, _ := body["timestamp"].(string)
		appID, _ := body["appId"].(string)
		sum := md5.Sum([]byte(fmt.Sprintf("%s?appId=%s&timestamp=%s&version=2.0", method, appID, timestamp) + "app-secret"))
		if body["sign"] != hex.EncodeToString(sum[:]) {
			t.Errorf("sign = %v, want %s", body["sign"], hex.EncodeToString(sum[:]))
		}
		if method == "oauth.refreshToken" {
			if body["refreshToken"] != "refresh-secret" || body["accessToken"] != nil {
				t.Errorf("refresh body = %#v", body)
			}
			_, _ = w.Write([]byte(`{"success":true,"error_code":0,"data":{"accessToken":"new-token"}}`))
			return
		}
		if body["accessToken"] != "access-secret" {
			t.Errorf("accessToken = %v", body["accessToken"])
		}
		switch method {
		case "order.getOrderList":
			timeType, _ := providers.ProviderInteger(body["timeType"])
			start, _ := providers.ProviderInteger(body["startTime"])
			end, _ := providers.ProviderInteger(body["endTime"])
			if timeType != 1 || start != 1000 || end != 2000 {
				t.Errorf("order list = %#v", body)
			}
			_, _ = w.Write([]byte(`{"success":true,"error_code":0,"data":{"orderList":[{"orderId":"O1"}],"total":1,"pageNo":1,"pageSize":50}}`))
		case "order.getOrderDetail":
			_, _ = w.Write([]byte(`{"success":true,"error_code":0,"data":{"orderId":"O1"}}`))
		case "order.orderDeliver":
			if body["orderId"] != "O1" || body["expressNo"] != "E1" {
				t.Errorf("deliver = %#v", body)
			}
			_, _ = w.Write([]byte(`{"success":true,"error_code":0,"data":{}}`))
		case "product.getBasicItemList":
			_, _ = w.Write([]byte(`{"success":true,"error_code":0,"data":{"hits":[{"itemId":"I1"}],"total":1,"currentPage":2,"pageSize":10}}`))
		case "product.createItemAndSku":
			if body["name"] != "Dress" || len(body["images"].([]any)) != 1 || len(body["createSkuList"].([]any)) != 1 {
				t.Errorf("create item = %#v", body)
			}
			_, _ = w.Write([]byte(`{"success":true,"error_code":0,"data":{"itemId":"I2"}}`))
		case "common.getExpressCompanyList":
			_, _ = w.Write([]byte(`{"success":true,"error_code":0,"data":{"code":0,"success":true,"data":{"expressCompanyInfos":[{"code":"SF"}]}}}`))
		case "afterSale.auditReturns":
			_, _ = w.Write([]byte(`{"success":true,"error_code":0,"data":{"code":0,"success":true,"data":{}}}`))
		case "inventory.syncSkuStock":
			_, _ = w.Write([]byte(`{"success":true,"error_code":0,"data":{"totalStock":10}}`))
		default:
			t.Errorf("unexpected method %s", method)
			w.WriteHeader(http.StatusNotFound)
		}
	})

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "xiaohongshu_store.list_orders", Credentials: xiaohongshuTestCredential,
		Input: map[string]any{"timeType": 1, "startTime": 1000, "endTime": 2000},
	})
	if err != nil || out.(map[string]any)["total"] != 1 {
		t.Fatalf("list_orders = %#v, %v", out, err)
	}
	out, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "xiaohongshu_store.deliver_order", Credentials: xiaohongshuTestCredential,
		Input: map[string]any{"orderId": "O1", "expressNo": "E1", "expressCompanyCode": "SF"},
	})
	if err != nil || out.(map[string]any)["success"] != true {
		t.Fatalf("deliver_order = %#v, %v", out, err)
	}
	out, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "xiaohongshu_store.list_items", Credentials: xiaohongshuTestCredential,
	})
	if err != nil || out.(map[string]any)["pageNo"] != 2 || out.(map[string]any)["pageSize"] != 10 {
		t.Fatalf("list_items = %#v, %v", out, err)
	}
	out, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "xiaohongshu_store.create_item", Credentials: xiaohongshuTestCredential,
		Input: map[string]any{
			"name": "Dress", "categoryId": "C1", "shippingTemplateId": "T1",
			"images": []any{"https://example.com/a.png"}, "createSkuList": []any{map[string]any{"skuId": "S1"}},
		},
	})
	if err != nil || out.(map[string]any)["item"].(map[string]any)["itemId"] != "I2" {
		t.Fatalf("create_item = %#v, %v", out, err)
	}
	out, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "xiaohongshu_store.list_express_companies", Credentials: xiaohongshuTestCredential,
	})
	if err != nil || len(out.(map[string]any)["companies"].([]any)) != 1 {
		t.Fatalf("list_express_companies = %#v, %v", out, err)
	}
	out, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "xiaohongshu_store.audit_after_sale", Credentials: xiaohongshuTestCredential,
		Input: map[string]any{"returnsId": "R1", "action": 2, "sellerAddressRecordId": 3},
	})
	if err != nil || out.(map[string]any)["success"] != true {
		t.Fatalf("audit_after_sale = %#v, %v", out, err)
	}
	out, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "xiaohongshu_store.sync_sku_stock", Credentials: xiaohongshuTestCredential,
		Input: map[string]any{"skuId": "S1", "qty": 10},
	})
	totalStock, _ := providers.ProviderInteger(out.(map[string]any)["stock"].(map[string]any)["totalStock"])
	if err != nil || totalStock != 10 {
		t.Fatalf("sync_sku_stock = %#v, %v", out, err)
	}
	out, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "xiaohongshu_store.refresh_token", Credentials: xiaohongshuTestCredential,
	})
	if err != nil || out.(map[string]any)["token"].(map[string]any)["accessToken"] != "new-token" {
		t.Fatalf("refresh_token = %#v, %v", out, err)
	}
}

func TestXiaohongshuStoreErrors(t *testing.T) {
	t.Parallel()

	executor := newXiaohongshuTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusBadRequest)
		_, _ = w.Write([]byte(`{"success":false,"error_code":401,"error_msg":"accessToken app-secret expired"}`))
	})
	for _, credential := range []string{``, `not-json`, `{}`, `{"appId":"a","appSecret":"b"}`} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "xiaohongshu_store.list_express_companies", Credentials: credential,
		})
		providertest.RequireRuntimeStatus(t, err, "connection_credential_invalid", 422)
	}
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "xiaohongshu_store.list_orders", Credentials: xiaohongshuTestCredential,
		Input: map[string]any{"timeType": 1, "startTime": 1000, "endTime": 2000 * 1000 * 1000},
	})
	providertest.AssertRuntimeCode(t, err, "invalid_input")
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "xiaohongshu_store.list_express_companies", Credentials: xiaohongshuTestCredential,
	})
	providertest.AssertRuntimeCode(t, err, "invalid_input")
	if strings.Contains(err.Error(), "app-secret") || strings.Contains(err.Error(), "access-secret") {
		t.Fatalf("credential leaked: %v", err)
	}
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "xiaohongshu_store.unknown"})
	providertest.AssertRuntimeCode(t, err, "action_not_found")
}
