package finance

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const zylvieAPIBaseURL = "https://api.zylvie.com"

type ZylvieRoute struct {
	Method        string
	Path          string
	PathKeys      []string
	PathMap       map[string]string
	Query         []string
	QueryMap      map[string]string
	FixedQuery    map[string]string
	Body          []string
	BodyMap       map[string]string
	FixedBody     map[string]any
	BodyObject    string
	ExtraRequired []string
	OutputKey     string
	QueryJSON     []string
	QueryCSV      []string
	BodyCSV       []string
}

var zylvieRequiredFields = map[string][]string{
	"zylvie.create_coupon":        []string{"code", "type", "amount"},
	"zylvie.create_product":       []string{"title", "url", "currency", "price", "pricingModel", "display"},
	"zylvie.delete_coupon":        []string{"id"},
	"zylvie.delete_product":       []string{"id"},
	"zylvie.get_current_user":     nil,
	"zylvie.list_coupons":         nil,
	"zylvie.redeem_license_key":   []string{"licenseKey"},
	"zylvie.refund_license_key":   []string{"licenseKey"},
	"zylvie.update_coupon":        []string{"id"},
	"zylvie.update_product":       []string{"id"},
	"zylvie.verify_license_key":   []string{"productId", "licenseKey"},
	"zylvie.verify_subscriptions": []string{"email"},
}

var zylvieRoutes = map[string]ZylvieRoute{
	"zylvie.create_coupon": {
		Method: "POST",
		Path:   "/coupons/create",
		BodyMap: map[string]string{
			"affiliate":                     "affiliateId",
			"amount":                        "amount",
			"code":                          "code",
			"duration_in_months":            "durationInMonths",
			"end":                           "end",
			"is_live":                       "isLive",
			"is_storewide":                  "isStorewide",
			"limit":                         "limit",
			"products":                      "productIds",
			"requires_subscription_product": "requiredSubscriptionProductId",
			"start":                         "start",
			"type":                          "type",
		},
	},
	"zylvie.create_product": {
		Method: "POST",
		Path:   "/products/create",
		BodyMap: map[string]string{
			"categories":                "categories",
			"collect_address_and_phone": "collectAddressAndPhone",
			"currency":                  "currency",
			"description":               "description",
			"display":                   "display",
			"download_email_body":       "downloadEmailBody",
			"download_email_subject":    "downloadEmailSubject",
			"exclude_from_automations":  "excludeFromAutomations",
			"gated_page_body":           "gatedPageBody",
			"gated_page_url":            "gatedPageUrl",
			"interval":                  "interval",
			"interval_count":            "intervalCount",
			"is_licensed":               "isLicensed",
			"price":                     "price",
			"pricing_model":             "pricingModel",
			"productfiles":              "productFileUrls",
			"productimages":             "productImageUrls",
			"redemption_instructions":   "redemptionInstructions",
			"shipping_fee":              "shippingFee",
			"shipping_type":             "shippingType",
			"subtitle":                  "subtitle",
			"success_email_body":        "successEmailBody",
			"success_email_subject":     "successEmailSubject",
			"success_url":               "successUrl",
			"summary":                   "summary",
			"tags":                      "tags",
			"title":                     "title",
			"trial_period_days":         "trialPeriodDays",
			"url":                       "url",
		},
	},
	"zylvie.delete_coupon": {
		Method: "DELETE",
		Path:   "/coupons/delete",
		Body:   []string{"id"},
	},
	"zylvie.delete_product": {
		Method: "DELETE",
		Path:   "/products/delete",
		Body:   []string{"id"},
	},
	"zylvie.get_current_user": {
		Method: "GET",
		Path:   "/me",
	},
	"zylvie.list_coupons": {
		Method: "GET",
		Path:   "/coupons/list",
		Query:  []string{"archived"},
	},
	"zylvie.redeem_license_key": {
		Method: "POST",
		Path:   "/licensekeys/redeem",
		BodyMap: map[string]string{
			"license_key": "licenseKey",
		},
	},
	"zylvie.refund_license_key": {
		Method: "POST",
		Path:   "/licensekeys/refund",
		BodyMap: map[string]string{
			"license_key": "licenseKey",
		},
	},
	"zylvie.update_coupon": {
		Method: "PUT",
		Path:   "/coupons/update",
		BodyMap: map[string]string{
			"affiliate":                     "affiliateId",
			"amount":                        "amount",
			"code":                          "code",
			"duration_in_months":            "durationInMonths",
			"end":                           "end",
			"id":                            "id",
			"is_live":                       "isLive",
			"is_storewide":                  "isStorewide",
			"limit":                         "limit",
			"products":                      "productIds",
			"requires_subscription_product": "requiredSubscriptionProductId",
			"start":                         "start",
			"type":                          "type",
		},
	},
	"zylvie.update_product": {
		Method: "PUT",
		Path:   "/products/update",
		BodyMap: map[string]string{
			"categories":                "categories",
			"collect_address_and_phone": "collectAddressAndPhone",
			"currency":                  "currency",
			"description":               "description",
			"display":                   "display",
			"download_email_body":       "downloadEmailBody",
			"download_email_subject":    "downloadEmailSubject",
			"exclude_from_automations":  "excludeFromAutomations",
			"gated_page_body":           "gatedPageBody",
			"gated_page_url":            "gatedPageUrl",
			"id":                        "id",
			"interval":                  "interval",
			"interval_count":            "intervalCount",
			"is_licensed":               "isLicensed",
			"price":                     "price",
			"pricing_model":             "pricingModel",
			"productfiles":              "productFileUrls",
			"productimages":             "productImageUrls",
			"redemption_instructions":   "redemptionInstructions",
			"shipping_fee":              "shippingFee",
			"shipping_type":             "shippingType",
			"subtitle":                  "subtitle",
			"success_email_body":        "successEmailBody",
			"success_email_subject":     "successEmailSubject",
			"success_url":               "successUrl",
			"summary":                   "summary",
			"tags":                      "tags",
			"title":                     "title",
			"trial_period_days":         "trialPeriodDays",
			"url":                       "url",
		},
	},
	"zylvie.verify_license_key": {
		Method: "GET",
		Path:   "/licensekeys/verify",
		QueryMap: map[string]string{
			"license_key": "licenseKey",
			"product_id":  "productId",
		},
	},
	"zylvie.verify_subscriptions": {
		Method: "GET",
		Path:   "/subscriptions/verify",
		Query:  []string{"email"},
	},
}

