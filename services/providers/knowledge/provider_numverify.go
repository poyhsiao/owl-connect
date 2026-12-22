package knowledge

import (
	"context"
	"net/http"
	"net/url"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const numverifyBaseURL = "https://apilayer.net/api"

type numverifyExecutor struct {
	client  *http.Client
	baseURL string
}

func NewNumverifyExecutor() *numverifyExecutor {
	return &numverifyExecutor{client: http.DefaultClient, baseURL: numverifyBaseURL}
}

func (e *numverifyExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	if req.ActionID != "numverify.validate_phone_number" && req.ActionID != "numverify.list_countries" {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	auth, err := providers.ResolveAPIKey(req.Credentials, "Numverify", providers.APIKeyQuery("access_key"))
	if err != nil {
		return nil, err
	}

	switch req.ActionID {
	case "numverify.validate_phone_number":
		number, err := providers.ProviderInputString(req.Input, "number")
		if err != nil {
			return nil, err
		}
		query := url.Values{}
		query.Set(auth.QueryName, auth.QueryValue)
		query.Set("number", number)
		if countryCode := strings.ToUpper(strings.TrimSpace(providers.ProviderOptionalString(req.Input, "country_code"))); countryCode != "" {
			query.Set("country_code", countryCode)
		}

		return e.call(ctx, "/validate", query, auth.QueryValue)
	case "numverify.list_countries":
		query := url.Values{}
		query.Set(auth.QueryName, auth.QueryValue)
		payload, err := e.call(ctx, "/countries", query, auth.QueryValue)
		if err != nil {
			return nil, err
		}

		return map[string]any{"countries": payload}, nil
	}

	return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
}

func (e *numverifyExecutor) call(ctx context.Context, endpoint string, query url.Values, apiKey string) (any, error) {
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: http.MethodGet,
		URL:    e.baseURL + endpoint + "?" + query.Encode(),
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, apiKey)
	}

	payload, err := providers.ProviderJSONObject(raw, "Numverify")
	if err != nil {
		if status >= 200 && status < 300 {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Numverify returned invalid JSON (HTTP %d).", status)
		}
		return nil, providers.ProviderStatusError(status, "Numverify request failed (HTTP "+http.StatusText(status)+").")
	}

	errorObject, _ := payload["error"].(map[string]any)
	success, hasSuccess := payload["success"].(bool)
	if status >= 200 && status < 300 && (!hasSuccess || success) && errorObject == nil {
		return payload, nil
	}

	errorType, _ := errorObject["type"].(string)
	info, _ := errorObject["info"].(string)
	message := info
	if message == "" {
		message = "Numverify request failed (HTTP " + http.StatusText(status) + ")"
	}
	if errorType != "" {
		message = errorType + ": " + message
	}
	message = providers.ProviderRedactKey(message, apiKey)

	switch {
	case errorType == "invalid_access_key" || errorType == "missing_access_key":
		return nil, providers.ProviderStatusError(http.StatusUnauthorized, message)
	case errorType == "usage_limit_reached" || errorType == "rate_limit_reached" || status == http.StatusTooManyRequests:
		return nil, providers.ProviderStatusError(http.StatusTooManyRequests, message)
	case errorType == "no_phone_number_provided" || errorType == "non_numeric_phone_number_provided" || errorType == "invalid_country_code":
		return nil, contract.Errorf(contract.ErrInvalidInput, "%s", message)
	default:
		if status >= 200 && status < 300 {
			status = http.StatusBadGateway
		}
		return nil, providers.ProviderStatusError(status, message)
	}
}
