package marketing

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const coupontoolsAPIBaseURL = "https://api.coupontools.com"

type coupontoolsExecutor struct {
	client  *http.Client
	baseURL string
}

func NewCoupontoolsExecutor() *coupontoolsExecutor {
	return &coupontoolsExecutor{client: http.DefaultClient, baseURL: coupontoolsAPIBaseURL}
}

func (e *coupontoolsExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	switch req.ActionID {
	case "coupontools.list_coupons", "coupontools.get_coupon", "coupontools.create_single_use_url":
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Coupontools", providers.APIKeyHeader("x-client-id", ""))
	if err != nil {
		return nil, err
	}
	var credential struct {
		ClientSecret string `json:"clientSecret"`
	}
	if err := json.Unmarshal([]byte(req.Credentials), &credential); err != nil {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The Coupontools Connection credential must be JSON with apiKey and clientSecret.")
	}
	clientSecret := strings.TrimSpace(credential.ClientSecret)
	if clientSecret == "" {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The Coupontools Connection credential needs a clientSecret.")
	}

	var path string
	var body map[string]any
	switch req.ActionID {
	case "coupontools.list_coupons":
		path, body = "/v3/coupon/list", req.Input
	case "coupontools.get_coupon":
		campaign, err := providers.ProviderInputString(req.Input, "campaign")
		if err != nil {
			return nil, err
		}
		path = "/v3/coupon/info"
		body = map[string]any{"campaign": campaign}
		if value, exists := req.Input["show_usage_stats"]; exists {
			body["show_usage_stats"] = value
		}
	case "coupontools.create_single_use_url":
		campaign, err := providers.ProviderInputString(req.Input, "campaign")
		if err != nil {
			return nil, err
		}
		if req.Input["customvalcode"] != nil && req.Input["autovalcode"] != nil {
			return nil, contract.Errorf(contract.ErrInvalidInput, "customvalcode and autovalcode cannot be used together.")
		}
		path = "/v3/singleuse/create"
		body = make(map[string]any, len(req.Input)+1)
		for key, value := range req.Input {
			body[key] = value
		}
		body["campaign"] = campaign
	}
	if body == nil {
		body = map[string]any{}
	}

	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: http.MethodPost,
		URL:    strings.TrimRight(e.baseURL, "/") + path,
		Body:   body,
		Headers: map[string]string{
			auth.HeaderName:   auth.HeaderValue,
			"x-client-secret": clientSecret,
		},
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	payload, message := coupontoolsDecode(raw)
	statusObj, _ := payload["status"].(map[string]any)
	apiStatus, _ := statusObj["status"].(string)
	failed := status < 200 || status >= 300 || (apiStatus != "" && !strings.EqualFold(apiStatus, "OK"))
	if failed {
		message = providers.ProviderRedactKey(providers.ProviderRedactKey(message, secret), clientSecret)
		return nil, providers.ProviderStatusError(status, message)
	}

	switch req.ActionID {
	case "coupontools.list_coupons":
		coupons, ok := payload["coupon_info"].([]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Coupontools coupon_info must be an array.")
		}
		return map[string]any{"coupons": coupons, "raw": payload}, nil
	case "coupontools.get_coupon":
		coupon, ok := payload["coupon_info"].(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Coupontools coupon_info must be an object.")
		}
		return map[string]any{"coupon": coupon, "raw": payload}, nil
	default:
		url, _ := payload["single_use_url"].(string)
		code, _ := payload["single_use_code"].(string)
		url, code = strings.TrimSpace(url), strings.TrimSpace(code)
		if url == "" || code == "" {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Coupontools response did not include single_use_url and single_use_code.")
		}
		return map[string]any{"single_use_url": url, "single_use_code": code, "raw": payload}, nil
	}
}

func coupontoolsDecode(raw []byte) (map[string]any, string) {
	value, err := providers.ProviderJSONValue(raw)
	if err != nil {
		return map[string]any{}, strings.TrimSpace(string(raw))
	}
	record, ok := value.(map[string]any)
	if !ok {
		if text, ok := value.(string); ok {
			return map[string]any{}, strings.TrimSpace(text)
		}
		return map[string]any{}, ""
	}
	status, _ := record["status"].(map[string]any)
	if message, ok := status["message"].(string); ok && strings.TrimSpace(message) != "" {
		return record, strings.TrimSpace(message)
	}
	if message, ok := record["message"].(string); ok && strings.TrimSpace(message) != "" {
		return record, strings.TrimSpace(message)
	}
	return record, ""
}
