package comms

import (
	"app/services/contract"
	"app/services/providers"
	"context"
	"net/http"
	"net/url"
	"regexp"
	"strings"
)

const realPhoneValidationBaseURL = "https://api.realvalidation.com"

var tenDigitPhonePattern = regexp.MustCompile(`^\d{10}$`)

// realPhoneValidationExecutor implements the RealPhoneValidation phone checks.
type realPhoneValidationExecutor struct {
	client  *http.Client
	baseURL string
}

func NewRealPhoneValidationExecutor() *realPhoneValidationExecutor {
	return &realPhoneValidationExecutor{client: http.DefaultClient, baseURL: realPhoneValidationBaseURL}
}

func (e *realPhoneValidationExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, err := providers.ResolveAPIKey(req.Credentials, "RealPhoneValidation", providers.APIKeyQuery("token"))
	if err != nil {
		return nil, err
	}

	path := ""
	includeEnrichment := false
	switch req.ActionID {
	case "realphonevalidation.validate_phone_standard":
		path = "/rpvWebService/Turbo.php"
	case "realphonevalidation.validate_phone_v3":
		path = "/rpvWebService/TurboV3.php"
		includeEnrichment = true
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	phone, err := providers.ProviderInputString(req.Input, "phone")
	if err != nil {
		return nil, err
	}
	if !tenDigitPhonePattern.MatchString(strings.TrimSpace(phone)) {
		return nil, contract.Errorf(contract.ErrInvalidInput, "phone must be a 10-digit US phone number.")
	}

	params := url.Values{}
	params.Set("output", "json")
	params.Set("phone", strings.TrimSpace(phone))
	params.Set(auth.QueryName, auth.QueryValue)
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{Method: http.MethodGet, URL: e.baseURL + path + "?" + params.Encode()})
	if err != nil {
		return nil, providers.ProviderRedactError(err, auth.QueryValue)
	}
	payload, decodeErr := providers.ProviderJSONValue(raw)
	if status == http.StatusForbidden {
		return nil, providers.ProviderStatusError(http.StatusTooManyRequests, "RealPhoneValidation temporarily throttled the request.")
	}
	object, _ := payload.(map[string]any)
	if status < 200 || status >= 300 {
		message := ""
		if object != nil {
			message = providers.ProviderStringOrEmpty(object["error_text"])
			if message == "" {
				message = providers.ProviderStringOrEmpty(object["status"])
			}
		}
		return nil, providers.ProviderStatusError(status, message)
	}
	if decodeErr != nil {
		return nil, decodeErr
	}
	if object == nil {
		return nil, contract.Errorf(contract.ErrProviderRequest, "RealPhoneValidation returned an invalid response.")
	}

	statusText := providers.ProviderStringOrEmpty(object["status"])
	if statusText == "" {
		return nil, contract.Errorf(contract.ErrProviderRequest, "RealPhoneValidation response did not include a status field.")
	}
	errorText := providers.ProviderNullableString(object["error_text"])
	lowerStatus := strings.ToLower(statusText)
	if lowerStatus == "unauthorized" || errorText == "token is not valid" {
		return nil, providers.ProviderStatusError(http.StatusForbidden, statusText)
	}
	if lowerStatus == "invalid-format" || lowerStatus == "invalid-phone" || lowerStatus == "error" {
		return nil, providers.ProviderStatusError(http.StatusBadRequest, statusText)
	}
	if lowerStatus == "server-unavailable" {
		return nil, providers.ProviderStatusError(http.StatusServiceUnavailable, statusText)
	}

	result := map[string]any{
		"status":     statusText,
		"error_text": errorText,
		"phone_type": providers.ProviderNullableString(object["phone_type"]),
	}
	if includeEnrichment {
		result["caller_name"] = providers.ProviderNullableString(object["caller_name"])
		result["carrier"] = providers.ProviderNullableString(object["carrier"])
		result["caller_type"] = providers.ProviderNullableString(object["caller_type"])
	}

	return result, nil
}
