package comms

import (
	"context"
	"net/http"
	"net/url"

	"app/services/contract"
	"app/services/providers"
)

const veriphoneAPIBaseURL = "https://api.veriphone.io"

// veriphoneExecutor implements the Veriphone credits and phone verification actions.
type veriphoneExecutor struct {
	client  *http.Client
	baseURL string
}

func NewVeriphoneExecutor() *veriphoneExecutor {
	return &veriphoneExecutor{client: http.DefaultClient, baseURL: veriphoneAPIBaseURL}
}

func (e *veriphoneExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, err := providers.ResolveAPIKey(req.Credentials, "Veriphone", providers.APIKeyHeader("Authorization", "Bearer "))
	if err != nil {
		return nil, err
	}

	path := "/v2/credits"
	query := url.Values{}
	switch req.ActionID {
	case "veriphone.get_credits":
	case "veriphone.verify_phone_number":
		path = "/v2/verify"
		for _, field := range []string{"phone", "default_country"} {
			if value := providers.ProviderOptionalString(req.Input, field); value != "" {
				query.Set(field, value)
			}
		}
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

	payload := veriphonePayload(raw)
	if status < 200 || status >= 300 {
		message := veriphoneErrorMessage(payload, status)
		switch status {
		case http.StatusTooManyRequests, http.StatusPaymentRequired:
			return nil, providers.ProviderStatusError(http.StatusTooManyRequests, message)
		case http.StatusBadRequest:
			return nil, contract.Errorf(contract.ErrInvalidInput, "%s", message)
		default:
			return nil, providers.ProviderStatusError(status, message)
		}
	}

	record, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "veriphone response for %s was not a JSON object.", path)
	}

	return record, nil
}

func veriphonePayload(raw []byte) any {
	if len(raw) == 0 {
		return nil
	}
	value, err := providers.ProviderJSONValue(raw)
	if err != nil {
		return string(raw)
	}

	return value
}

func veriphoneErrorMessage(payload any, status int) string {
	if text, ok := payload.(string); ok && text != "" {
		return text
	}
	if record, ok := payload.(map[string]any); ok {
		for _, field := range []string{"message", "error", "status"} {
			if message, ok := record[field].(string); ok && message != "" {
				return message
			}
		}
	}

	return "veriphone request failed with " + http.StatusText(status)
}