type ZylvieExecutor struct {
	client  *http.Client
	baseURL string
}

func NewZylvieExecutor() *ZylvieExecutor {
	return &ZylvieExecutor{client: http.DefaultClient, baseURL: zylvieAPIBaseURL}
}

func (e *ZylvieExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	route, ok := zylvieRoutes[req.ActionID]
	if !ok {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	secret, err := providers.ProviderAPIKey(req.Credentials, "Zylvie", true)
	if err != nil {
		return nil, err
	}

	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	for _, field := range zylvieRequiredFields[req.ActionID] {
		if err := zylvieRequireField(input, field); err != nil {
			return nil, err
		}
	}
	for _, field := range route.ExtraRequired {
		if err := zylvieRequireField(input, field); err != nil {
			return nil, err
		}
	}
	if req.ActionID == "zylvie.create_product" && providers.ProviderOptionalString(input, "pricingModel") == "subscription" {
		if err := zylvieRequireField(input, "interval"); err != nil {
			return nil, contract.Errorf(contract.ErrInvalidInput, "interval is required when pricingModel is subscription.")
		}
		if _, ok, err := providers.ProviderOptionalInt(input, "intervalCount"); err != nil || !ok {
			return nil, contract.Errorf(contract.ErrInvalidInput, "intervalCount is required when pricingModel is subscription.")
		}
	}
	if req.ActionID == "zylvie.create_coupon" {
		if amount, ok, err := providers.ProviderOptionalNumber(input, "amount"); err != nil {
			return nil, err
		} else if ok && providers.ProviderOptionalString(input, "type") == "percentage" && amount > 100 {
			return nil, contract.Errorf(contract.ErrInvalidInput, "amount must not exceed 100 for percentage coupons.")
		}
		if storewide, ok := input["isStorewide"].(bool); ok && !storewide {
			if err := zylvieRequireField(input, "productIds"); err != nil {
				return nil, err
			}
		}
	}

	path := route.Path

	for _, key := range route.PathKeys {
		value, err := zylviePathValue(input, key)
		if err != nil {
			return nil, err
		}
		path = strings.ReplaceAll(path, "{"+key+"}", value)
	}
	for segment, key := range route.PathMap {
		value, err := zylviePathValue(input, key)
		if err != nil {
			return nil, err
		}
		path = strings.ReplaceAll(path, "{"+segment+"}", value)
	}
	query := url.Values{}
	for key, value := range route.FixedQuery {
		query.Set(key, value)
	}
	for _, key := range route.Query {
		if value, ok := input[key]; ok && value != nil {
			query.Set(key, providers.ProviderStringValue(value))
		}
	}
	for key, field := range route.QueryMap {
		if value, ok := input[field]; ok && value != nil {
			query.Set(key, providers.ProviderStringValue(value))
		}
	}
	for _, key := range route.QueryJSON {
		if value, ok := input[key]; ok && value != nil {
			encoded, err := json.Marshal(value)
			if err != nil {
				return nil, contract.Errorf(contract.ErrInvalidInput, "%s must be JSON-serializable.", key)
			}
			query.Set(key, string(encoded))
		}
	}

	for _, key := range route.QueryCSV {
		if value, ok := input[key]; ok && value != nil {
			if items, ok := value.([]any); ok {
				parts := make([]string, 0, len(items))
				for _, item := range items {
					parts = append(parts, providers.ProviderStringValue(item))
				}
				query.Set(key, strings.Join(parts, ","))
			} else {
				query.Set(key, providers.ProviderStringValue(value))
			}
		}
	}

	target := strings.TrimRight(e.baseURL, "/") + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	method := route.Method
	if method == "" {
		method = http.MethodGet
	}
	headers := map[string]string{"accept": "application/json", "Authorization": "Bearer " + secret}

	body, err := zylvieBuildBody(input, route, secret)
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}

	if body != nil {
		headers["content-type"] = "application/json"
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: method, URL: target, Headers: headers, Body: body,
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	payload, parseErr := providers.ProviderJSONValue(raw)
	if status < 200 || status >= 300 {
		return nil, providers.ProviderRedactError(zylvieStatusError(status, providers.ProviderJSONErrorMessage(raw, "message", "error", "detail", "error_description", "title")), secret)
	}
	if parseErr != nil {
		if len(strings.TrimSpace(string(raw))) == 0 {
			return map[string]any{}, nil
		}
		return nil, providers.ProviderRedactError(contract.Errorf(contract.ErrProviderRequest, "Zylvie"+" returned invalid JSON."), secret)
	}
	if route.OutputKey != "" {
		record, ok := payload.(map[string]any)
		if !ok {
			return nil, providers.ProviderRedactError(providers.ProviderStatusError(http.StatusBadGateway, "Zylvie"+" returned invalid JSON."), secret)
		}
		payload = record[route.OutputKey]
	}
	if req.ActionID == "zylvie.verify_subscriptions" {
		if _, ok := payload.([]any); !ok {
			return nil, providers.ProviderRedactError(providers.ProviderStatusError(http.StatusBadGateway, "Zylvie subscription verification response must be an array."), secret)
		}
		payload = map[string]any{"subscriptions": payload}
	}

	return payload, nil
}

func zylvieBuildBody(input map[string]any, route ZylvieRoute, secret string) (any, error) {
	var payload map[string]any
	if route.BodyObject != "" {
		value, ok := input[route.BodyObject].(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrInvalidInput, "%s must be an object.", route.BodyObject)
		}
		payload = map[string]any{}
		for k, v := range value {
			payload[k] = v
		}
	} else {
		payload = map[string]any{}
	}
	for key, value := range route.FixedBody {
		payload[key] = value
	}
	for _, key := range route.Body {
		if value, ok := input[key]; ok && value != nil {
			payload[key] = value
		}
	}
	for key, field := range route.BodyMap {
		if value, ok := input[field]; ok && value != nil {
			payload[key] = value
		}
	}
	for _, key := range route.BodyCSV {
		if value, ok := payload[key].([]any); ok {
			parts := make([]string, 0, len(value))
			for _, item := range value {
				parts = append(parts, providers.ProviderStringValue(item))
			}
			payload[key] = strings.Join(parts, ",")
		}
	}

	if len(payload) == 0 {
		return nil, nil
	}
	return payload, nil
}

