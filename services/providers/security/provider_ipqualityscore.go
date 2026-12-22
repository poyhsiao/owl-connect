package security

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const ipqualityscoreBaseURL = "https://www.ipqualityscore.com"

// IPQualityScoreExecutor implements IPQualityScore fraud detection actions.
// The API key is embedded in the request URL path:
// /api/json/{family}/{apiKey}/{value}.
type IPQualityScoreExecutor struct {
	Client  *http.Client
	BaseURL string
}

func NewIPQualityScoreExecutor() *IPQualityScoreExecutor {
	return &IPQualityScoreExecutor{}
}

func (e *IPQualityScoreExecutor) baseURL() string {
	if e.BaseURL != "" {
		return e.BaseURL
	}

	return ipqualityscoreBaseURL
}

func (e *IPQualityScoreExecutor) client() *http.Client {
	if e.Client != nil {
		return e.Client
	}

	return http.DefaultClient
}

func (e *IPQualityScoreExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	family := ""
	value := ""
	query := url.Values{}
	switch req.ActionID {
	case "ipqualityscore.check_ip_reputation":
		ipAddress, err := providers.ProviderInputString(req.Input, "ipAddress")
		if err != nil {
			return nil, err
		}
		if net.ParseIP(ipAddress) == nil {
			return nil, contract.Errorf(contract.ErrInvalidInput, "ipAddress must be a valid IPv4 or IPv6 address.")
		}
		family, value = "ip", ipAddress
		if err := ipqualityscoreSetInt(query, "strictness", req.Input, "strictness"); err != nil {
			return nil, err
		}
		if err := ipqualityscoreSetBool(query, "allow_public_access_points", req.Input, "allowPublicAccessPoints"); err != nil {
			return nil, err
		}
		ipqualityscoreSetString(query, "user_agent", req.Input, "userAgent")
		ipqualityscoreSetString(query, "user_language", req.Input, "userLanguage")
	case "ipqualityscore.validate_email":
		email, err := providers.ProviderInputString(req.Input, "email")
		if err != nil {
			return nil, err
		}
		family, value = "email", email
		if err := ipqualityscoreSetInt(query, "timeout", req.Input, "timeout"); err != nil {
			return nil, err
		}
		if err := ipqualityscoreSetInt(query, "abuse_strictness", req.Input, "abuseStrictness"); err != nil {
			return nil, err
		}
	case "ipqualityscore.validate_phone":
		phone, err := providers.ProviderInputString(req.Input, "phone")
		if err != nil {
			return nil, err
		}
		family, value = "phone", phone
		if err := ipqualityscoreSetInt(query, "strictness", req.Input, "strictness"); err != nil {
			return nil, err
		}
		if err := ipqualityscoreSetCountry(query, req.Input); err != nil {
			return nil, err
		}
	case "ipqualityscore.scan_url":
		scanURL, err := providers.ProviderInputString(req.Input, "url")
		if err != nil {
			return nil, err
		}
		family, value = "url", scanURL
		if err := ipqualityscoreSetInt(query, "strictness", req.Input, "strictness"); err != nil {
			return nil, err
		}
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	auth, err := providers.ResolveAPIKey(req.Credentials, "IPQualityScore", providers.APIKeyPath())
	if err != nil {
		return nil, err
	}

	requestURL := providers.APIKeyPathURL(
		e.baseURL()+"/api/json/"+family+"/{apiKey}/"+url.PathEscape(value),
		auth,
	)
	if encoded := query.Encode(); encoded != "" {
		requestURL += "?" + encoded
	}

	raw, status, err := providers.DoProviderCall(ctx, e.client(), providers.ProviderCall{
		Method: http.MethodGet,
		URL:    requestURL,
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, auth.PathValue)
	}

	payload := ipqualityscorePayload(raw)
	if status < 200 || status >= 300 {
		return nil, ipqualityscoreStatusError(status, payload)
	}

	record, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "IPQualityScore returned a non-object JSON response.")
	}
	if success, ok := record["success"].(bool); ok && !success {
		return nil, ipqualityscoreStatusError(status, payload)
	}

	return record, nil
}

func ipqualityscorePayload(raw []byte) any {
	text := strings.TrimSpace(string(raw))
	if text == "" {
		return nil
	}

	var payload any
	if err := json.Unmarshal(raw, &payload); err != nil {
		return text
	}

	return payload
}

func ipqualityscoreStatusError(status int, payload any) error {
	message := ipqualityscoreErrorMessage(payload)
	if message == "" {
		message = fmt.Sprintf("IPQualityScore request failed with HTTP %d.", status)
	}
	lowerMessage := strings.ToLower(message)

	if status == http.StatusTooManyRequests || status == http.StatusPaymentRequired ||
		strings.Contains(lowerMessage, "insufficient credits") {
		return providers.ProviderStatusError(http.StatusTooManyRequests, message)
	}

	if strings.Contains(lowerMessage, "invalid api key") || strings.Contains(lowerMessage, "api key") ||
		status == http.StatusUnauthorized || status == http.StatusForbidden {
		if status < 400 {
			status = http.StatusUnauthorized
		}

		return providers.ProviderStatusError(status, message)
	}

	if status == http.StatusBadRequest ||
		strings.Contains(lowerMessage, "invalid ip") ||
		strings.Contains(lowerMessage, "invalid email") ||
		strings.Contains(lowerMessage, "invalid phone") ||
		strings.Contains(lowerMessage, "invalid url") {
		return providers.ProviderStatusError(http.StatusBadRequest, message)
	}

	if status < 400 {
		status = http.StatusBadGateway
	}

	return providers.ProviderStatusError(status, message)
}

func ipqualityscoreErrorMessage(payload any) string {
	if text, ok := payload.(string); ok {
		return strings.TrimSpace(text)
	}
	if record, ok := payload.(map[string]any); ok {
		for _, field := range []string{"message", "error"} {
			if text, ok := record[field].(string); ok && strings.TrimSpace(text) != "" {
				return strings.TrimSpace(text)
			}
		}
	}

	return ""
}

func ipqualityscoreSetInt(query url.Values, name string, input map[string]any, field string) error {
	value, present, err := providers.ProviderOptionalInt(input, field)
	if err != nil {
		return err
	}
	if present {
		query.Set(name, strconv.Itoa(value))
	}

	return nil
}

func ipqualityscoreSetBool(query url.Values, name string, input map[string]any, field string) error {
	value, present := input[field]
	if !present {
		return nil
	}
	flag, ok := value.(bool)
	if !ok {
		return contract.Errorf(contract.ErrInvalidInput, "%s must be a boolean.", field)
	}
	query.Set(name, strconv.FormatBool(flag))

	return nil
}

func ipqualityscoreSetString(query url.Values, name string, input map[string]any, field string) {
	if text := strings.TrimSpace(providers.ProviderOptionalString(input, field)); text != "" {
		query.Set(name, text)
	}
}

func ipqualityscoreSetCountry(query url.Values, input map[string]any) error {
	value, present := input["country"]
	if !present {
		return nil
	}
	items, ok := value.([]any)
	if !ok {
		return contract.Errorf(contract.ErrInvalidInput, "country must be an array of country codes.")
	}
	for _, item := range items {
		text, ok := item.(string)
		if !ok || strings.TrimSpace(text) == "" {
			return contract.Errorf(contract.ErrInvalidInput, "country must contain non-empty country code strings.")
		}
		query.Add("country[]", strings.ToUpper(strings.TrimSpace(text)))
	}

	return nil
}
