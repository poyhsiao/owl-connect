package productivity

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"

	"app/services/contract"
	"app/services/providers"
)

const kuaimaiAPIBaseURL = "https://gw.superboss.cc"

var kuaimaiMethods = map[string]string{
	"kuaimai.refresh_session":      "open.token.refresh",
	"kuaimai.list_warehouses":      "erp.warehouse.list.query",
	"kuaimai.list_shops":           "erp.shop.list.query",
	"kuaimai.list_products":        "item.list.query",
	"kuaimai.get_product":          "item.single.get",
	"kuaimai.list_inventory":       "erp.item.warehouse.list.get",
	"kuaimai.list_orders":          "erp.trade.list.query",
	"kuaimai.list_sales_stockouts": "erp.trade.outstock.simple.query",
}

type kuaimaiCredential struct {
	AppKey       string `json:"appKey"`
	AppSecret    string `json:"appSecret"`
	AccessToken  string `json:"accessToken"`
	RefreshToken string `json:"refreshToken"`
}

type kuaimaiExecutor struct {
	client  *http.Client
	baseURL string
}

func NewKuaimaiExecutor() *kuaimaiExecutor {
	return &kuaimaiExecutor{client: http.DefaultClient, baseURL: kuaimaiAPIBaseURL}
}

func (e *kuaimaiExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	method, ok := kuaimaiMethods[req.ActionID]
	if !ok {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	var cred kuaimaiCredential
	if strings.TrimSpace(req.Credentials) == "" {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The kuaimai Connection credential is required.")
	}
	if err := json.Unmarshal([]byte(req.Credentials), &cred); err != nil {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The kuaimai Connection credential must be a JSON object.")
	}
	cred.AppKey = strings.TrimSpace(cred.AppKey)
	cred.AppSecret = strings.TrimSpace(cred.AppSecret)
	cred.AccessToken = strings.TrimSpace(cred.AccessToken)
	cred.RefreshToken = strings.TrimSpace(cred.RefreshToken)
	if cred.AppKey == "" || cred.AppSecret == "" || cred.AccessToken == "" || cred.RefreshToken == "" {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "kuaimai needs appKey, appSecret, accessToken and refreshToken.")
	}
	secrets := []string{cred.AppSecret, cred.AccessToken, cred.RefreshToken}

	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	params := kuaimaiActionParameters(req.ActionID, input)
	params["method"] = method
	if req.ActionID == "kuaimai.refresh_session" {
		params["refreshToken"] = cred.RefreshToken
	}
	params["appKey"] = cred.AppKey
	params["timestamp"] = time.Now().UTC().Add(8 * time.Hour).Format("2006-01-02 15:04:05")
	params["format"] = "json"
	params["version"] = "1.0"
	params["sign_method"] = "hmac-sha256"
	params["session"] = cred.AccessToken
	params["sign"] = kuaimaiSignature(params, cred.AppSecret)

	form := url.Values{}
	for key, value := range params {
		form.Set(key, value)
	}
	target := strings.TrimRight(e.baseURL, "/") + "/router"
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  http.MethodPost,
		URL:     target,
		Form:    form,
		Headers: map[string]string{"content-type": "application/x-www-form-urlencoded;charset=UTF-8"},
	})
	if err != nil {
		return nil, providers.ProviderRedactAll(err, secrets...)
	}
	payload, parseErr := providers.ProviderJSONObjectExact(raw, "Kuaimai")
	success, hasSuccess := payload["success"]
	message := providers.ProviderJSONErrorMessage(raw, "msg", "message", "detail")
	if status < 200 || status >= 300 || parseErr != nil || (hasSuccess && success == false) {
		code := providers.ProviderStringOrEmpty(payload["code"])
		detail := message
		if code != "" {
			detail = "[" + code + "] " + detail
		}
		if detail == "" {
			detail = "Kuaimai request failed with HTTP " + http.StatusText(status)
		}
		return nil, providers.ProviderRedactAll(providers.ProviderStatusError(status, detail), secrets...)
	}

	result, err := kuaimaiNormalizeOutput(req.ActionID, payload)
	if err != nil {
		return nil, providers.ProviderRedactAll(err, secrets...)
	}
	return result, nil
}

func kuaimaiSignature(params map[string]string, appSecret string) string {
	keys := make([]string, 0, len(params))
	for key := range params {
		if key != "sign" {
			keys = append(keys, key)
		}
	}
	sort.Strings(keys)
	var canonical strings.Builder
	for _, key := range keys {
		canonical.WriteString(key)
		canonical.WriteString(params[key])
	}
	mac := hmac.New(sha256.New, []byte(appSecret))
	_, _ = mac.Write([]byte(canonical.String()))
	return hex.EncodeToString(mac.Sum(nil))
}

func kuaimaiString(params map[string]string, input map[string]any, name string) {
	if value, ok := input[name]; ok && value != nil {
		params[name] = providers.ProviderStringValue(value)
	}
}

func kuaimaiCSV(params map[string]string, input map[string]any, inputKey, paramKey string) {
	if value, ok := input[inputKey]; ok && value != nil {
		if items, ok := value.([]any); ok {
			parts := make([]string, 0, len(items))
			for _, item := range items {
				parts = append(parts, providers.ProviderStringValue(item))
			}
			params[paramKey] = strings.Join(parts, ",")
		} else {
			params[paramKey] = providers.ProviderStringValue(value)
		}
	}
}

func kuaimaiBoolFlag(params map[string]string, input map[string]any, name string) {
	if value, ok := input[name].(bool); ok {
		if value {
			params[name] = "1"
		} else {
			params[name] = "0"
		}
	}
}

