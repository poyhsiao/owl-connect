package finance

import (
	"context"
	"crypto/md5"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"app/services/contract"
	"app/services/providers"
)

const (
	xiaohongshuBaseURL    = "https://ark.xiaohongshu.com/ark/open_api/v3/common_controller"
	xiaohongshuAPIVersion = "2.0"
)

type xiaohongshuCredential struct {
	AppID        string `json:"appId"`
	AppSecret    string `json:"appSecret"`
	AccessToken  string `json:"accessToken"`
	RefreshToken string `json:"refreshToken"`
}

var xiaohongshuMethods = map[string]string{
	"xiaohongshu_store.refresh_token":                  "oauth.refreshToken",
	"xiaohongshu_store.list_orders":                    "order.getOrderList",
	"xiaohongshu_store.get_order":                      "order.getOrderDetail",
	"xiaohongshu_store.get_order_receiver_info":        "order.getOrderReceiverInfo",
	"xiaohongshu_store.modify_order_remark":            "order.modifySellerMarkInfo",
	"xiaohongshu_store.deliver_order":                  "order.orderDeliver",
	"xiaohongshu_store.modify_order_express":           "order.modifyOrderExpressInfo",
	"xiaohongshu_store.get_order_tracking":             "order.getOrderTracking",
	"xiaohongshu_store.get_order_declare_info":         "order.getOrderDeclareInfo",
	"xiaohongshu_store.list_supported_ports":           "order.getSupportedPortList",
	"xiaohongshu_store.resend_payment_record":          "order.resendBondedPaymentRecord",
	"xiaohongshu_store.list_after_sales":               "afterSale.listAfterSaleInfos",
	"xiaohongshu_store.get_after_sale":                 "afterSale.getAfterSaleInfo",
	"xiaohongshu_store.audit_after_sale":               "afterSale.auditReturns",
	"xiaohongshu_store.confirm_after_sale_receive":     "afterSale.confirmReceive",
	"xiaohongshu_store.ship_after_sale_exchange":       "afterSale.receiveAndShip",
	"xiaohongshu_store.list_after_sale_reject_reasons": "afterSale.rejectReasons",
	"xiaohongshu_store.list_items":                     "product.getBasicItemList",
	"xiaohongshu_store.search_items":                   "product.searchItemList",
	"xiaohongshu_store.get_item":                       "product.getItemInfo",
	"xiaohongshu_store.set_sku_availability":           "product.updateSkuAvailable",
	"xiaohongshu_store.get_sku_stock":                  "inventory.getSkuStock",
	"xiaohongshu_store.sync_sku_stock":                 "inventory.syncSkuStock",
	"xiaohongshu_store.adjust_sku_stock":               "inventory.incSkuStock",
	"xiaohongshu_store.list_categories":                "common.getCategories",
	"xiaohongshu_store.get_category_attributes":        "common.getAttributeLists",
	"xiaohongshu_store.list_express_companies":         "common.getExpressCompanyList",
	"xiaohongshu_store.list_item_skus":                 "product.getDetailSkuList",
	"xiaohongshu_store.create_item":                    "product.createItemAndSku",
	"xiaohongshu_store.update_item":                    "product.updateItemAndSku",
	"xiaohongshu_store.upload_material":                "material.uploadMaterial",
	"xiaohongshu_store.list_materials":                 "material.queryMaterial",
	"xiaohongshu_store.search_brands":                  "common.brandSearch",
	"xiaohongshu_store.list_carriage_templates":        "common.getCarriageTemplateList",
	"xiaohongshu_store.list_logistics_plans":           "common.getLogisticsList",
	"xiaohongshu_store.list_address_records":           "common.getAddressRecord",
}

type xiaohongshuField struct {
	Out   string
	In    string
	Array bool
	Count bool
}

