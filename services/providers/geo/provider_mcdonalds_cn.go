package geo

import (
	"context"
	"crypto/md5"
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
	mcdonaldsProdURL = "https://api.open.mcd.cn"
	mcdonaldsUatURL  = "https://api-uat.open.mcdchina.net"
	mcdonaldsVersion = "1.0"
)

type mcdonaldsCredential struct {
	AppID       string `json:"appId"`
	MerchantID  string `json:"merchantId"`
	SigningKey  string `json:"signingKey"`
	Environment string `json:"environment"`
}

type mcdonaldsExecutor struct {
	client *http.Client
}

func NewMcdonaldsCnExecutor() *mcdonaldsExecutor {
	return &mcdonaldsExecutor{client: http.DefaultClient}
}

func (e *mcdonaldsExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	var credential mcdonaldsCredential
	if strings.TrimSpace(req.Credentials) == "" {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The mcdonalds_cn Connection credential is required.")
	}
	if err := json.Unmarshal([]byte(req.Credentials), &credential); err != nil {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The mcdonalds_cn Connection credential must be a JSON object.")
	}
	credential.AppID = strings.TrimSpace(credential.AppID)
	credential.MerchantID = strings.TrimSpace(credential.MerchantID)
	credential.SigningKey = strings.TrimSpace(credential.SigningKey)
	credential.Environment = strings.ToLower(strings.TrimSpace(credential.Environment))
	if credential.AppID == "" || credential.MerchantID == "" || credential.SigningKey == "" {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "mcdonalds_cn needs appId, merchantId and signingKey.")
	}
	if credential.Environment != "" && credential.Environment != "prod" && credential.Environment != "uat" {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "environment must be prod or uat.")
	}
	baseURL := mcdonaldsProdURL
	if credential.Environment == "uat" {
		baseURL = mcdonaldsUatURL
	}
	input := req.Input
	var method, path string
	var query url.Values
	var body map[string]any
	switch req.ActionID {
	case "mcdonalds_cn.get_cities":
		method, path = http.MethodGet, "/cities/all"
		query = mcdonaldsQuery(input, "getCurrent")
	case "mcdonalds_cn.search_stores":
		method, path = http.MethodGet, "/stores/vicinity"
		query = mcdonaldsQuery(input, "addressId", "beType", "cityCode", "date", "distance", "hotTagCode",
			"isCityCenter", "keyword", "latitude", "longitude", "orderType", "showType", "time")
	case "mcdonalds_cn.get_store":
		code, err := providers.ProviderInputString(input, "storeCode")
		if err != nil {
			return nil, err
		}
		method, path = http.MethodGet, "/stores/"+providers.JSEncode(code)
	case "mcdonalds_cn.get_store_business":
		beCode, err := providers.ProviderInputString(input, "beCode")
		if err != nil {
			return nil, err
		}
		method, path = http.MethodGet, "/stores/be/"+providers.JSEncode(beCode)
		query = mcdonaldsQuery(input, "date", "isGroupMeal", "time")
	case "mcdonalds_cn.get_menu":
		method, path = http.MethodPost, "/products/menu"
		if _, err := providers.ProviderInputString(input, "channelCode"); err != nil {
			return nil, err
		}
		if _, err := providers.ProviderInputString(input, "storeCode"); err != nil {
			return nil, err
		}
		if _, err := providers.ProviderRequiredInt(input, "orderType"); err != nil {
			return nil, err
		}
		body = mcdonaldsBody(input, "date", "orderType", "beCode", "dayPartCode", "time", "isGroupMeal", "channelCode", "storeCode")
	case "mcdonalds_cn.get_product_detail":
		code, err := providers.ProviderInputString(input, "code")
		if err != nil {
			return nil, err
		}
		method, path = http.MethodGet, "/products/detail/"+providers.JSEncode(code)
		query = mcdonaldsQuery(input, "beCode", "cardId", "channelCode", "date", "daypartCode", "isGroupMeal", "orderType", "storeCode", "time")
		for _, key := range []string{"channelCode", "daypartCode", "orderType", "storeCode"} {
			if err := mcdonaldsRequire(input, key); err != nil {
				return nil, err
			}
		}
	case "mcdonalds_cn.search_products":
		method, path = http.MethodGet, "/products/search"
		query = mcdonaldsQuery(input, "beCode", "date", "daypartCode", "isGroupMeal", "keyword", "orderType", "storeCode", "time")
		for _, key := range []string{"daypartCode", "keyword", "orderType", "storeCode"} {
			if err := mcdonaldsRequire(input, key); err != nil {
				return nil, err
			}
		}
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	target := strings.TrimRight(baseURL, "/") + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	signBody := path
	if len(query) > 0 {
		pairs := make([]string, 0, len(query))
		for key, values := range query {
			for _, value := range values {
				pairs = append(pairs, key+"="+value)
			}
		}
		signBody += "?" + strings.Join(pairs, "&")
	}
	if method == http.MethodPost {
		encoded, err := json.Marshal(body)
		if err != nil {
			return nil, contract.Errorf(contract.ErrInvalidInput, "mcdonalds_cn body is not JSON serializable.")
		}
		signBody = string(encoded)
	}
	timestamp := strconv.FormatInt(time.Now().UnixMilli(), 10)
	sum := md5.Sum([]byte("AppId=" + credential.AppID + "&Body=" + signBody + "&MerchantId=" + credential.MerchantID + "&Timestamp=" + timestamp + "&key=" + credential.SigningKey))
	headers := map[string]string{
		"accept":     "application/json",
		"AppId":      credential.AppID,
		"MerchantId": credential.MerchantID,
		"Timestamp":  timestamp,
		"Sign":       strings.ToUpper(hex.EncodeToString(sum[:])),
		"Version":    mcdonaldsVersion,
	}
	call := providers.ProviderCall{Method: method, URL: target, Headers: headers}
	if method == http.MethodPost {
		call.Body = body
		headers["content-type"] = "application/json"
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, call)
	if err != nil {
		return nil, providers.ProviderRedactError(err, credential.SigningKey)
	}
	payload, parseErr := providers.ProviderJSONValue(raw)
	if status < 200 || status >= 300 {
		return nil, providers.ProviderUpstreamError(raw, status, credential.SigningKey, "McDonald's China")
	}
	if parseErr != nil {
		return nil, providers.ProviderRedactError(contract.Errorf(contract.ErrProviderRequest, "McDonald's China returned invalid JSON."), credential.SigningKey)
	}
	if record, ok := payload.(map[string]any); ok && record["success"] == false {
		message := providers.ProviderJSONErrorMessage(raw, "message", "msg")
		if message == "" {
			message = fmt.Sprintf("McDonald's China returned code %v", record["code"])
		}
		return nil, providers.ProviderRedactError(contract.Errorf(contract.ErrInvalidInput, "%s", message), credential.SigningKey)
	}

	return payload, nil
}

func mcdonaldsRequire(input map[string]any, key string) error {
	_, err := providers.ProviderInputString(input, key)

	return err
}

func mcdonaldsQuery(input map[string]any, keys ...string) url.Values {
	query := url.Values{}
	for _, key := range keys {
		if value, ok := input[key]; ok && value != nil {
			text := providers.ProviderStringValue(value)
			if text != "" {
				query.Set(key, text)
			}
		}
	}

	return query
}

func mcdonaldsBody(input map[string]any, keys ...string) map[string]any {
	body := map[string]any{}
	for _, key := range keys {
		if value, ok := input[key]; ok && value != nil {
			body[key] = value
		}
	}

	return body
}