func kuaimaiTradeParameters(input map[string]any) map[string]string {
	params := map[string]string{}
	csvFields := map[string]string{
		"systemOrderIds":    "sid",
		"platformOrderIds":  "tid",
		"shopIds":           "userIds",
		"statuses":          "status",
		"tagIds":            "tagIds",
		"exceptionIds":      "exceptIds",
		"exceptionStatuses": "exceptionStatus",
		"orderTypes":        "types",
		"trackingNumbers":   "outSids",
	}
	for inputKey, paramKey := range csvFields {
		kuaimaiCSV(params, input, inputKey, paramKey)
	}
	for _, key := range []string{"timeType", "startTime", "endTime", "exceptionMatch", "buyerNick", "cursor"} {
		kuaimaiString(params, input, key)
	}
	if value, ok := input["archived"].(bool); ok && value {
		params["queryType"] = "1"
	} else {
		params["queryType"] = "0"
	}
	if value, ok := input["useCursor"].(bool); ok && value {
		params["useHasNext"] = "true"
	}
	kuaimaiPageParams(params, input, 20)
	return params
}

func kuaimaiPageParams(params map[string]string, input map[string]any, defaultSize int) {
	params["pageNo"] = "1"
	params["pageSize"] = strconv.Itoa(defaultSize)
	for _, key := range []string{"pageNo", "pageSize"} {
		if value, ok := input[key]; ok && value != nil {
			params[key] = providers.ProviderStringValue(value)
		}
	}
}

func kuaimaiActionParameters(action string, input map[string]any) map[string]string {
	switch action {
	case "kuaimai.refresh_session":
		return map[string]string{}
	case "kuaimai.list_warehouses":
		params := map[string]string{}
		for _, key := range []string{"code", "name", "id"} {
			kuaimaiString(params, input, key)
		}
		return params
	case "kuaimai.list_shops":
		params := map[string]string{}
		for _, key := range []string{"name", "id", "shortName"} {
			kuaimaiString(params, input, key)
		}
		kuaimaiPageParams(params, input, 20)
		return params
	case "kuaimai.list_products":
		params := map[string]string{}
		kuaimaiString(params, input, "activeStatus")
		kuaimaiString(params, input, "modifiedAfter")
		kuaimaiString(params, input, "modifiedBefore")
		kuaimaiString(params, input, "productType")
		kuaimaiString(params, input, "orderBy")
		kuaimaiBoolFlag(params, input, "includePurchaseLinks")
		params["whetherReturnPurchase"] = params["includePurchaseLinks"]
		delete(params, "includePurchaseLinks")
		kuaimaiPageParams(params, input, 40)
		return params
	case "kuaimai.get_product":
		params := map[string]string{}
		kuaimaiString(params, input, "systemProductId")
		if v := params["systemProductId"]; v != "" {
			delete(params, "systemProductId")
			params["sysItemId"] = v
		}
		kuaimaiString(params, input, "merchantProductCode")
		if v := params["merchantProductCode"]; v != "" {
			delete(params, "merchantProductCode")
			params["outerId"] = v
		}
		kuaimaiBoolFlag(params, input, "includePurchaseLinks")
		params["whetherReturnPurchase"] = params["includePurchaseLinks"]
		delete(params, "includePurchaseLinks")
		return params
	case "kuaimai.list_inventory":
		params := map[string]string{}
		kuaimaiString(params, input, "merchantProductCode")
		if v := params["merchantProductCode"]; v != "" {
			delete(params, "merchantProductCode")
			params["outerId"] = v
		}
		kuaimaiString(params, input, "merchantSkuCode")
		if v := params["merchantSkuCode"]; v != "" {
			delete(params, "merchantSkuCode")
			params["skuOuterId"] = v
		}
		kuaimaiPageParams(params, input, 20)
		return params
	default:
		return kuaimaiTradeParameters(input)
	}
}

func kuaimaiRequireList(payload map[string]any, key string) ([]any, error) {
	items, ok := payload[key].([]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Kuaimai returned an invalid %s.", key)
	}
	return items, nil
}

func kuaimaiNormalizeList(payload map[string]any, key, outputKey string) (map[string]any, error) {
	items, err := kuaimaiRequireList(payload, key)
	if err != nil {
		return nil, err
	}
	output := map[string]any{
		outputKey: items,
		"total":   payload["total"],
		"hasNext": payload["hasNext"],
		"cursor":  payload["cursor"],
	}
	return output, nil
}

func kuaimaiNormalizeOutput(action string, payload map[string]any) (map[string]any, error) {
	switch action {
	case "kuaimai.refresh_session":
		session, ok := payload["session"].(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Kuaimai returned an invalid session.")
		}
		return map[string]any{"session": session}, nil
	case "kuaimai.list_warehouses":
		items, err := kuaimaiRequireList(payload, "list")
		if err != nil {
			return nil, err
		}
		return map[string]any{"warehouses": items}, nil
	case "kuaimai.list_shops":
		items, err := kuaimaiRequireList(payload, "list")
		if err != nil {
			return nil, err
		}
		return map[string]any{"shops": items}, nil
	case "kuaimai.get_product":
		item, ok := payload["item"].(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Kuaimai returned an invalid product.")
		}
		return map[string]any{"product": item}, nil
	case "kuaimai.list_products":
		return kuaimaiNormalizeList(payload, "items", "products")
	case "kuaimai.list_inventory":
		return kuaimaiNormalizeList(payload, "stockStatusVoList", "inventory")
	case "kuaimai.list_orders":
		return kuaimaiNormalizeList(payload, "list", "orders")
	case "kuaimai.list_sales_stockouts":
		return kuaimaiNormalizeList(payload, "list", "stockouts")
	}
	return payload, nil
}
