package productivity

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"app/services/contract"
	"app/services/providers"
)

const (
	coupangOrigin = "https://api-gateway.coupang.com"
	coupangLabel  = "Coupang"
	coupangBase   = "/v2/providers/seller_api/apis/api/v1/marketplace"
)

type coupangExecutor struct {
	client *http.Client
	origin string
	now    func() time.Time
}

func NewCoupangExecutor() *coupangExecutor {
	return &coupangExecutor{client: http.DefaultClient, origin: coupangOrigin, now: time.Now}
}

type coupangCredential struct {
	vendorID  string
	accessKey string
	secretKey string
	market    string
}

func readCoupangCredential(credentials string) (coupangCredential, error) {
	values := map[string]string{}
	if strings.TrimSpace(credentials) != "" {
		var raw map[string]any
		if err := json.Unmarshal([]byte(credentials), &raw); err != nil {
			return coupangCredential{}, contract.Errorf(contract.ErrCredentialInvalid, "Coupang Connection credential must be a JSON object.")
		}
		for key, value := range raw {
			if text, ok := value.(string); ok {
				values[key] = strings.TrimSpace(text)
			}
		}
	}
	cred := coupangCredential{
		vendorID:  values["vendorId"],
		accessKey: values["accessKey"],
		secretKey: values["secretKey"],
		market:    strings.ToUpper(values["market"]),
	}
	if cred.vendorID == "" || cred.accessKey == "" || cred.secretKey == "" {
		return coupangCredential{}, contract.Errorf(contract.ErrCredentialInvalid, "Coupang Connection credential needs vendorId, accessKey and secretKey.")
	}
	if cred.market == "" {
		cred.market = "KR"
	}
	if cred.market != "KR" && cred.market != "TW" {
		return coupangCredential{}, contract.Errorf(contract.ErrCredentialInvalid, "Coupang market must be KR or TW.")
	}
	return cred, nil
}

