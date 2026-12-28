package productivity

import (
	"context"
	"crypto/md5"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"

	"app/services/contract"
	"app/services/providers"
)

const wangdianBaseURL = "https://api.wangdian.cn/openapi2"

type wangdianCredential struct {
	SID       string `json:"sid"`
	AppKey    string `json:"appKey"`
	AppSecret string `json:"appSecret"`
}

type wangdianAction struct {
	Endpoint string
	Response string
	Output   string
	Optional bool
}

var wangdianActions = map[string]wangdianAction{
	"wangdian.list_shops":           {Endpoint: "shop.php", Response: "shoplist", Output: "shops"},
	"wangdian.list_warehouses":      {Endpoint: "warehouse_query.php", Response: "warehouses", Output: "warehouses"},
	"wangdian.list_goods":           {Endpoint: "goods_query.php", Response: "goods_list", Output: "goods"},
	"wangdian.list_inventory":       {Endpoint: "stock_query.php", Response: "stocks", Output: "inventory"},
	"wangdian.list_orders":          {Endpoint: "trade_query.php", Response: "trades", Output: "orders", Optional: true},
	"wangdian.list_sales_stockouts": {Endpoint: "stockout_order_query_trade.php", Response: "stockout_list", Output: "stockouts", Optional: true},
	"wangdian.list_refunds":         {Endpoint: "refund_query.php", Response: "refunds", Output: "refunds", Optional: true},
}

type wangdianExecutor struct {
	client  *http.Client
	baseURL string
}

func NewWangdianExecutor() *wangdianExecutor {
	return &wangdianExecutor{client: http.DefaultClient, baseURL: wangdianBaseURL}
}

func (e *wangdianExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	action, ok := wangdianActions[req.ActionID]
	if !ok {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	var credential wangdianCredential
	if strings.TrimSpace(req.Credentials) == "" {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The Wangdian ERP Connection credential is required.")
	}
	if err := json.Unmarshal([]byte(req.Credentials), &credential); err != nil {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The Wangdian ERP Connection credential must be a JSON object.")
	}
	credential.SID = strings.TrimSpace(credential.SID)
	credential.AppKey = strings.TrimSpace(credential.AppKey)
	credential.AppSecret = strings.TrimSpace(credential.AppSecret)
	if credential.SID == "" || credential.AppKey == "" || credential.AppSecret == "" {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "sid, appKey and appSecret are required.")
	}

	parameters := wangdianParameters(req.ActionID, req.Input)
	body := wangdianSignedBody(parameters, credential)
	base := strings.TrimRight(e.baseURL, "/")
	if base == "" {
		base = wangdianBaseURL
	}
	client := e.client
	if client == nil {
		client = http.DefaultClient
	}
	raw, status, err := providers.DoProviderCall(ctx, client, providers.ProviderCall{
		Method: http.MethodPost,
		URL:    base + "/" + action.Endpoint,
		Headers: map[string]string{
			"accept":       "application/json",
			"content-type": "application/x-www-form-urlencoded;charset=UTF-8",
		},
		RawBody: body,
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, credential.AppSecret)
	}
	payload, err := providers.ProviderJSONObject(raw, "Wangdian")
	if err != nil {
		return nil, providers.ProviderRedactError(err, credential.AppSecret)
	}
	code, present, err := providers.ProviderOptionalInt(payload, "code")
	if err != nil || !present {
		return nil, providers.ProviderRedactError(contract.Errorf(contract.ErrProviderRequest, "Wangdian returned an invalid response."), credential.AppSecret)
	}
	if status < 200 || status >= 300 || code != 0 {
		return nil, providers.ProviderRedactError(wangdianStatusError(status, code, raw), credential.AppSecret)
	}
	records := payload[action.Response]
	if records == nil && action.Optional {
		records = []any{}
	}
	list, ok := records.([]any)
	if !ok {
		return nil, providers.ProviderRedactError(contract.Errorf(contract.ErrProviderRequest, "Wangdian returned an invalid %s response.", action.Response), credential.AppSecret)
	}
	return map[string]any{action.Output: list, "totalCount": payload["total_count"]}, nil
}

func wangdianSignedBody(parameters map[string]string, credential wangdianCredential) string {
	values := map[string]string{}
	for name, value := range parameters {
		if name == "appkey" || name == "appsecret" || name == "sid" || name == "sign" || name == "timestamp" {
			continue
		}
		values[name] = value
	}
	values["appkey"] = credential.AppKey
	values["sid"] = credential.SID
	values["timestamp"] = strconv.FormatInt(time.Now().Unix(), 10)

	names := make([]string, 0, len(values))
	for name := range values {
		names = append(names, name)
	}
	sort.Strings(names)
	var canonical strings.Builder
	for _, name := range names {
		fmt.Fprintf(&canonical, "%02d-%s:%04d-%s;", len(name), name, len(values[name]), values[name])
	}
	text := strings.TrimSuffix(canonical.String(), ";") + credential.AppSecret
	sum := md5.Sum([]byte(text))
	values["sign"] = hex.EncodeToString(sum[:])

	query := url.Values{}
	for name, value := range values {
		query.Set(name, value)
	}

	return query.Encode()
}

