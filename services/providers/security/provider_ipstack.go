package security

import (
	"app/services/contract"
	"app/services/providers"
	"context"
	"net/http"
	"net/url"
	"strings"
)

const ipstackBaseURL = "https://api.ipstack.com"

// ipstackExecutor implements the ipstack geolocation actions.
type ipstackExecutor struct {
	client  *http.Client
	baseURL string
}

func NewIpstackExecutor() *ipstackExecutor {
	return &ipstackExecutor{client: http.DefaultClient, baseURL: ipstackBaseURL}
}

func (e *ipstackExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, err := providers.ResolveAPIKey(req.Credentials, "ipstack", providers.APIKeyQuery("access_key"))
	if err != nil {
		return nil, err
	}

	path := ""
	switch req.ActionID {
	case "ipstack.lookup_current_ip":
		path = "/check"
	case "ipstack.lookup_ip":
		ip, err := providers.ProviderInputString(req.Input, "ip")
		if err != nil {
			return nil, err
		}
		path = "/" + url.PathEscape(ip)
	case "ipstack.bulk_lookup":
		items, ok := req.Input["ips"].([]any)
		if !ok || len(items) == 0 || len(items) > 50 {
			return nil, contract.Errorf(contract.ErrInvalidInput, "ips must be an array of 1 to 50 IP addresses.")
		}
		ips := make([]string, 0, len(items))
		for _, item := range items {
			text, ok := item.(string)
			if !ok || strings.TrimSpace(text) == "" {
				return nil, contract.Errorf(contract.ErrInvalidInput, "ips must contain non-empty strings.")
			}
			ips = append(ips, url.PathEscape(text))
		}
		path = "/" + strings.Join(ips, ",")
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	params := url.Values{}
	params.Set(auth.QueryName, auth.QueryValue)
	if raw, present := req.Input["fields"]; present && raw != nil {
		items, ok := raw.([]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrInvalidInput, "fields must be an array of strings.")
		}
		for index, item := range items {
			if text, ok := item.(string); !ok || strings.TrimSpace(text) == "" {
				return nil, contract.Errorf(contract.ErrInvalidInput, "fields[%d] must be a non-empty string.", index)
			}
		}
		if fields := providers.ProviderStringListQuery(raw); fields != "" {
			params.Set("fields", fields)
		}
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{Method: http.MethodGet, URL: e.baseURL + path + "?" + params.Encode()})
	if err != nil {
		return nil, providers.ProviderRedactError(err, auth.QueryValue)
	}
	payload, decodeErr := providers.ProviderJSONValue(raw)
	if decodeErr != nil {
		return nil, decodeErr
	}
	if object, ok := payload.(map[string]any); ok {
		if success, ok := object["success"].(bool); ok && !success {
			return nil, ipstackPayloadError(object, status)
		}
	}
	if status < 200 || status >= 300 {
		return nil, providers.ProviderStatusError(status, http.StatusText(status))
	}

	return payload, nil
}

func ipstackPayloadError(payload map[string]any, status int) error {
	message := "ipstack request failed"
	code := 0
	errorType := ""
	if object, ok := payload["error"].(map[string]any); ok {
		if info := providers.ProviderStringOrEmpty(object["info"]); info != "" {
			message = info
		}
		if number, ok := object["code"].(float64); ok {
			code = int(number)
		}
		errorType = providers.ProviderStringOrEmpty(object["type"])
	}
	switch {
	case code == 104 || errorType == "usage_limit_reached":
		return providers.ProviderStatusError(http.StatusTooManyRequests, message)
	case code == 101 || errorType == "invalid_access_key":
		return providers.ProviderStatusError(http.StatusUnauthorized, message)
	case code == 102 || code == 103 || code == 105:
		return providers.ProviderStatusError(http.StatusBadRequest, message)
	}

	return providers.ProviderStatusError(status, message)
}