func zylvieRequireField(input map[string]any, name string) error {
	value, ok := input[name]
	if !ok || value == nil {
		return contract.Errorf(contract.ErrInvalidInput, "%s is required.", name)
	}
	switch typed := value.(type) {
	case string:
		if strings.TrimSpace(typed) == "" {
			return contract.Errorf(contract.ErrInvalidInput, "%s is required.", name)
		}
	case []any:
		if len(typed) == 0 {
			return contract.Errorf(contract.ErrInvalidInput, "%s must not be empty.", name)
		}
	case map[string]any:
		if len(typed) == 0 {
			return contract.Errorf(contract.ErrInvalidInput, "%s must not be empty.", name)
		}
	}
	return nil
}

func zylviePathValue(input map[string]any, name string) (string, error) {
	if err := zylvieRequireField(input, name); err != nil {
		return "", err
	}
	return strings.ReplaceAll(url.QueryEscape(providers.ProviderStringValue(input[name])), "+", "%20"), nil
}

func zylvieStatusError(status int, message string) error {
	if status == http.StatusTooManyRequests {
		return &contract.RuntimeError{Code: "rate_limited", Status: status, Message: message}
	}
	if status == http.StatusBadRequest || status == http.StatusNotFound || status == http.StatusConflict || status == http.StatusUnprocessableEntity {
		return contract.Errorf(contract.ErrInvalidInput, "%s", message)
	}
	return providers.ProviderStatusError(status, message)
}