func wangdianParameters(action string, input map[string]any) map[string]string {
	values := map[string]string{}
	set := func(name string, value any) {
		if value == nil {
			return
		}
		switch typed := value.(type) {
		case bool:
			if typed {
				values[name] = "1"
			} else {
				values[name] = "0"
			}
		case []any:
			parts := make([]string, 0, len(typed))
			for _, item := range typed {
				parts = append(parts, providers.ProviderStringValue(item))
			}
			values[name] = strings.Join(parts, ",")
		default:
			values[name] = providers.ProviderStringValue(value)
		}
	}
	for _, field := range []struct{ in, out string }{
		{"pageNo", "page_no"}, {"pageSize", "page_size"}, {"startTime", "start_time"}, {"endTime", "end_time"},
		{"shopNo", "shop_no"}, {"warehouseNo", "warehouse_no"}, {"specNo", "spec_no"}, {"goodsNo", "goods_no"},
		{"brandNo", "brand_no"}, {"className", "class_name"}, {"barcode", "barcode"},
		{"sourceTradeNo", "src_tid"}, {"logisticsNo", "logistics_no"}, {"status", "status"},
		{"sourceRefundNo", "src_refund_no"}, {"refundNo", "refund_no"}, {"stockoutNo", "stockout_no"},
	} {
		set(field.out, input[field.in])
	}
	if input["platformId"] != nil {
		set("platform_id", input["platformId"])
	}
	if input["platformIds"] != nil {
		set("platform_ids", input["platformIds"])
	}
	if input["warehouseType"] != nil {
		set("type", input["warehouseType"])
	}
	if input["subType"] != nil {
		set("sub_type", input["subType"])
	}
	if input["disabled"] != nil {
		set("is_disabled", input["disabled"])
	}
	if input["includeDeleted"] == true {
		values["deleted"] = "1"
	}
	if input["onlyExistingInventory"] == true {
		values["is_deleted"] = "1"
	}
	if input["includeDeletedGoods"] == true {
		values["spec_is_deleted"] = "1"
	}
	if input["shopNos"] != nil {
		set("shop_nos", input["shopNos"])
	}
	if input["logisticsState"] != nil {
		set("has_logistics_no", input["logisticsState"])
	}
	if input["fuzzySourceTradeNo"] != nil {
		set("is_fuzzy", input["fuzzySourceTradeNo"])
	}
	if input["includePaymentDetails"] != nil {
		set("src", input["includePaymentDetails"])
	}
	if input["calculateTaxBySku"] != nil {
		set("goodstax", input["calculateTaxBySku"])
	}
	if input["queryByModified"] != nil {
		set("is_by_modified", input["queryByModified"])
	}
	if input["includePositionDetails"] == true {
		values["is_no_position"] = "0"
	} else if input["includePositionDetails"] == false {
		values["is_no_position"] = "1"
	}
	if input["stockOnly"] != nil {
		set("fetch_stock_only", input["stockOnly"])
	}
	if input["processStatus"] != nil {
		set("process_status", input["processStatus"])
	}
	if input["timeType"] != nil {
		set("time_type", input["timeType"])
	}
	if input["returnLogisticsNo"] != nil {
		set("logistics_no", input["returnLogisticsNo"])
	}
	if input["tradeNo"] != nil {
		if action == "wangdian.list_sales_stockouts" {
			set("src_order_no", input["tradeNo"])
		} else {
			set("trade_no", input["tradeNo"])
		}
	}
	return values
}

func wangdianStatusError(status, code int, raw []byte) error {
	message := providers.ProviderJSONErrorMessage(raw, "message")
	if message == "" {
		message = fmt.Sprintf("Wangdian request failed with status %d", status)
	}
	lower := strings.ToLower(message)
	switch {
	case status == http.StatusTooManyRequests:
		return providers.ProviderStatusError(http.StatusTooManyRequests, message)
	case strings.Contains(message, "权限不足") || strings.Contains(message, "无仓库访问权限"):
		return providers.ProviderStatusError(http.StatusForbidden, message)
	case status == 401 || status == 403 || code == 2030 || code == 2060 || code == 2100 ||
		strings.Contains(message, "验证失败") || strings.Contains(message, "签名") ||
		strings.Contains(lower, "app auth fail") || strings.Contains(lower, "sid is not") ||
		strings.Contains(lower, "appkey") || strings.Contains(lower, "sign error") ||
		strings.Contains(lower, "invalid sign") || strings.Contains(lower, "sign is"):
		return &contract.RuntimeError{Code: "authorization_failed", Status: http.StatusUnauthorized, Message: message}
	case status == 400 || status == 422 || code == 1 || code == 100 || code == 2104:
		return contract.Errorf(contract.ErrInvalidInput, "%s", message)
	default:
		return providers.ProviderStatusError(http.StatusBadGateway, message)
	}
}