var xiaohongshuOutputs = map[string][]xiaohongshuField{
	"xiaohongshu_store.refresh_token":                  {{Out: "token"}},
	"xiaohongshu_store.list_orders":                    {{Out: "orders", In: "orderList", Array: true}, {Out: "total", In: "total", Count: true}, {Out: "pageNo", In: "pageNo"}, {Out: "pageSize", In: "pageSize"}},
	"xiaohongshu_store.get_order":                      {{Out: "order"}},
	"xiaohongshu_store.get_order_receiver_info":        {{Out: "receivers", In: "receiverInfos", Array: true}},
	"xiaohongshu_store.get_order_tracking":             {{Out: "packages", In: "orderTrackInfos", Array: true}},
	"xiaohongshu_store.get_order_declare_info":         {{Out: "declarations", In: "orderDeclareInfos", Array: true}},
	"xiaohongshu_store.list_supported_ports":           {{Out: "platformPorts", In: "platSupportCustoms", Array: true}, {Out: "sellerPorts", In: "sellerSupportCustoms", Array: true}},
	"xiaohongshu_store.list_after_sales":               {{Out: "afterSales", In: "afterSaleBasicInfos", Array: true}, {Out: "total", In: "totalCount", Count: true}, {Out: "pageNo", In: "pageNo"}, {Out: "pageSize", In: "pageSize"}},
	"xiaohongshu_store.get_after_sale":                 {{Out: "afterSale", In: "afterSaleInfo"}},
	"xiaohongshu_store.list_after_sale_reject_reasons": {{Out: "reasons", In: "rejectReasons", Array: true}},
	"xiaohongshu_store.list_items":                     {{Out: "items", In: "hits", Array: true}, {Out: "total", In: "total", Count: true}, {Out: "pageNo", In: "currentPage"}, {Out: "pageSize", In: "pageSize"}},
	"xiaohongshu_store.search_items":                   {{Out: "items", In: "itemDetailV3s", Array: true}, {Out: "total", In: "total", Count: true}, {Out: "pageNo", In: "currentPage"}, {Out: "pageSize", In: "pageSize"}},
	"xiaohongshu_store.get_item":                       {{Out: "item", In: "itemInfo"}, {Out: "skus", In: "skuInfos", Array: true}, {Out: "total", In: "total"}},
	"xiaohongshu_store.get_sku_stock":                  {{Out: "stock"}},
	"xiaohongshu_store.sync_sku_stock":                 {{Out: "stock"}},
	"xiaohongshu_store.adjust_sku_stock":               {{Out: "stock"}},
	"xiaohongshu_store.list_item_skus":                 {{Out: "items", In: "data", Array: true}, {Out: "total", In: "total", Count: true}, {Out: "pageNo", In: "pageNO"}, {Out: "pageSize", In: "pageSize"}},
	"xiaohongshu_store.create_item":                    {{Out: "item"}},
	"xiaohongshu_store.update_item":                    {{Out: "item"}},
	"xiaohongshu_store.upload_material":                {{Out: "material"}},
	"xiaohongshu_store.list_materials":                 {{Out: "materials", In: "materialDetailList", Array: true}},
	"xiaohongshu_store.search_brands":                  {{Out: "brands", In: "brands", Array: true}},
	"xiaohongshu_store.list_carriage_templates":        {{Out: "templates", In: "carriageTemplateList", Array: true}, {Out: "total", In: "totalCount", Count: true}},
	"xiaohongshu_store.list_logistics_plans":           {{Out: "plans", In: "logisticsPlans", Array: true}},
	"xiaohongshu_store.list_address_records":           {{Out: "addresses", In: "sellerAddressRecordList", Array: true}, {Out: "total", In: "total", Count: true}},
	"xiaohongshu_store.list_categories":                {{Out: "categories", In: "categoryV3s", Array: true}},
	"xiaohongshu_store.get_category_attributes":        {{Out: "attributes", In: "attributeV3s", Array: true}},
	"xiaohongshu_store.list_express_companies":         {{Out: "companies", In: "expressCompanyInfos", Array: true}},
}

var xiaohongshuSuccessActions = map[string]bool{
	"xiaohongshu_store.modify_order_remark":        true,
	"xiaohongshu_store.deliver_order":              true,
	"xiaohongshu_store.modify_order_express":       true,
	"xiaohongshu_store.audit_after_sale":           true,
	"xiaohongshu_store.confirm_after_sale_receive": true,
	"xiaohongshu_store.ship_after_sale_exchange":   true,
	"xiaohongshu_store.set_sku_availability":       true,
}

type xiaohongshuExecutor struct {
	client  *http.Client
	baseURL string
}

func NewXiaohongshuStoreExecutor() *xiaohongshuExecutor {
	return &xiaohongshuExecutor{client: http.DefaultClient, baseURL: xiaohongshuBaseURL}
}

