package services

import (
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

func newRealPhoneValidationExecutor() *realPhoneValidationExecutor {
	return &realPhoneValidationExecutor{client: http.DefaultClient, baseURL: realPhoneValidationBaseURL}
}

func (e *realPhoneValidationExecutor) Execute(ctx context.Context, req ExecuteRequest) (any, error) {
	auth, err := resolveAPIKey(req.Credentials, "RealPhoneValidation", apiKeyQuery("token"))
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
		return nil, runtimeErr(ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	phone, err := providerInputString(req.Input, "phone")
	if err != nil {
		return nil, err
	}
	if !tenDigitPhonePattern.MatchString(strings.TrimSpace(phone)) {
		return nil, runtimeErr(ErrInvalidInput, "phone must be a 10-digit US phone number.")
	}

	params := url.Values{}
	params.Set("output", "json")
	params.Set("phone", strings.TrimSpace(phone))
	params.Set(auth.QueryName, auth.QueryValue)
	raw, status, err := doProviderCall(ctx, e.client, providerCall{Method: http.MethodGet, URL: e.baseURL + path + "?" + params.Encode()})
	if err != nil {
		return nil, providerRedactError(err, auth.QueryValue)
	}
	payload, decodeErr := providerJSONValue(raw)
	if status == http.StatusForbidden {
		return nil, providerStatusError(http.StatusTooManyRequests, "RealPhoneValidation temporarily throttled the request.")
	}
	object, _ := payload.(map[string]any)
	if status < 200 || status >= 300 {
		message := ""
		if object != nil {
			message = stringOrEmpty(object["error_text"])
			if message == "" {
				message = stringOrEmpty(object["status"])
			}
		}
		return nil, providerStatusError(status, message)
	}
	if decodeErr != nil {
		return nil, decodeErr
	}
	if object == nil {
		return nil, runtimeErr(ErrProviderRequest, "RealPhoneValidation returned an invalid response.")
	}

	statusText := stringOrEmpty(object["status"])
	if statusText == "" {
		return nil, runtimeErr(ErrProviderRequest, "RealPhoneValidation response did not include a status field.")
	}
	errorText := nullableString(object["error_text"])
	lowerStatus := strings.ToLower(statusText)
	if lowerStatus == "unauthorized" || errorText == "token is not valid" {
		return nil, providerStatusError(http.StatusForbidden, statusText)
	}
	if lowerStatus == "invalid-format" || lowerStatus == "invalid-phone" || lowerStatus == "error" {
		return nil, providerStatusError(http.StatusBadRequest, statusText)
	}
	if lowerStatus == "server-unavailable" {
		return nil, providerStatusError(http.StatusServiceUnavailable, statusText)
	}

	result := map[string]any{
		"status":     statusText,
		"error_text": errorText,
		"phone_type": nullableString(object["phone_type"]),
	}
	if includeEnrichment {
		result["caller_name"] = nullableString(object["caller_name"])
		result["carrier"] = nullableString(object["carrier"])
		result["caller_type"] = nullableString(object["caller_type"])
	}

	return result, nil
}
