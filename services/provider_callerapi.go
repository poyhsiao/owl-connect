package services

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strings"
)

const callerapiBaseURL = "https://api.callerapi.com"

// callerapiExecutor implements the CallerAPI account and phone lookup actions.
type callerapiExecutor struct {
	client  *http.Client
	baseURL string
}

func newCallerapiExecutor() *callerapiExecutor {
	return &callerapiExecutor{client: http.DefaultClient, baseURL: callerapiBaseURL}
}

func (e *callerapiExecutor) Execute(ctx context.Context, req ExecuteRequest) (any, error) {
	switch req.ActionID {
	case "callerapi.get_user_information":
		return e.request(ctx, req, "/api/me", nil)
	case "callerapi.get_phone_number_information":
		phone := providerOptionalString(req.Input, "phone")
		hlr := "false"
		if flag, ok := req.Input["hlr"].(bool); ok && flag {
			hlr = "true"
		}

		return e.request(ctx, req, "/api/lookup/"+callerapiEncodeComponent(phone), url.Values{"hlr": {hlr}})
	default:
		return nil, runtimeErr(ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
}

func (e *callerapiExecutor) request(ctx context.Context, req ExecuteRequest, path string, query url.Values) (any, error) {
	auth, err := resolveAPIKey(req.Credentials, "CallerAPI", apiKeyHeader("x-auth", ""))
	if err != nil {
		return nil, err
	}
	endpoint := e.baseURL + path
	if len(query) > 0 {
		endpoint += "?" + query.Encode()
	}

	raw, status, err := doProviderCall(ctx, e.client, providerCall{
		Method:  http.MethodGet,
		URL:     endpoint,
		Headers: map[string]string{auth.HeaderName: auth.HeaderValue},
	})
	if err != nil {
		return nil, providerRedactError(err, auth.HeaderValue)
	}

	payload := callerapiPayload(raw)
	if status < 200 || status >= 300 {
		return nil, callerapiHTTPError(status, providerRedactKey(callerapiMessage(payload), auth.HeaderValue))
	}
	if providerError, ok := callerapiProviderError(payload); ok {
		return nil, callerapiPayloadError(providerError, auth.HeaderValue)
	}
	record, ok := payload.(map[string]any)
	if !ok {
		return nil, runtimeErr(ErrProviderRequest, "CallerAPI %s response must be an object.", path)
	}

	return record, nil
}

// QueryIdentity resolves the CallerAPI account of an API key. A key CallerAPI
// rejects is ErrCredentialInvalid; anything else stays a transient failure.
func (e *callerapiExecutor) QueryIdentity(ctx context.Context, credential string) (string, error) {
	auth, err := resolveAPIKey(credential, "CallerAPI", apiKeyHeader("x-auth", ""))
	if err != nil {
		return "", err
	}
	raw, status, err := doProviderCall(ctx, e.client, providerCall{
		Method:  http.MethodGet,
		URL:     e.baseURL + "/api/me",
		Headers: map[string]string{auth.HeaderName: auth.HeaderValue},
	})
	if err != nil {
		return "", providerRedactError(err, auth.HeaderValue)
	}
	payload := callerapiPayload(raw)
	if status == http.StatusUnauthorized || status == http.StatusForbidden {
		return "", runtimeErr(ErrCredentialInvalid, "CallerAPI rejected the API key: %s", providerRedactKey(callerapiMessage(payload), auth.HeaderValue))
	}
	if status < 200 || status >= 300 {
		return "", callerapiHTTPError(status, providerRedactKey(callerapiMessage(payload), auth.HeaderValue))
	}
	if providerError, ok := callerapiProviderError(payload); ok {
		if strings.ToLower(providerError.status) == "unauthorized" {
			return "", runtimeErr(ErrCredentialInvalid, "CallerAPI rejected the API key: %s", providerRedactKey(providerError.message, auth.HeaderValue))
		}

		return "", callerapiPayloadError(providerError, auth.HeaderValue)
	}
	record, ok := payload.(map[string]any)
	if !ok {
		return "", runtimeErr(ErrProviderRequest, "CallerAPI user response must be an object.")
	}
	if identity, ok := providerIdentity(record, "id", "key", "email", "username"); ok {
		return identity, nil
	}

	return "", runtimeErr(ErrProviderRequest, "CallerAPI returned a user without an id or email.")
}

func callerapiPayload(raw []byte) any {
	if len(raw) == 0 {
		return nil
	}
	payload, err := providerJSONValue(raw)
	if err != nil {
		return string(raw)
	}

	return payload
}

func callerapiHTTPError(status int, message string) error {
	switch {
	case status == http.StatusTooManyRequests || status == http.StatusPaymentRequired:
		return providerStatusError(http.StatusTooManyRequests, message)
	case status == http.StatusUnauthorized || status == http.StatusForbidden:
		return providerStatusError(http.StatusBadGateway, message)
	case status == http.StatusBadRequest:
		return providerStatusError(http.StatusBadRequest, message)
	default:
		return providerStatusError(status, message)
	}
}

type callerapiError struct {
	status  string
	message string
}

func callerapiProviderError(payload any) (callerapiError, bool) {
	record, ok := payload.(map[string]any)
	if !ok {
		return callerapiError{}, false
	}
	message := callerapiMessage(payload)
	status := ""
	if text, ok := record["status"].(string); ok {
		status = strings.TrimSpace(text)
	}
	lower := strings.ToLower(status)
	if message == "" && (lower == "" || lower == "success") {
		return callerapiError{}, false
	}
	if message != "" || lower == "error" || lower == "unauthorized" {
		if message == "" {
			message = status
		}
		if message == "" {
			message = "CallerAPI request failed"
		}

		return callerapiError{status: status, message: message}, true
	}

	return callerapiError{}, false
}

func callerapiPayloadError(providerError callerapiError, apiKey string) error {
	if strings.ToLower(providerError.status) == "unauthorized" {
		return providerStatusError(http.StatusBadGateway, providerRedactKey(providerError.message, apiKey))
	}

	return providerStatusError(http.StatusInternalServerError, providerRedactKey(providerError.message, apiKey))
}

func callerapiMessage(payload any) string {
	if text, ok := payload.(string); ok {
		return strings.TrimSpace(text)
	}
	if record, ok := payload.(map[string]any); ok {
		for _, name := range []string{"error", "message", "detail"} {
			if text, ok := record[name].(string); ok && strings.TrimSpace(text) != "" {
				return strings.TrimSpace(text)
			}
		}
	}

	return ""
}

// callerapiEncodeComponent mirrors JavaScript encodeURIComponent, which the
// reference uses for the phone number path segment.
func callerapiEncodeComponent(value string) string {
	var builder strings.Builder
	for index := range value {
		character := value[index]
		if (character >= 'A' && character <= 'Z') || (character >= 'a' && character <= 'z') ||
			(character >= '0' && character <= '9') || strings.ContainsRune("-_.!~*'()", rune(character)) {
			builder.WriteByte(character)

			continue
		}
		fmt.Fprintf(&builder, "%%%02X", character)
	}

	return builder.String()
}