func (e *xiaohongshuExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	method, ok := xiaohongshuMethods[req.ActionID]
	if !ok {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	credential, err := xiaohongshuReadCredential(req.Credentials)
	if err != nil {
		return nil, err
	}
	parameters, err := xiaohongshuParameters(req.ActionID, req.Input)
	if err != nil {
		return nil, err
	}
	if req.ActionID == "xiaohongshu_store.refresh_token" && credential.RefreshToken == "" {
		return nil, contract.Errorf(contract.ErrInvalidInput, "A refresh token must be configured on the connection to use refresh_token.")
	}

	timestamp := strconv.FormatInt(time.Now().Unix(), 10)
	signBase := fmt.Sprintf("%s?appId=%s&timestamp=%s&version=%s", method, credential.AppID, timestamp, xiaohongshuAPIVersion)
	sum := md5.Sum([]byte(signBase + credential.AppSecret))
	body := xiaohongshuCompactMap(parameters)
	body["appId"] = credential.AppID
	body["timestamp"] = timestamp
	body["version"] = xiaohongshuAPIVersion
	body["method"] = method
	body["sign"] = hex.EncodeToString(sum[:])
	if req.ActionID == "xiaohongshu_store.refresh_token" {
		body["refreshToken"] = credential.RefreshToken
	} else {
		body["accessToken"] = credential.AccessToken
	}

	base := e.baseURL
	if base == "" {
		base = xiaohongshuBaseURL
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: http.MethodPost, URL: base, Body: body,
		Headers: map[string]string{"accept": "application/json", "content-type": "application/json"},
	})
	secrets := []string{credential.AppSecret, credential.AccessToken, credential.RefreshToken}
	if err != nil {
		return nil, providers.ProviderRedactAll(err, secrets...)
	}
	payload, _ := providers.ProviderJSONValue(raw)
	object, _ := payload.(map[string]any)
	if status < 200 || status >= 300 || !xiaohongshuSuccess(object) {
		return nil, providers.ProviderRedactAll(xiaohongshuStatusError(status, object), secrets...)
	}
	data, err := xiaohongshuUnwrap(object["data"])
	if err != nil {
		return nil, providers.ProviderRedactAll(err, secrets...)
	}
	out, err := xiaohongshuNormalizeOutput(req.ActionID, data)
	if err != nil {
		return nil, providers.ProviderRedactAll(err, secrets...)
	}
	return out, nil
}

func xiaohongshuReadCredential(raw string) (xiaohongshuCredential, error) {
	var credential xiaohongshuCredential
	if strings.TrimSpace(raw) == "" {
		return credential, contract.Errorf(contract.ErrCredentialInvalid, "The Xiaohongshu Store Connection credential is required.")
	}
	if err := json.Unmarshal([]byte(raw), &credential); err != nil {
		return credential, contract.Errorf(contract.ErrCredentialInvalid, "The Xiaohongshu Store Connection credential must be a JSON object.")
	}
	credential.AppID = strings.TrimSpace(credential.AppID)
	credential.AppSecret = strings.TrimSpace(credential.AppSecret)
	credential.AccessToken = strings.TrimSpace(credential.AccessToken)
	credential.RefreshToken = strings.TrimSpace(credential.RefreshToken)
	if credential.AppID == "" || credential.AppSecret == "" || credential.AccessToken == "" {
		return credential, contract.Errorf(contract.ErrCredentialInvalid, "appId, appSecret and accessToken are required.")
	}
	return credential, nil
}

func xiaohongshuCompactMap(values map[string]any) map[string]any {
	out := make(map[string]any, len(values))
	for key, value := range values {
		if value != nil {
			out[key] = value
		}
	}
	return out
}

func xiaohongshuSuccess(object map[string]any) bool {
	if object == nil {
		return false
	}
	if success, ok := object["success"].(bool); ok && !success {
		return false
	}
	code, hasCode := providers.ProviderInteger(object["error_code"])
	if !hasCode {
		code, hasCode = providers.ProviderInteger(object["errorCode"])
	}
	if success, ok := object["success"].(bool); ok && success {
		return object["data"] != nil || !hasCode || code == 0
	}
	return hasCode && code == 0
}

func xiaohongshuUnwrap(data any) (any, error) {
	object, ok := data.(map[string]any)
	if !ok {
		return data, nil
	}
	success, hasSuccess := object["success"].(bool)
	code, hasCode := providers.ProviderInteger(object["code"])
	if !hasSuccess || !hasCode {
		return data, nil
	}
	if !success || code != 0 {
		message, _ := object["msg"].(string)
		if message == "" {
			message = "Xiaohongshu request failed"
		}
		return nil, contract.Errorf(contract.ErrProviderRequest, "[%d] %s", code, message)
	}
	return object["data"], nil
}

func xiaohongshuStatusError(status int, object map[string]any) error {
	message := ""
	code := 0
	hasCode := false
	if object != nil {
		for _, key := range []string{"error_msg", "errorMsg", "msg", "message"} {
			if text, ok := object[key].(string); ok && strings.TrimSpace(text) != "" {
				message = strings.TrimSpace(text)
				break
			}
		}
		if value, ok := providers.ProviderInteger(object["error_code"]); ok {
			code, hasCode = value, true
		} else if value, ok := providers.ProviderInteger(object["errorCode"]); ok {
			code, hasCode = value, true
		}
	}
	if message == "" {
		message = http.StatusText(status)
		if message == "" {
			message = "Xiaohongshu request failed"
		}
	}
	if hasCode {
		message = fmt.Sprintf("[%d] %s", code, message)
	}
	if status == http.StatusTooManyRequests || code == -9013 || strings.Contains(message, "限流") {
		return &contract.RuntimeError{Code: "rate_limited", Status: http.StatusTooManyRequests, Message: message}
	}
	if status == http.StatusUnauthorized || status == http.StatusForbidden || code == 401 || status == 400 {
		return contract.Errorf(contract.ErrInvalidInput, "%s", message)
	}
	return providers.ProviderStatusError(status, message)
}

