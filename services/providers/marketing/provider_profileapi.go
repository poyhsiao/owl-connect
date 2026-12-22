package marketing

import (
	"context"
	"encoding/json"
	"net/http"
	"regexp"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const (
	profileapiBaseURL   = "https://api.profileapi.com"
	profileapiVersion   = "2024-03-01"
	profileapiEmailPath = "/2024-03-01/email-contacts/reverse-lookup"
	profileapiPhonePath = "/2024-03-01/phone-contacts/reverse-lookup"
)

var profileapiPhonePattern = regexp.MustCompile(`^\+[1-9][0-9]{1,14}$`)

// ProfileAPIExecutor implements the profileAPI reverse lookups.
type ProfileAPIExecutor struct {
	Client  *http.Client
	BaseURL string
}

func NewProfileAPIExecutor() *ProfileAPIExecutor {
	return &ProfileAPIExecutor{}
}

func (e *ProfileAPIExecutor) baseURL() string {
	if e.BaseURL != "" {
		return e.BaseURL
	}

	return profileapiBaseURL
}

func (e *ProfileAPIExecutor) client() *http.Client {
	if e.Client != nil {
		return e.Client
	}

	return http.DefaultClient
}

func (e *ProfileAPIExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	var path, field string
	switch req.ActionID {
	case "profileapi.reverse_lookup_email":
		path, field = profileapiEmailPath, "email"
	case "profileapi.reverse_lookup_phone":
		path, field = profileapiPhonePath, "phone"
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	auth, err := providers.ResolveAPIKey(req.Credentials, "profileAPI", providers.APIKeyHeader("Authorization", "ApiKey "))
	if err != nil {
		return nil, err
	}
	value, err := providers.ProviderInputString(req.Input, field)
	if err != nil {
		return nil, err
	}
	value = strings.TrimSpace(value)
	if field == "phone" && !profileapiPhonePattern.MatchString(value) {
		return nil, contract.Errorf(contract.ErrInvalidInput, "phone must be an E.164 number including the leading plus sign.")
	}

	raw, status, err := providers.DoProviderCall(ctx, e.client(), providers.ProviderCall{
		Method:  http.MethodPost,
		URL:     e.baseURL() + path,
		Body:    map[string]any{field: value},
		Headers: map[string]string{auth.HeaderName: auth.HeaderValue},
	})
	if err != nil {
		return nil, err
	}

	payload, err := profileapiPayload(raw, status)
	if err != nil {
		return nil, err
	}
	if status < 200 || status >= 300 {
		return nil, profileapiStatusError(status, profileapiErrorMessage(payload))
	}

	return payload, nil
}

func profileapiPayload(raw []byte, status int) (any, error) {
	if len(raw) == 0 {
		return map[string]any{}, nil
	}

	var payload any
	if err := json.Unmarshal(raw, &payload); err != nil {
		if status >= 200 && status < 300 {
			return nil, contract.Errorf(contract.ErrProviderRequest, "profileAPI returned malformed JSON")
		}

		return map[string]any{"message": string(raw)}, nil
	}

	return payload, nil
}

func profileapiStatusError(status int, message string) error {
	if message == "" {
		message = "profileAPI request failed"
	}

	switch {
	case status == http.StatusUnauthorized || status == http.StatusForbidden:
		return providers.ProviderStatusError(status, message)
	case status == http.StatusTooManyRequests:
		return providers.ProviderStatusError(status, message)
	case status >= 400 && status < 500:
		return providers.ProviderStatusError(status, message)
	default:
		return providers.ProviderStatusError(status, message)
	}
}

func profileapiErrorMessage(payload any) string {
	record, _ := payload.(map[string]any)
	if message, ok := record["message"].(string); ok && message != "" {
		return message
	}
	if text, ok := record["error"].(string); ok && text != "" {
		return text
	}
	if nested, ok := record["error"].(map[string]any); ok {
		if message, ok := nested["message"].(string); ok && message != "" {
			return message
		}
	}

	return ""
}
