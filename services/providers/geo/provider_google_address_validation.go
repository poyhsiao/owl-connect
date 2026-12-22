package geo

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const googleAddressValidationBaseURL = "https://addressvalidation.googleapis.com"

type googleAddressValidationExecutor struct {
	client  *http.Client
	baseURL string
}

func NewGoogleAddressValidationExecutor() *googleAddressValidationExecutor {
	return &googleAddressValidationExecutor{client: http.DefaultClient, baseURL: googleAddressValidationBaseURL}
}

func (e *googleAddressValidationExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	path := ""
	switch req.ActionID {
	case "google_address_validation.validate_address":
		path = "/v1:validateAddress"
	case "google_address_validation.provide_validation_feedback":
		path = "/v1:provideValidationFeedback"
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	auth, err := providers.ResolveAPIKey(req.Credentials, "Google Address Validation", providers.APIKeyQuery("key"))
	if err != nil {
		return nil, err
	}

	query := url.Values{}
	query.Set(auth.QueryName, auth.QueryValue)

	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: http.MethodPost,
		URL:    e.baseURL + path + "?" + query.Encode(),
		Body:   req.Input,
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, auth.QueryValue)
	}

	payload := map[string]any{}
	if len(strings.TrimSpace(string(raw))) > 0 {
		if err := json.Unmarshal(raw, &payload); err != nil {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Google Address Validation returned invalid JSON.")
		}
	}
	if status < 200 || status >= 300 {
		message := googleAddressValidationMessage(payload)
		if message == "" {
			message = "Google Address Validation request failed with " + strconv.Itoa(status)
		}
		message = providers.ProviderRedactKey(message, auth.QueryValue)
		if status == http.StatusBadRequest || status == http.StatusUnauthorized || status == http.StatusForbidden {
			return nil, contract.Errorf(contract.ErrInvalidInput, "%s", message)
		}
		return nil, providers.ProviderStatusError(status, message)
	}

	return payload, nil
}

func googleAddressValidationMessage(payload map[string]any) string {
	if errorObject, ok := payload["error"].(map[string]any); ok {
		if message, ok := errorObject["message"].(string); ok && strings.TrimSpace(message) != "" {
			return message
		}
	}
	if message, ok := payload["message"].(string); ok && strings.TrimSpace(message) != "" {
		return message
	}

	return ""
}
