package marketing

import (
	"context"
	"net/http"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const sellerspriteAPIBaseURL = "https://api.sellersprite.com"

var sellerspriteMarketplaces = map[string]bool{
	"US": true, "JP": true, "UK": true, "DE": true,
	"FR": true, "IT": true, "ES": true, "CA": true, "IN": true,
}

type sellerspriteExecutor struct {
	client  *http.Client
	baseURL string
}

func NewSellerspriteExecutor() *sellerspriteExecutor {
	return &sellerspriteExecutor{client: http.DefaultClient, baseURL: sellerspriteAPIBaseURL}
}

func (e *sellerspriteExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	action := strings.TrimPrefix(req.ActionID, "sellersprite.")
	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	secret, err := providers.ProviderAPIKey(req.Credentials, "SellerSprite", true)
	if err != nil {
		return nil, err
	}

	method := http.MethodGet
	path := "/v1/visits"
	var body map[string]any
	switch action {
	case "get_api_usage":
	case "get_asin_detail":
		marketplace, err := sellerspriteMarketplace(input["marketplace"])
		if err != nil {
			return nil, err
		}
		asin, err := sellerspriteASIN(input["asin"], "asin")
		if err != nil {
			return nil, err
		}
		path = "/v1/asin/" + providers.JSEncode(marketplace) + "/" + providers.JSEncode(asin)
	case "lookup_competitors":
		method = http.MethodPost
		path = "/v1/product/competitor-lookup"
		body, err = sellerspriteNormalizeBody(input, "competitor")
		if err != nil {
			return nil, err
		}
	case "research_products":
		method = http.MethodPost
		path = "/v1/product/research"
		body, err = sellerspriteNormalizeBody(input, "research")
		if err != nil {
			return nil, err
		}
	case "reverse_asin_keywords":
		method = http.MethodPost
		path = "/v1/traffic/keyword"
		body, err = sellerspriteNormalizeBody(input, "reverse")
		if err != nil {
			return nil, err
		}
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	var callBody any
	if body != nil {
		callBody = body
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: method,
		URL:    strings.TrimRight(e.baseURL, "/") + path,
		Headers: map[string]string{
			"secret-key":   secret,
			"x-request-id": providers.RandomUUID(),
		},
		Body: callBody,
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	payload, parseErr := providers.ProviderJSONValue(raw)
	if parseErr != nil {
		return nil, providers.ProviderRedactError(contract.Errorf(contract.ErrProviderRequest, "SellerSprite returned invalid JSON."), secret)
	}
	envelope, ok := payload.(map[string]any)
	if !ok {
		return nil, providers.ProviderRedactError(providers.ProviderStatusError(http.StatusBadGateway, "SellerSprite returned an invalid response envelope."), secret)
	}
	code := providers.ProviderStringOrEmpty(envelope["code"])
	message := providers.ProviderStringOrEmpty(envelope["message"])
	if status < 200 || status >= 300 || code != "OK" {
		return nil, providers.ProviderRedactError(sellerspriteStatusError(status, code, message), secret)
	}
	data := envelope["data"]

	switch action {
	case "get_api_usage":
		return map[string]any{"usage": data}, nil
	case "get_asin_detail":
		detail, ok := data.(map[string]any)
		if !ok || providers.ProviderStringOrEmpty(detail["asin"]) == "" {
			return nil, providers.ProviderStatusError(http.StatusBadGateway, "SellerSprite ASIN detail is invalid.")
		}
		return detail, nil
	case "lookup_competitors", "research_products":
		return sellerspriteProductPage(data)
	case "reverse_asin_keywords":
		return sellerspriteReverseKeywords(data)
	}
	return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
}

func sellerspriteNormalizeBody(input map[string]any, mode string) (map[string]any, error) {
	body := make(map[string]any, len(input))
	for key, value := range input {
		body[key] = value
	}
	marketplace, err := sellerspriteMarketplace(input["marketplace"])
	if err != nil {
		return nil, err
	}
	body["marketplace"] = marketplace
	month, err := sellerspriteOptionalMonth(input["month"])
	if err != nil {
		return nil, err
	}
	if month != "" {
		body["month"] = month
	} else {
		delete(body, "month")
	}
	order, err := sellerspriteOptionalOrder(input["order"])
	if err != nil {
		return nil, err
	}
	if order != nil {
		body["order"] = order
	} else {
		delete(body, "order")
	}
	switch mode {
	case "competitor":
		for _, key := range []string{"brand", "sellerName", "nodeIdPath", "keyword"} {
			text, err := sellerspriteOptionalString(input[key], key)
			if err != nil {
				return nil, err
			}
			if text != "" {
				body[key] = text
			} else {
				delete(body, key)
			}
		}
		if asins, ok := input["asins"]; ok && asins != nil {
			items, ok := asins.([]any)
			if !ok {
				return nil, contract.Errorf(contract.ErrInvalidInput, "asins must be an array.")
			}
			normalized := make([]any, 0, len(items))
			for i, item := range items {
				asin, err := sellerspriteASIN(item, "asins["+providers.ProviderStringValue(i)+"]")
				if err != nil {
					return nil, err
				}
				normalized = append(normalized, asin)
			}
			body["asins"] = normalized
		}
	case "research":
		for _, key := range []string{"keyword", "includeSellers", "excludeSellers", "excludeKeywords", "weightUnit", "includeBrands", "excludeBrands", "dimensionType", "sellerNation", "fulfillment"} {
			text, err := sellerspriteOptionalString(input[key], key)
			if err != nil {
				return nil, err
			}
			if text != "" {
				body[key] = text
			} else {
				delete(body, key)
			}
		}
		for _, key := range []string{"nodeIdPaths"} {
			values, err := sellerspriteOptionalStrings(input[key], key)
			if err != nil {
				return nil, err
			}
			if values != nil {
				body[key] = values
			} else {
				delete(body, key)
			}
		}
	case "reverse":
		asin, err := sellerspriteASIN(input["asin"], "asin")
		if err != nil {
			return nil, err
		}
		body["asin"] = asin
		keyword, err := sellerspriteOptionalString(input["keyword"], "keyword")
		if err != nil {
			return nil, err
		}
		if keyword != "" {
			body["keyword"] = keyword
		} else {
			delete(body, "keyword")
		}
		for _, key := range []string{"badges", "trafficKeywordTypes", "conversionKeywordTypes"} {
			values, err := sellerspriteOptionalStrings(input[key], key)
			if err != nil {
				return nil, err
			}
			if values != nil {
				body[key] = values
			} else {
				delete(body, key)
			}
		}
	}
	return body, nil
}

func sellerspriteMarketplace(value any) (string, error) {
	text, err := providers.ProviderInputString(map[string]any{"marketplace": value}, "marketplace")
	if err != nil {
		return "", err
	}
	if !sellerspriteMarketplaces[text] {
		return "", contract.Errorf(contract.ErrInvalidInput, "marketplace is not supported by SellerSprite.")
	}
	return text, nil
}

func sellerspriteASIN(value any, field string) (string, error) {
	text, err := providers.ProviderInputString(map[string]any{field: value}, field)
	if err != nil {
		return "", err
	}
	asin := strings.ToUpper(text)
	if len(asin) != 10 {
		return "", contract.Errorf(contract.ErrInvalidInput, "%s must contain 10 ASCII letters or digits.", field)
	}
	for _, r := range asin {
		if !((r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9')) {
			return "", contract.Errorf(contract.ErrInvalidInput, "%s must contain 10 ASCII letters or digits.", field)
		}
	}
	return asin, nil
}

func sellerspriteOptionalMonth(value any) (string, error) {
	if value == nil {
		return "", nil
	}
	text, err := providers.ProviderInputString(map[string]any{"month": value}, "month")
	if err != nil {
		return "", err
	}
	if len(text) != 6 {
		return "", contract.Errorf(contract.ErrInvalidInput, "month must use YYYYMM format.")
	}
	for _, r := range text {
		if r < '0' || r > '9' {
			return "", contract.Errorf(contract.ErrInvalidInput, "month must use YYYYMM format.")
		}
	}
	month := text[4:]
	if month < "01" || month > "12" {
		return "", contract.Errorf(contract.ErrInvalidInput, "month must use YYYYMM format.")
	}
	return text, nil
}

func sellerspriteOptionalOrder(value any) (map[string]any, error) {
	if value == nil {
		return nil, nil
	}
	order, ok := value.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrInvalidInput, "order must be an object.")
	}
	out := make(map[string]any, len(order))
	for key, item := range order {
		out[key] = item
	}
	if field, ok := order["field"]; ok && field != nil {
		text, err := sellerspriteOptionalString(field, "order.field")
		if err != nil {
			return nil, err
		}
		out["field"] = text
	} else {
		delete(out, "field")
	}
	if desc, ok := order["desc"]; ok && desc != nil {
		if _, valid := desc.(bool); !valid {
			return nil, contract.Errorf(contract.ErrInvalidInput, "order.desc must be a boolean.")
		}
	}
	return out, nil
}

func sellerspriteOptionalString(value any, field string) (string, error) {
	if value == nil {
		return "", nil
	}
	text, ok := value.(string)
	if !ok {
		return "", contract.Errorf(contract.ErrInvalidInput, "%s must be a string.", field)
	}
	return text, nil
}

func sellerspriteOptionalStrings(value any, field string) ([]string, error) {
	if value == nil {
		return nil, nil
	}
	items, ok := value.([]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrInvalidInput, "%s must be an array.", field)
	}
	out := make([]string, 0, len(items))
	for i, item := range items {
		text, ok := item.(string)
		if !ok {
			return nil, contract.Errorf(contract.ErrInvalidInput, "%s[%d] must be a string.", field, i)
		}
		out = append(out, text)
	}
	return out, nil
}

func sellerspriteProductPage(value any) (any, error) {
	record, ok := value.(map[string]any)
	if !ok {
		return nil, providers.ProviderStatusError(http.StatusBadGateway, "SellerSprite product page is invalid.")
	}
	out := make(map[string]any, len(record))
	for key, item := range record {
		out[key] = item
	}
	for _, key := range []string{"pages", "page", "size", "total"} {
		if _, ok := providers.ProviderInteger(record[key]); !ok {
			return nil, providers.ProviderStatusError(http.StatusBadGateway, "SellerSprite data."+key+" must be an integer.")
		}
	}
	items, ok := record["items"].([]any)
	if !ok {
		return nil, providers.ProviderStatusError(http.StatusBadGateway, "SellerSprite data.items must be an array.")
	}
	out["items"] = items
	return out, nil
}

func sellerspriteReverseKeywords(value any) (any, error) {
	record, ok := value.(map[string]any)
	if !ok {
		return nil, providers.ProviderStatusError(http.StatusBadGateway, "SellerSprite reverse keyword page is invalid.")
	}
	out := make(map[string]any, len(record))
	for key, item := range record {
		out[key] = item
	}
	for _, key := range []string{"marketplace", "asin"} {
		if providers.ProviderStringOrEmpty(record[key]) == "" {
			return nil, providers.ProviderStatusError(http.StatusBadGateway, "SellerSprite data."+key+" is required.")
		}
	}
	if _, ok := providers.ProviderInteger(record["total"]); !ok {
		return nil, providers.ProviderStatusError(http.StatusBadGateway, "SellerSprite data.total must be an integer.")
	}
	items, ok := record["items"].([]any)
	if !ok {
		return nil, providers.ProviderStatusError(http.StatusBadGateway, "SellerSprite data.items must be an array.")
	}
	out["items"] = items
	if record["stats"] != nil {
		if _, ok := record["stats"].([]any); !ok {
			return nil, providers.ProviderStatusError(http.StatusBadGateway, "SellerSprite data.stats must be an array.")
		}
	} else {
		out["stats"] = []any{}
	}
	return out, nil
}

func sellerspriteStatusError(status int, code, message string) error {
	if message == "" {
		if code != "" {
			message = "SellerSprite request failed with " + code
		} else {
			message = "SellerSprite request failed."
		}
	}
	lower := strings.ToLower(message)
	if status == http.StatusTooManyRequests || code == "ERROR_VISIT_MAX" ||
		strings.Contains(message, "频繁") || strings.Contains(message, "限流") ||
		strings.Contains(message, "访问次数已达上限") || strings.Contains(lower, "too many requests") || strings.Contains(lower, "rate limit") {
		return &contract.RuntimeError{Code: "rate_limited", Status: http.StatusTooManyRequests, Message: message}
	}
	if code == "ERROR_SECRET_KEY_OVERDUE" {
		return providers.ProviderStatusError(http.StatusUnauthorized, message)
	}
	if code == "ERROR_SECRET_KEY" || code == "ERROR_SECRET_KEY_INVALID" || status == http.StatusUnauthorized {
		return providers.ProviderStatusError(http.StatusBadGateway, message)
	}
	if code == "ERROR_AUTH_ERROR" || status == http.StatusForbidden ||
		strings.Contains(message, "未购买") || strings.Contains(message, "未订阅") || strings.Contains(message, "未开通") || strings.Contains(message, "无权限") {
		return providers.ProviderStatusError(http.StatusBadGateway, message)
	}
	if code == "ERROR_PARAM" || (status >= 400 && status < 500) {
		return contract.Errorf(contract.ErrInvalidInput, "%s", message)
	}
	return providers.ProviderStatusError(status, message)
}