func xiaohongshuNormalizeOutput(action string, data any) (any, error) {
	if xiaohongshuSuccessActions[action] {
		return map[string]any{"success": true}, nil
	}
	if action == "xiaohongshu_store.resend_payment_record" {
		message := ""
		if object, ok := data.(map[string]any); ok {
			message, _ = object["msg"].(string)
			if failed, ok := object["success"].(bool); ok && !failed && message == "" {
				return nil, contract.Errorf(contract.ErrProviderRequest, "Xiaohongshu rejected the resend request.")
			}
		}
		if message == "" {
			if text, ok := data.(string); ok {
				message = text
			} else {
				message = "Xiaohongshu accepted the resend request"
			}
		}
		return map[string]any{"message": message}, nil
	}
	object, _ := data.(map[string]any)
	if action == "xiaohongshu_store.list_after_sale_reject_reasons" {
		items, ok := data.([]any)
		if !ok && object != nil {
			items, _ = object["rejectReasons"].([]any)
		}
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Xiaohongshu returned an invalid reject reason list.")
		}
		return map[string]any{"reasons": items}, nil
	}
	fields := xiaohongshuOutputs[action]
	out := map[string]any{}
	for _, field := range fields {
		value := data
		if field.In != "" && object != nil {
			value = object[field.In]
		}
		switch {
		case field.Array:
			items, ok := value.([]any)
			if !ok {
				return nil, contract.Errorf(contract.ErrProviderRequest, "Xiaohongshu returned an invalid %s.", field.Out)
			}
			out[field.Out] = items
		case field.Count:
			number, ok := providers.ProviderInteger(value)
			if !ok || number < 0 {
				return nil, contract.Errorf(contract.ErrProviderRequest, "Xiaohongshu returned an invalid %s.", field.Out)
			}
			out[field.Out] = number
		case field.In != "":
			if object == nil || value == nil {
				return nil, contract.Errorf(contract.ErrProviderRequest, "Xiaohongshu returned an invalid %s.", field.Out)
			}
			out[field.Out] = value
		default:
			if object == nil {
				return nil, contract.Errorf(contract.ErrProviderRequest, "Xiaohongshu returned an invalid %s.", field.Out)
			}
			out[field.Out] = value
		}
	}
	if action == "xiaohongshu_store.get_item" {
		if _, ok := out["total"]; !ok {
			out["total"] = 0
		}
	}
	if action == "xiaohongshu_store.get_after_sale" {
		if _, ok := out["afterSale"].(map[string]any); !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Xiaohongshu returned an invalid after-sale record.")
		}
	}
	if field, ok := map[string]xiaohongshuField{
		"xiaohongshu_store.list_orders":      {"pageNo", "pageNo", false, false},
		"xiaohongshu_store.list_after_sales": {"pageNo", "pageNo", false, false},
		"xiaohongshu_store.list_items":       {"pageNo", "currentPage", false, false},
		"xiaohongshu_store.search_items":     {"pageNo", "currentPage", false, false},
		"xiaohongshu_store.list_item_skus":   {"pageNo", "pageNO", false, false},
	}[action]; ok {
		if number, ok := providers.ProviderInteger(object[field.In]); ok {
			out[field.Out] = number
		} else {
			out[field.Out] = 1
		}
	}
	if _, ok := map[string]bool{
		"xiaohongshu_store.list_orders": true, "xiaohongshu_store.list_after_sales": true,
		"xiaohongshu_store.list_items": true, "xiaohongshu_store.search_items": true,
		"xiaohongshu_store.list_item_skus": true,
	}[action]; ok {
		if number, ok := providers.ProviderInteger(object["pageSize"]); ok {
			out["pageSize"] = number
		} else {
			out["pageSize"] = 50
		}
	}
	return out, nil
}

