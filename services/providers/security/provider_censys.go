package security

import (
	"context"
	"net/http"
	"net/url"

	"app/services/contract"
	"app/services/providers"
)

const censysAPIBaseURL = "https://api.platform.censys.io/v3"

// censysExecutor implements the Censys asset lookup actions.
type censysExecutor struct {
	client  *http.Client
	baseURL string
}

func NewCensysExecutor() *censysExecutor {
	return &censysExecutor{client: http.DefaultClient, baseURL: censysAPIBaseURL}
}

func (e *censysExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, err := providers.ResolveAPIKey(req.Credentials, "Censys", providers.APIKeyHeader("Authorization", "Bearer "))
	if err != nil {
		return nil, err
	}

	var path, outputField string
	query := url.Values{}
	switch req.ActionID {
	case "censys.get_host":
		hostID, err := providers.ProviderInputString(req.Input, "host_id")
		if err != nil {
			return nil, err
		}
		path, outputField = "/global/asset/host/"+url.PathEscape(hostID), "host"
		censysAssetQuery(query, req.Input)
	case "censys.get_certificate":
		certificateID, err := providers.ProviderInputString(req.Input, "certificate_id")
		if err != nil {
			return nil, err
		}
		path, outputField = "/global/asset/certificate/"+url.PathEscape(certificateID), "certificate"
	case "censys.get_web_property":
		webPropertyID, err := providers.ProviderInputString(req.Input, "webproperty_id")
		if err != nil {
			return nil, err
		}
		path, outputField = "/global/asset/webproperty/"+url.PathEscape(webPropertyID), "webProperty"
		censysAssetQuery(query, req.Input)
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	requestURL := e.baseURL + path
	if encoded := query.Encode(); encoded != "" {
		requestURL += "?" + encoded
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  http.MethodGet,
		URL:     requestURL,
		Headers: map[string]string{auth.HeaderName: auth.HeaderValue},
	})
	if err != nil {
		return nil, err
	}

	payload, err := providers.ProviderJSONValue(raw)
	if err != nil {
		if status < 200 || status >= 300 {
			payload = string(raw)
		} else {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Censys returned invalid JSON.")
		}
	}
	if status < 200 || status >= 300 {
		message := censysMessage(payload)
		if message == "" {
			message = "Censys request failed."
		}
		if status >= 400 && status < 500 && status != http.StatusTooManyRequests {
			return nil, contract.Errorf(contract.ErrInvalidInput, "%s", message)
		}

		return nil, providers.ProviderStatusError(status, message)
	}

	record, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Censys returned an invalid JSON response.")
	}

	return map[string]any{outputField: censysNormalizeAsset(record)}, nil
}

func censysAssetQuery(query url.Values, input map[string]any) {
	if value := providers.ProviderOptionalString(input, "at_time"); value != "" {
		query.Set("at_time", value)
	}
}

func censysNormalizeAsset(payload map[string]any) map[string]any {
	result := payload
	if object, ok := payload["result"].(map[string]any); ok {
		result = object
	}
	if resource, ok := result["resource"].(map[string]any); ok {
		return resource
	}

	return result
}

func censysMessage(payload any) string {
	if text, ok := payload.(string); ok && text != "" {
		return text
	}
	record, ok := payload.(map[string]any)
	if !ok {
		return ""
	}
	for _, field := range []string{"message", "error", "detail", "title"} {
		if message, ok := record[field].(string); ok && message != "" {
			return message
		}
	}
	if nested, ok := record["error"].(map[string]any); ok {
		for _, field := range []string{"message", "detail", "title"} {
			if message, ok := nested[field].(string); ok && message != "" {
				return message
			}
		}
	}
	if errors, ok := record["errors"].([]any); ok {
		for _, item := range errors {
			if message, ok := item.(string); ok && message != "" {
				return message
			}
			if nested, ok := item.(map[string]any); ok {
				for _, field := range []string{"message", "detail", "title"} {
					if message, ok := nested[field].(string); ok && message != "" {
						return message
					}
				}
			}
		}
	}

	return ""
}
