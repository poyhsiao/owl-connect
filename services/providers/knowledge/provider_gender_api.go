package knowledge

import (
	"context"
	"net/http"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const genderAPIBaseURL = "https://gender-api.com"

type genderAPIExecutor struct {
	client  *http.Client
	baseURL string
}

func NewGenderAPIExecutor() *genderAPIExecutor {
	return &genderAPIExecutor{client: http.DefaultClient, baseURL: genderAPIBaseURL}
}

func (e *genderAPIExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	apiKey, err := providers.ResolveAPIKey(req.Credentials, "Gender-API.com", providers.APIKeyHeader("Authorization", "Bearer "))
	if err != nil {
		return nil, err
	}
	redact := func(err error) error {
		return providers.ProviderRedactError(providers.ProviderRedactError(err, apiKey.HeaderValue), strings.TrimPrefix(apiKey.HeaderValue, "Bearer "))
	}
	headers := map[string]string{
		"accept":        "application/json",
		"authorization": apiKey.HeaderValue,
	}
	var method, path string
	var body any
	switch req.ActionID {
	case "gender_api.query_gender_by_first_name":
		first, err := providers.ProviderInputString(req.Input, "first_name")
		if err != nil {
			return nil, err
		}
		method, path = http.MethodPost, "/v2/gender/by-first-name"
		body = genderAPICompact(map[string]any{"first_name": first, "country": req.Input["country"], "locale": req.Input["locale"], "ip": req.Input["ip"], "id": req.Input["id"]})
	case "gender_api.query_gender_by_full_name":
		full, err := providers.ProviderInputString(req.Input, "full_name")
		if err != nil {
			return nil, err
		}
		method, path = http.MethodPost, "/v2/gender/by-full-name"
		body = genderAPICompact(map[string]any{"full_name": full, "country": req.Input["country"], "locale": req.Input["locale"], "ip": req.Input["ip"], "id": req.Input["id"]})
	case "gender_api.query_gender_by_email_address":
		email, err := providers.ProviderInputString(req.Input, "email")
		if err != nil {
			return nil, err
		}
		method, path = http.MethodPost, "/v2/gender/by-email-address"
		body = genderAPICompact(map[string]any{"email": email, "country": req.Input["country"], "locale": req.Input["locale"], "ip": req.Input["ip"], "id": req.Input["id"]})
	case "gender_api.get_country_of_origin":
		first, _ := req.Input["first_name"].(string)
		full, _ := req.Input["full_name"].(string)
		email, _ := req.Input["email"].(string)
		if strings.TrimSpace(first) == "" && strings.TrimSpace(full) == "" && strings.TrimSpace(email) == "" {
			return nil, contract.Errorf(contract.ErrInvalidInput, "first_name, full_name or email is required.")
		}
		method, path = http.MethodPost, "/v2/country-of-origin"
		body = genderAPICompact(map[string]any{"first_name": req.Input["first_name"], "full_name": req.Input["full_name"], "email": req.Input["email"], "id": req.Input["id"]})
	case "gender_api.get_statistics":
		method, path = http.MethodGet, "/v2/statistic"
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %q is not supported by gender_api.", req.ActionID)
	}
	if body != nil {
		headers["content-type"] = "application/json"
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{Method: method, URL: e.baseURL + path, Headers: headers, Body: body})
	if err != nil {
		return nil, redact(err)
	}
	payload, decodeErr := providers.ProviderJSONValue(raw)
	if decodeErr != nil {
		return nil, redact(decodeErr)
	}
	if status < 200 || status >= 300 {
		return nil, redact(genderAPIError(status, payload))
	}
	return payload, nil
}

func genderAPICompact(fields map[string]any) map[string]any {
	out := make(map[string]any, len(fields))
	for key, value := range fields {
		if value == nil || value == "" {
			continue
		}
		out[key] = value
	}
	return out
}

func genderAPIError(status int, payload any) error {
	object, _ := payload.(map[string]any)
	title, _ := object["title"].(string)
	detail, _ := object["detail"].(string)
	message := detail
	if message == "" {
		message = title
	}
	if message == "" {
		message = "Gender-API.com request failed"
	}
	lower := strings.ToLower(message + " " + title)
	if status == http.StatusPaymentRequired || status == http.StatusTooManyRequests || strings.Contains(lower, "limit") {
		return &contract.RuntimeError{Code: "rate_limited", Status: http.StatusTooManyRequests, Message: message}
	}
	if status == http.StatusUnauthorized || status == http.StatusForbidden || title == "invalid-auth-token" || title == "invalid-key" || title == "authorization-header-missing" {
		return providers.ProviderStatusError(http.StatusBadGateway, message)
	}
	return providers.ProviderStatusError(status, message)
}