func xiaohongshuParameters(action string, input map[string]any) (map[string]any, error) {
	compact := xiaohongshuCompactMap
	str := func(name string) (string, error) { return providers.ProviderInputString(input, name) }
	integer := func(name string) (int, bool, error) { return providers.ProviderOptionalInt(input, name) }
	requiredInt := func(name string) (int, error) {
		value, ok, err := integer(name)
		if err != nil || !ok {
			return 0, contract.Errorf(contract.ErrInvalidInput, "%s must be an integer.", name)
		}
		return value, nil
	}
	boolValue := func(name string) any {
		if b, ok := input[name].(bool); ok {
			return b
		}
		return nil
	}
	stringsSlice := func(name string) ([]any, bool, error) {
		items, ok := input[name].([]any)
		if !ok {
			return nil, false, nil
		}
		out := make([]any, 0, len(items))
		for _, item := range items {
			text, ok := item.(string)
			if !ok {
				return nil, false, contract.Errorf(contract.ErrInvalidInput, "%s must be an array of strings.", name)
			}
			out = append(out, text)
		}
		return out, true, nil
	}
	pickStrings := func(names ...string) map[string]any {
		out := map[string]any{}
		for _, name := range names {
			if text, ok := input[name].(string); ok && text != "" {
				out[name] = text
			}
		}
		return out
	}
	pickInts := func(names ...string) map[string]any {
		out := map[string]any{}
		for _, name := range names {
			if n, ok, err := integer(name); err == nil && ok {
				out[name] = n
			}
		}
		return out
	}
	pickBools := func(names ...string) map[string]any {
		out := map[string]any{}
		for _, name := range names {
			if value := boolValue(name); value != nil {
				out[name] = value
			}
		}
		return out
	}
	page := func(defaultSize int) map[string]any {
		pageNo, ok, err := integer("pageNo")
		if err != nil || !ok {
			pageNo = 1
		}
		pageSize, ok, err := integer("pageSize")
		if err != nil || !ok {
			pageSize = defaultSize
		}
		return map[string]any{"pageNo": pageNo, "pageSize": pageSize}
	}

	switch action {
	case "xiaohongshu_store.refresh_token", "xiaohongshu_store.list_supported_ports",
		"xiaohongshu_store.list_express_companies", "xiaohongshu_store.list_logistics_plans":
		return map[string]any{}, nil
	case "xiaohongshu_store.list_orders":
		timeType, _, err := integer("timeType")
		if err != nil || (timeType != 1 && timeType != 2) {
			return nil, contract.Errorf(contract.ErrInvalidInput, "timeType must be 1 (creation time) or 2 (update time).")
		}
		startTime, err := requiredInt("startTime")
		if err != nil {
			return nil, err
		}
		endTime, err := requiredInt("endTime")
		if err != nil {
			return nil, err
		}
		if err := xiaohongshuTimeWindow(timeType, startTime, endTime, 1); err != nil {
			return nil, err
		}
		out := compact(map[string]any{"timeType": timeType, "startTime": startTime, "endTime": endTime})
		for k, v := range pickInts("orderType", "orderStatus") {
			out[k] = v
		}
		for k, v := range page(50) {
			out[k] = v
		}
		return out, nil
	case "xiaohongshu_store.get_order", "xiaohongshu_store.get_order_tracking", "xiaohongshu_store.get_order_declare_info":
		id, err := str("orderId")
		if err != nil {
			return nil, err
		}
		return map[string]any{"orderId": id}, nil
	case "xiaohongshu_store.get_order_receiver_info":
		items, ok := input["receiverQueries"].([]any)
		if !ok || len(items) < 1 || len(items) > 20 {
			return nil, contract.Errorf(contract.ErrInvalidInput, "receiverQueries must contain between 1 and 20 entries.")
		}
		queries := make([]any, 0, len(items))
		for _, item := range items {
			record, ok := item.(map[string]any)
			if !ok {
				return nil, contract.Errorf(contract.ErrInvalidInput, "receiverQueries must contain objects.")
			}
			orderID, err := providers.ProviderInputString(record, "orderId")
			if err != nil {
				return nil, err
			}
			addressID, err := providers.ProviderInputString(record, "openAddressId")
			if err != nil {
				return nil, err
			}
			queries = append(queries, map[string]any{"orderId": orderID, "openAddressId": addressID})
		}
		isReturn := false
		if b, ok := input["isReturn"].(bool); ok {
			isReturn = b
		}
		return map[string]any{"receiverQueries": queries, "isReturn": isReturn}, nil
	case "xiaohongshu_store.modify_order_remark":
		orderID, err := str("orderId")
		if err != nil {
			return nil, err
		}
		note, err := str("sellerMarkNote")
		if err != nil {
			return nil, err
		}
		operator, err := str("operator")
		if err != nil {
			return nil, err
		}
		priority, err := requiredInt("sellerMarkPriority")
		if err != nil {
			return nil, err
		}
		return map[string]any{"orderId": orderID, "sellerMarkNote": note, "operator": operator, "sellerMarkPriority": priority}, nil
	case "xiaohongshu_store.deliver_order":
		orderID, err := str("orderId")
		if err != nil {
			return nil, err
		}
		expressNo, err := str("expressNo")
		if err != nil {
			return nil, err
		}
		companyCode, err := str("expressCompanyCode")
		if err != nil {
			return nil, err
		}
		unpack, hasUnpack := input["unpack"].(bool)
		skuIDs, hasSkus, err := stringsSlice("skuIdList")
		if err != nil {
			return nil, err
		}
		if unpack && (!hasSkus || len(skuIDs) == 0) {
			return nil, contract.Errorf(contract.ErrInvalidInput, "skuIdList is required when unpack is true.")
		}
		out := compact(map[string]any{
			"orderId": orderID, "expressNo": expressNo, "expressCompanyCode": companyCode,
			"unpack": boolValue("unpack"), "skuIdList": skuIDs,
		})
		for k, v := range pickStrings("expressCompanyName", "returnAddressId") {
			out[k] = v
		}
		for k, v := range pickInts("deliveringTime") {
			out[k] = v
		}
		if record, ok := input["skuIdentifyCodeInfo"].(map[string]any); ok {
			out["skuIdentifyCodeInfo"] = record
		}
		_ = hasUnpack
		return out, nil
	case "xiaohongshu_store.modify_order_express":
		out := map[string]any{}
		for _, name := range []string{"orderId", "expressNo", "expressCompanyCode", "expressCompanyName"} {
			value, err := str(name)
			if err != nil {
				return nil, err
			}
			out[name] = value
		}
		for k, v := range pickInts("deliveryOrderIndex") {
			out[k] = v
		}
		for k, v := range pickStrings("oldExpressNo") {
			out[k] = v
		}
		if list, ok, err := stringsSlice("expressUrlProofList"); err != nil {
			return nil, err
		} else if ok {
			out["expressUrlProofList"] = list
		}
		return out, nil
	case "xiaohongshu_store.resend_payment_record":
		orderID, err := str("orderId")
		if err != nil {
			return nil, err
		}
		customsType, err := str("customsType")
		if err != nil {
			return nil, err
		}
		return map[string]any{"orderId": orderID, "customsType": customsType}, nil
	case "xiaohongshu_store.list_after_sales":
		orderID := providers.ProviderOptionalString(input, "orderId")
		timeType, hasTimeType, err := integer("timeType")
		if err != nil {
			return nil, err
		}
		startTime, hasStart, err := integer("startTime")
		if err != nil {
			return nil, err
		}
		endTime, hasEnd, err := integer("endTime")
		if err != nil {
			return nil, err
		}
		if orderID == "" {
			if !hasTimeType || !hasStart || !hasEnd {
				return nil, contract.Errorf(contract.ErrInvalidInput, "list_after_sales requires an orderId, or timeType together with startTime and endTime.")
			}
			if err := xiaohongshuTimeWindow(timeType, startTime, endTime, 1000); err != nil {
				return nil, err
			}
		}
		out := compact(map[string]any{"orderId": orderID, "timeType": timeType, "startTime": startTime, "endTime": endTime})
		for k, v := range page(50) {
			out[k] = v
		}
		if out["pageNo"].(int)*out["pageSize"].(int) > 50000 {
			return nil, contract.Errorf(contract.ErrInvalidInput, "pageNo multiplied by pageSize cannot exceed 50000.")
		}
		for _, name := range []string{"statuses", "returnTypes"} {
			if items, ok := input[name].([]any); ok {
				ints := make([]any, 0, len(items))
				for _, item := range items {
					if n, ok := providers.ProviderInteger(item); ok {
						ints = append(ints, n)
					}
				}
				if len(ints) > 0 {
					out[name] = ints
				}
			}
		}
		return out, nil
	case "xiaohongshu_store.get_after_sale":
		id, err := str("returnsId")
		if err != nil {
			return nil, err
		}
		out := map[string]any{"returnsId": id}
		if b, ok := input["needNegotiateRecord"].(bool); ok {
			out["needNegotiateRecord"] = b
		}
		return out, nil
	case "xiaohongshu_store.audit_after_sale":
		action, err := xiaohongshuAction(input)
		if err != nil {
			return nil, err
		}
		id, err := str("returnsId")
		if err != nil {
			return nil, err
		}
		reason, hasReason, err := integer("reason")
		if err != nil {
			return nil, err
		}
		addressID, hasAddress, err := integer("sellerAddressRecordId")
		if err != nil {
			return nil, err
		}
		if action == 3 && !hasReason {
			return nil, contract.Errorf(contract.ErrInvalidInput, "reason is required when rejecting an after-sale request (action 3).")
		}
		if action == 2 && !hasAddress {
			return nil, contract.Errorf(contract.ErrInvalidInput, "sellerAddressRecordId is required when agreeing to a return shipment (action 2).")
		}
		out := compact(map[string]any{"returnsId": id, "action": action, "reason": reason, "description": input["description"], "message": input["message"]})
		if hasAddress {
			out["receiverInfo"] = map[string]any{"sellerAddressRecordId": addressID}
		}
		if list, ok, err := stringsSlice("droneSnCodes"); err != nil {
			return nil, err
		} else if ok {
			out["droneSnCodes"] = list
		}
		return out, nil
	case "xiaohongshu_store.confirm_after_sale_receive":
		action, err := xiaohongshuAction(input)
		if err != nil {
			return nil, err
		}
		id, err := str("returnsId")
		if err != nil {
			return nil, err
		}
		reason, hasReason, err := integer("reason")
		if err != nil {
			return nil, err
		}
		if action == 2 && !hasReason {
			return nil, contract.Errorf(contract.ErrInvalidInput, "reason is required when rejecting receipt (action 2).")
		}
		out := compact(map[string]any{"returnsId": id, "action": action, "reason": reason, "description": input["description"]})
		if list, ok, err := stringsSlice("droneSnCodes"); err != nil {
			return nil, err
		} else if ok {
			out["droneSnCodes"] = list
		}
		return out, nil
	case "xiaohongshu_store.ship_after_sale_exchange":
		out := map[string]any{}
		for _, name := range []string{"returnsId", "expressCompanyCode", "expressNo"} {
			value, err := str(name)
			if err != nil {
				return nil, err
			}
			out[name] = value
		}
		return out, nil
	case "xiaohongshu_store.list_after_sale_reject_reasons":
		id, err := str("returnsId")
		if err != nil {
			return nil, err
		}
		reasonType, err := requiredInt("rejectReasonType")
		if err != nil {
			return nil, err
		}
		return map[string]any{"returnsId": id, "rejectReasonType": reasonType}, nil
	case "xiaohongshu_store.list_items", "xiaohongshu_store.list_item_skus":
		out := compact(pickStrings("id", "barcode", "lastId"))
		for k, v := range pickInts("createTimeFrom", "createTimeTo", "updateTimeFrom", "updateTimeTo", "stockGte", "stockLte") {
			out[k] = v
		}
		for k, v := range pickBools("buyable", "freeze", "singlePackOnly", "isChannel") {
			out[k] = v
		}
		if action == "xiaohongshu_store.list_items" {
			if value, ok := input["skucode"].(string); ok && value != "" {
				out["skucode"] = value
			}
		} else if value, ok := input["scSkucode"].(string); ok && value != "" {
			out["scSkucode"] = value
		}
		for k, v := range page(50) {
			out[k] = v
		}
		return out, nil
	case "xiaohongshu_store.search_items":
		search := pickStrings("keyword", "lastId")
		for k, v := range pickInts("createTimeFrom", "createTimeTo") {
			search[k] = v
		}
		if b, ok := input["buyable"].(bool); ok {
			search["buyable"] = b
		}
		if list, ok, err := stringsSlice("keywords"); err != nil {
			return nil, err
		} else if ok {
			search["keywords"] = list
		}
		out := page(50)
		out["searchParam"] = compact(search)
		return out, nil
	case "xiaohongshu_store.get_item":
		id, err := str("itemId")
		if err != nil {
			return nil, err
		}
		return compact(map[string]any{"itemId": id, "pageNo": input["pageNo"], "pageSize": input["pageSize"]}), nil
	case "xiaohongshu_store.set_sku_availability":
		id, err := str("skuId")
		if err != nil {
			return nil, err
		}
		available, ok := input["available"].(bool)
		if !ok {
			return nil, contract.Errorf(contract.ErrInvalidInput, "available must be a boolean.")
		}
		return map[string]any{"skuId": id, "available": available}, nil
	case "xiaohongshu_store.get_sku_stock":
		id, err := str("skuId")
		if err != nil {
			return nil, err
		}
		return map[string]any{"skuId": id}, nil
	case "xiaohongshu_store.sync_sku_stock", "xiaohongshu_store.adjust_sku_stock":
		id, err := str("skuId")
		if err != nil {
			return nil, err
		}
		qty, err := requiredInt("qty")
		if err != nil {
			return nil, err
		}
		if action == "xiaohongshu_store.sync_sku_stock" && qty < 0 {
			return nil, contract.Errorf(contract.ErrInvalidInput, "sync_sku_stock qty must be a non-negative total stock.")
		}
		return map[string]any{"skuId": id, "qty": qty}, nil
	case "xiaohongshu_store.create_item", "xiaohongshu_store.update_item":
		return xiaohongshuItemParameters(action == "xiaohongshu_store.update_item", input)
	case "xiaohongshu_store.upload_material":
		name, err := str("name")
		if err != nil {
			return nil, err
		}
		typ, err := str("type")
		if err != nil {
			return nil, err
		}
		content, err := str("contentBase64")
		if err != nil {
			return nil, err
		}
		return map[string]any{"name": name, "type": typ, "materialContent": content}, nil
	case "xiaohongshu_store.list_materials":
		out := compact(pickStrings("materialId", "name", "type"))
		for k, v := range pickInts("status", "createTimeFrom", "createTimeTo") {
			out[k] = v
		}
		if b, ok := input["ascByCreateTime"].(bool); ok {
			out["ascByCreateTime"] = b
		}
		for k, v := range page(50) {
			out[k] = v
		}
		return out, nil
	case "xiaohongshu_store.search_brands":
		categoryID, err := str("categoryId")
		if err != nil {
			return nil, err
		}
		out := page(20)
		out["categoryId"] = categoryID
		if keyword, ok := input["keyword"].(string); ok && keyword != "" {
			out["keyword"] = keyword
		}
		return out, nil
	case "xiaohongshu_store.list_carriage_templates", "xiaohongshu_store.list_address_records":
		out := page(20)
		out["pageIndex"] = out["pageNo"]
		delete(out, "pageNo")
		return out, nil
	case "xiaohongshu_store.list_categories":
		return compact(pickStrings("categoryId")), nil
	case "xiaohongshu_store.get_category_attributes":
		categoryID, err := str("categoryId")
		if err != nil {
			return nil, err
		}
		return map[string]any{"categoryId": categoryID}, nil
	}
	return map[string]any{}, nil
}