func (e *coupangExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	cred, err := readCoupangCredential(req.Credentials)
	if err != nil {
		return nil, err
	}
	input := req.Input
	if input == nil {
		input = map[string]any{}
	}

	method := http.MethodGet
	var path string
	query := url.Values{}
	switch req.ActionID {
	case "coupang.list_products":
		path = coupangBase + "/seller-products"
		coupangOptionalQuery(query, input, map[string]string{
			"nextToken": "nextToken", "maxPerPage": "maxPerPage", "sellerProductId": "sellerProductId",
			"sellerProductName": "sellerProductName", "status": "status", "manufacture": "manufacture", "createdAt": "createdAt",
		})
		query.Set("vendorId", cred.vendorID)
	case "coupang.get_product":
		id, err := coupangPositiveInt(input, "sellerProductId")
		if err != nil {
			return nil, err
		}
		path = coupangBase + "/seller-products/" + strconv.Itoa(id)
	case "coupang.get_item_inventory":
		id, err := coupangPositiveInt(input, "vendorItemId")
		if err != nil {
			return nil, err
		}
		path = coupangBase + "/vendor-items/" + strconv.Itoa(id) + "/inventories"
	case "coupang.update_item_quantity":
		id, err := coupangPositiveInt(input, "vendorItemId")
		if err != nil {
			return nil, err
		}
		quantity, err := coupangNonNegativeInt(input, "quantity")
		if err != nil {
			return nil, err
		}
		method = http.MethodPut
		path = coupangBase + "/vendor-items/" + strconv.Itoa(id) + "/quantities/" + strconv.Itoa(quantity)
	case "coupang.update_item_price":
		id, err := coupangPositiveInt(input, "vendorItemId")
		if err != nil {
			return nil, err
		}
		price, err := coupangPositiveInt(input, "price")
		if err != nil {
			return nil, err
		}
		if price%10 != 0 {
			return nil, contract.Errorf(contract.ErrInvalidInput, "price must use Coupang's 10-won unit.")
		}
		apMin, apMinOK, err := providers.ProviderOptionalNumber(input, "apMinSalePrice")
		if err != nil {
			return nil, err
		}
		_, apActiveOK, err := providers.ProviderOptionalBool(input, "apActive")
		if err != nil {
			return nil, err
		}
		if apMinOK != apActiveOK {
			return nil, contract.Errorf(contract.ErrInvalidInput, "apMinSalePrice and apActive must be provided together.")
		}
		if apMinOK && float64(price) <= apMin {
			return nil, contract.Errorf(contract.ErrInvalidInput, "apMinSalePrice must be less than price.")
		}
		method = http.MethodPut
		path = coupangBase + "/vendor-items/" + strconv.Itoa(id) + "/prices/" + strconv.Itoa(price)
		coupangOptionalQuery(query, input, map[string]string{"forceSalePriceUpdate": "forceSalePriceUpdate", "apMinSalePrice": "apMinSalePrice", "apActive": "apActive"})
	case "coupang.list_orders":
		path = "/v2/providers/openapi/apis/api/v5/vendors/" + url.PathEscape(cred.vendorID) + "/ordersheets"
		for _, field := range []string{"createdAtFrom", "createdAtTo", "status"} {
			if _, err := providers.ProviderInputString(input, field); err != nil {
				return nil, err
			}
		}
		coupangOptionalQuery(query, input, map[string]string{
			"createdAtFrom": "createdAtFrom", "createdAtTo": "createdAtTo", "status": "status",
			"nextToken": "nextToken", "maxPerPage": "maxPerPage",
		})
	case "coupang.get_order":
		orderID, err := coupangPositiveInt(input, "orderId")
		if err != nil {
			return nil, err
		}
		path = "/v2/providers/openapi/apis/api/v5/vendors/" + url.PathEscape(cred.vendorID) + "/" + strconv.Itoa(orderID) + "/ordersheets"
	case "coupang.list_return_requests":
		path = "/v2/providers/openapi/apis/api/v6/vendors/" + url.PathEscape(cred.vendorID) + "/returnRequests"
		for _, field := range []string{"createdAtFrom", "createdAtTo", "status"} {
			if _, err := providers.ProviderInputString(input, field); err != nil {
				return nil, err
			}
		}
		searchType := providers.ProviderOptionalString(input, "searchType")
		cancelType := providers.ProviderOptionalString(input, "cancelType")
		if searchType == "timeFrame" && (input["nextToken"] != nil || input["maxPerPage"] != nil || input["orderId"] != nil) {
			return nil, contract.Errorf(contract.ErrInvalidInput, "nextToken, maxPerPage and orderId are not supported with searchType=timeFrame.")
		}
		if cancelType == "CANCEL" && (input["status"] != nil || input["orderId"] != nil) {
			return nil, contract.Errorf(contract.ErrInvalidInput, "status and orderId are not supported with cancelType=CANCEL.")
		}
		coupangOptionalQuery(query, input, map[string]string{
			"searchType": "searchType", "createdAtFrom": "createdAtFrom", "createdAtTo": "createdAtTo",
			"status": "status", "cancelType": "cancelType", "nextToken": "nextToken",
			"maxPerPage": "maxPerPage", "orderId": "orderId",
		})
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	target := strings.TrimRight(e.origin, "/") + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	parsed, err := url.Parse(target)
	if err != nil {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Coupang endpoint is invalid.")
	}
	now := time.Now().UTC()
	if e.now != nil {
		now = e.now().UTC()
	}
	iso := now.Format("2006-01-02T15:04:05Z")
	signedDate := iso[2:4] + iso[5:7] + iso[8:10] + "T" + iso[11:13] + iso[14:16] + iso[17:19] + "Z"
	mac := hmac.New(sha256.New, []byte(cred.secretKey))
	_, _ = mac.Write([]byte(signedDate + method + parsed.EscapedPath() + parsed.RawQuery))
	signature := hex.EncodeToString(mac.Sum(nil))

	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: method,
		URL:    target,
		Headers: map[string]string{
			"accept":        "application/json",
			"content-type":  "application/json;charset=UTF-8",
			"user-agent":    providers.ProviderUserAgent,
			"x-market":      cred.market,
			"authorization": fmt.Sprintf("CEA algorithm=HmacSHA256, access-key=%s, signed-date=%s, signature=%s", cred.accessKey, signedDate, signature),
		},
	})
	if err != nil {
		return nil, providers.ProviderRedactAll(err, cred.secretKey, cred.accessKey)
	}
	var payload map[string]any
	if err := json.Unmarshal(raw, &payload); err != nil {
		return nil, providers.ProviderRedactAll(contract.Errorf(contract.ErrProviderRequest, "Coupang returned an invalid JSON response."), cred.secretKey, cred.accessKey)
	}
	if status < 200 || status >= 300 || strings.EqualFold(providers.ProviderStringValue(payload["code"]), "ERROR") {
		detail := providers.ProviderJSONErrorMessage(raw, "message", "detail")
		if detail == "" {
			detail = fmt.Sprintf("Coupang request failed with HTTP %d", status)
		}
		return nil, providers.ProviderRedactAll(providers.ProviderStatusError(status, detail), cred.secretKey, cred.accessKey)
	}
	switch req.ActionID {
	case "coupang.list_products", "coupang.list_orders", "coupang.list_return_requests":
		items, _ := payload["data"].([]any)
		if items == nil {
			items = []any{}
		}
		return map[string]any{
			"code": payload["code"], "message": payload["message"],
			"nextToken": providers.ProviderNullableString(payload["nextToken"]), "items": items,
		}, nil
	case "coupang.update_item_quantity", "coupang.update_item_price":
		return map[string]any{"code": payload["code"], "message": payload["message"]}, nil
	default:
		return map[string]any{"code": payload["code"], "message": payload["message"], "data": payload["data"]}, nil
	}
}

func coupangOptionalQuery(query url.Values, input map[string]any, fields map[string]string) {
	for inputKey, queryKey := range fields {
		value, ok := input[inputKey]
		if !ok || value == nil {
			continue
		}
		switch v := value.(type) {
		case string:
			if strings.TrimSpace(v) != "" {
				query.Set(queryKey, v)
			}
		case bool:
			query.Set(queryKey, strconv.FormatBool(v))
		case float64:
			query.Set(queryKey, strconv.FormatFloat(v, 'f', -1, 64))
		case int:
			query.Set(queryKey, strconv.Itoa(v))
		}
	}
}

func coupangPositiveInt(input map[string]any, name string) (int, error) {
	value, ok, err := providers.ProviderOptionalInt(input, name)
	if err != nil || !ok || value < 1 {
		return 0, contract.Errorf(contract.ErrInvalidInput, "%s must be a positive integer.", name)
	}
	return value, nil
}

func coupangNonNegativeInt(input map[string]any, name string) (int, error) {
	value, ok, err := providers.ProviderOptionalInt(input, name)
	if err != nil || !ok || value < 0 {
		return 0, contract.Errorf(contract.ErrInvalidInput, "%s must be a non-negative integer.", name)
	}
	return value, nil
}
