package finance

import (
	"context"
	"net/http"
	"net/url"
	"strconv"

	"app/services/contract"
	"app/services/providers"
)

const payhipAPIBaseURL = "https://payhip.com/api/v2"

type payhipExecutor struct {
	client  *http.Client
	baseURL string
}

func NewPayhipExecutor() *payhipExecutor {
	return &payhipExecutor{client: http.DefaultClient, baseURL: payhipAPIBaseURL}
}

func (e *payhipExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Payhip", providers.APIKeyHeader("payhip-api-key", ""))
	if err != nil {
		return nil, err
	}
	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	method := http.MethodGet
	path := ""
	form := url.Values{}
	query := url.Values{}
	wrap := ""
	switch req.ActionID {
	case "payhip.list_coupons":
		path = "/coupons"
		if page, ok, err := providers.ProviderOptionalInt(input, "page"); err != nil {
			return nil, err
		} else if ok {
			query.Set("page", strconv.Itoa(page))
		}
		wrap = "coupons"
	case "payhip.get_coupon", "payhip.update_coupon", "payhip.delete_coupon":
		couponID, err := providers.ProviderRequiredInt(input, "couponId")
		if err != nil {
			return nil, err
		}
		path = "/coupons/" + strconv.Itoa(couponID)
		if req.ActionID == "payhip.get_coupon" {
			wrap = "coupon"
		} else if req.ActionID == "payhip.update_coupon" {
			method = http.MethodPut
			form, err = payhipCouponForm(input)
			if err != nil {
				return nil, err
			}
			wrap = "coupon"
		} else {
			method = http.MethodDelete
		}
	case "payhip.create_coupon":
		method = http.MethodPost
		path = "/coupons"
		form, err = payhipCouponForm(input)
		if err != nil {
			return nil, err
		}
		wrap = "coupon"
	case "payhip.verify_license", "payhip.enable_license", "payhip.disable_license", "payhip.decrease_license_uses":
		operations := map[string]string{
			"payhip.verify_license":        "verify",
			"payhip.enable_license":        "enable",
			"payhip.disable_license":       "disable",
			"payhip.decrease_license_uses": "decrease",
		}
		productKey, err := providers.ProviderInputString(input, "productSecretKey")
		if err != nil {
			return nil, err
		}
		licenseKey, err := providers.ProviderInputString(input, "licenseKey")
		if err != nil {
			return nil, err
		}
		method = http.MethodPost
		path = "/license/" + operations[req.ActionID]
		auth = providers.APIKeyAuth{HeaderName: "product-secret-key", HeaderValue: productKey}
		form.Set("license_key", licenseKey)
		wrap = "license"
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	target := e.baseURL + path
	if encoded := query.Encode(); encoded != "" {
		target += "?" + encoded
	}
	headers := map[string]string{auth.HeaderName: auth.HeaderValue, "accept": "application/json"}
	var body any
	if len(form) > 0 {
		headers["content-type"] = "application/x-www-form-urlencoded;charset=UTF-8"
		body = form.Encode()
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: method, URL: target, Headers: headers, Body: body,
	})
	if err != nil {
		return nil, providers.ProviderRedactAll(err, secret)
	}
	payload, _ := providers.ProviderJSONValue(raw)
	if status < 200 || status >= 300 {
		return nil, providers.ProviderRedactError(payhipStatusError(status, payload), secret)
	}
	if req.ActionID == "payhip.delete_coupon" {
		return map[string]any{"deleted": true, "couponId": input["couponId"]}, nil
	}
	if wrap == "coupons" {
		record, _ := payload.(map[string]any)
		coupons := []any{}
		if record != nil {
			if items, ok := record["coupons"].([]any); ok {
				coupons = items
			} else if items, ok := record["data"].([]any); ok {
				coupons = items
			}
		}
		return map[string]any{"coupons": coupons, "raw": record}, nil
	}
	if wrap != "" {
		if record, ok := payload.(map[string]any); ok {
			if data, ok := record["data"].(map[string]any); ok {
				return map[string]any{wrap: data}, nil
			}
			return map[string]any{wrap: record}, nil
		}
	}

	return map[string]any{"result": payload}, nil
}

func payhipCouponForm(input map[string]any) (url.Values, error) {
	code, err := providers.ProviderInputString(input, "code")
	if err != nil {
		return nil, err
	}
	couponType, err := providers.ProviderInputString(input, "couponType")
	if err != nil {
		return nil, err
	}
	amountOff, hasAmount := input["amountOff"]
	percentOff, hasPercent := input["percentOff"]
	if hasAmount == hasPercent {
		return nil, contract.Errorf(contract.ErrInvalidInput, "Exactly one of amountOff or percentOff is required.")
	}
	if couponType == "single" && input["productKey"] == nil {
		return nil, contract.Errorf(contract.ErrInvalidInput, "productKey is required when couponType is single.")
	}
	form := url.Values{}
	form.Set("code", code)
	form.Set("coupon_type", couponType)
	pairs := []struct{ inputKey, formKey string }{
		{"notes", "notes"}, {"productKey", "product_key"}, {"collectionId", "collection_id"},
	}
	for _, pair := range pairs {
		if value := providers.ProviderOptionalString(input, pair.inputKey); value != "" {
			form.Set(pair.formKey, value)
		}
	}
	if hasAmount {
		form.Set("amount_off", providers.ProviderStringValue(amountOff))
	}
	if hasPercent {
		form.Set("percent_off", providers.ProviderStringValue(percentOff))
	}
	if value, ok := input["usageLimit"]; ok && value != nil {
		form.Set("usage_limit", providers.ProviderStringValue(value))
	}

	return form, nil
}

func payhipStatusError(status int, payload any) error {
	message := providers.ProviderErrorMessage(payload)
	if status == http.StatusBadRequest || status == http.StatusNotFound || status == http.StatusUnprocessableEntity {
		return contract.Errorf(contract.ErrInvalidInput, "%s", message)
	}

	return providers.ProviderStatusError(status, message)
}