func xiaohongshuItemParameters(update bool, input map[string]any) (map[string]any, error) {
	images, ok := input["images"].([]any)
	if !ok || len(images) == 0 {
		return nil, contract.Errorf(contract.ErrInvalidInput, "images must be a non-empty array.")
	}
	skuField := "createSkuList"
	if update {
		skuField = "updateSkuList"
	}
	skus, ok := input[skuField].([]any)
	if !ok || len(skus) == 0 {
		return nil, contract.Errorf(contract.ErrInvalidInput, "%s must be a non-empty array.", skuField)
	}
	out := map[string]any{"images": images, skuField: skus}
	if update {
		id, err := providers.ProviderInputString(input, "itemId")
		if err != nil {
			return nil, err
		}
		out["itemId"] = id
	}
	for _, name := range []string{"name", "categoryId", "shippingTemplateId", "brandId", "articleNo", "description", "itemShortTitle"} {
		if text, ok := input[name].(string); ok && text != "" {
			out[name] = text
		}
	}
	if n, ok, err := providers.ProviderOptionalInt(input, "shippingGrossWeight"); err == nil && ok {
		out["shippingGrossWeight"] = n
	}
	if n, ok, err := providers.ProviderOptionalInt(input, "deliveryMode"); err == nil && ok {
		out["deliveryMode"] = n
	}
	if n, ok, err := providers.ProviderOptionalInt(input, "freeReturn"); err == nil && ok {
		out["freeReturn"] = n
	}
	for _, name := range []string{"attributes", "videos", "imageDescriptions"} {
		if items, ok := input[name].([]any); ok && len(items) > 0 {
			out[name] = items
		}
	}
	if list, ok := input["variantIds"].([]any); ok {
		values := make([]any, 0, len(list))
		for _, item := range list {
			if text, ok := item.(string); ok {
				values = append(values, text)
			}
		}
		if len(values) > 0 {
			out["variantIds"] = values
		}
	}
	if update {
		if items, ok := input["createSkuList"].([]any); ok && len(items) > 0 {
			out["createSkuList"] = items
		}
		if list, ok := input["deleteSkuIdList"].([]any); ok {
			values := make([]any, 0, len(list))
			for _, item := range list {
				if text, ok := item.(string); ok {
					values = append(values, text)
				}
			}
			if len(values) > 0 {
				out["deleteSkuIdList"] = values
			}
		}
	}
	return out, nil
}

func xiaohongshuAction(input map[string]any) (int, error) {
	value, ok, err := providers.ProviderOptionalInt(input, "action")
	if err != nil || !ok || value < 1 || value > 3 {
		return 0, contract.Errorf(contract.ErrInvalidInput, "action must be 1, 2, or 3.")
	}
	return value, nil
}

func xiaohongshuTimeWindow(timeType, start, end, units int) error {
	if end <= start {
		return contract.Errorf(contract.ErrInvalidInput, "endTime must be later than startTime.")
	}
	seconds := (end - start) / units
	if timeType == 1 && seconds > 24*60*60 {
		return contract.Errorf(contract.ErrInvalidInput, "The creation-time window cannot exceed 24 hours.")
	}
	if timeType == 2 && seconds > 30*60 {
		return contract.Errorf(contract.ErrInvalidInput, "The update-time window cannot exceed 30 minutes.")
	}
	return nil
}
