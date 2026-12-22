package knowledge

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const abstractEmailValidationBaseURL = "https://emailvalidation.abstractapi.com"

// abstractExecutor implements the Abstract Email Validation action.
type abstractExecutor struct {
	client  *http.Client
	baseURL string
}

func NewAbstractExecutor() *abstractExecutor {
	return &abstractExecutor{client: http.DefaultClient, baseURL: abstractEmailValidationBaseURL}
}

func (e *abstractExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	if req.ActionID != "abstract.validate_email" {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	auth, err := providers.ResolveAPIKey(req.Credentials, "Abstract", providers.APIKeyQuery("api_key"))
	if err != nil {
		return nil, err
	}
	email, err := providers.ProviderInputString(req.Input, "email")
	if err != nil {
		return nil, err
	}

	query := url.Values{}
	query.Set(auth.QueryName, auth.QueryValue)
	query.Set("email", email)

	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: http.MethodGet,
		URL:    e.baseURL + "/v1/?" + query.Encode(),
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, auth.QueryValue)
	}
	if status < 200 || status >= 300 {
		return nil, abstractResponseError(raw, status, auth.QueryValue)
	}

	var payload any
	if err := json.Unmarshal(raw, &payload); err != nil {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Abstract returned a non-JSON response.")
	}

	return abstractNormalizeEmailValidation(payload)
}

// abstractResponseError maps an upstream failure, preferring the provider's
// own error message over the HTTP status text.
func abstractResponseError(raw []byte, status int, apiKey string) error {
	message := abstractErrorMessage(raw)
	if message == "" {
		message = http.StatusText(status)
	}
	if message == "" {
		message = "abstract request failed"
	}

	return providers.ProviderStatusError(status, providers.ProviderRedactKey(message, apiKey))
}

func abstractErrorMessage(raw []byte) string {
	var payload any
	if err := json.Unmarshal(raw, &payload); err != nil {
		if text := strings.TrimSpace(string(raw)); text != "" {
			return text
		}

		return ""
	}

	switch value := payload.(type) {
	case string:
		return strings.TrimSpace(value)
	case map[string]any:
		if object, ok := value["error"].(map[string]any); ok {
			if message, ok := abstractOptionalString(object["message"]); ok {
				return message
			}
		}
		if message, ok := abstractOptionalString(value["message"]); ok {
			return message
		}
		if message, ok := abstractOptionalString(value["error"]); ok {
			return message
		}
	}

	return ""
}

func abstractNormalizeEmailValidation(payload any) (map[string]any, error) {
	object, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Abstract returned an invalid email validation response.")
	}

	email, err := abstractReadString(object, "email")
	if err != nil {
		return nil, err
	}
	deliverability, err := abstractReadString(object, "deliverability")
	if err != nil {
		return nil, err
	}
	qualityScore, err := abstractReadNumber(object, "quality_score")
	if err != nil {
		return nil, err
	}

	var autocorrect any
	if value, ok := abstractOptionalString(object["autocorrect"]); ok {
		autocorrect = value
	}

	checkNames := []string{
		"is_valid_format",
		"is_free_email",
		"is_disposable_email",
		"is_role_email",
		"is_catchall_email",
		"is_mx_found",
		"is_smtp_valid",
	}
	checks := make(map[string]any, len(checkNames))
	for _, name := range checkNames {
		check, err := abstractReadCheckResult(object, name)
		if err != nil {
			return nil, err
		}
		checks[name] = check
	}

	return map[string]any{
		"email":             email,
		"autocorrect":       autocorrect,
		"deliverability":    deliverability,
		"qualityScore":      qualityScore,
		"isValidFormat":     checks["is_valid_format"],
		"isFreeEmail":       checks["is_free_email"],
		"isDisposableEmail": checks["is_disposable_email"],
		"isRoleEmail":       checks["is_role_email"],
		"isCatchallEmail":   checks["is_catchall_email"],
		"isMxFound":         checks["is_mx_found"],
		"isSmtpValid":       checks["is_smtp_valid"],
		"raw":               object,
	}, nil
}

// abstractReadCheckResult validates one Abstract boolean check, whose value is
// a tri-state (true, false or null) paired with a textual verdict.
func abstractReadCheckResult(input map[string]any, fieldName string) (map[string]any, error) {
	object, ok := input[fieldName].(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Abstract returned an invalid %s response.", fieldName)
	}
	text, err := abstractReadString(object, "text")
	if err != nil {
		return nil, err
	}
	if text != "TRUE" && text != "FALSE" && text != "UNKNOWN" {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Abstract returned an invalid %s.text response.", fieldName)
	}

	value := object["value"]
	switch value.(type) {
	case bool, nil:
	default:
		return nil, contract.Errorf(contract.ErrProviderRequest, "Abstract returned an invalid %s.value response.", fieldName)
	}

	return map[string]any{"value": value, "text": text}, nil
}

func abstractReadString(input map[string]any, fieldName string) (string, error) {
	value, ok := abstractOptionalString(input[fieldName])
	if !ok {
		return "", contract.Errorf(contract.ErrProviderRequest, "Abstract returned an invalid %s response.", fieldName)
	}

	return value, nil
}

func abstractReadNumber(input map[string]any, fieldName string) (float64, error) {
	value, ok := input[fieldName].(float64)
	if !ok {
		return 0, contract.Errorf(contract.ErrProviderRequest, "Abstract returned an invalid %s response.", fieldName)
	}

	return value, nil
}

// abstractOptionalString mirrors the upstream string cast: non-strings and
// blank strings are missing, everything else is trimmed.
func abstractOptionalString(value any) (string, bool) {
	text, ok := value.(string)
	if !ok {
		return "", false
	}
	text = strings.TrimSpace(text)

	return text, text != ""
}
