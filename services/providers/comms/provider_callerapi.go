package comms

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strings"

	"app/services/contract"
	"app/services/credentials"
	"app/services/providers"
)

const callerapiBaseURL = "https://api.callerapi.com"

// callerapiExecutor implements the CallerAPI account and phone lookup actions.
type callerapiExecutor struct {
	client  *http.Client
	baseURL string
}

func NewCallerapiExecutor() *callerapiExecutor {
	return &callerapiExecutor{client: http.DefaultClient, baseURL: callerapiBaseURL}
}

func (e *callerapiExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	switch req.ActionID {
	case "callerapi.get_user_information":
		return e.request(ctx, req, "/api/me", nil)
	case "callerapi.get_phone_number_information":
		phone := providers.ProviderOptionalString(req.Input, "phone")
		hlr := "false"
		if flag, ok := req.Input["hlr"].(bool); ok && flag {
			hlr = "true"
		}

		return e.request(ctx, req, "/api/lookup/"+callerapiEncodeComponent(phone), url.Values{"hlr": {hlr}})
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
}

func (e *callerapiExecutor) request(ctx context.Context, req contract.ExecuteRequest, path string, query url.Values) (any, error) {
	auth, err := providers.ResolveAPIKey(req.Credentials, "CallerAPI", providers.APIKeyHeader("x-auth", ""))
	if err != nil {
		return nil, err
	}
	endpoint := e.baseURL + path
	if len(query) > 0 {
		endpoint += "?" + query.Encode()
	}

	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  http.MethodGet,
		URL:     endpoint,
		Headers: map[string]string{auth.HeaderName: auth.HeaderValue},
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, auth.HeaderValue)
	}

	payload := callerapiPayload(raw)
	if status < 200 || status >= 300 {
		return nil, callerapiHTTPError(status, providers.ProviderRedactKey(callerapiMessage(payload), auth.HeaderValue))
	}
	if providerError, ok := callerapiProviderError(payload); ok {
		return nil, callerapiPayloadError(providerError, auth.HeaderValue)
	}
	record, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "CallerAPI %s response must be an object.", path)
	}

	return record, nil
}

// CallerAPIIdentitySpec declares CallerAPI's identity query; IdentityRunner
// owns the auth, call, classify, parse, extract and redact flow.
var CallerAPIIdentitySpec = credentials.IdentitySpec{
	Label:           "CallerAPI",
	Path:            "/api/me",
	Injection:       providers.APIKeyHeader("x-auth", ""),
	ErrorMessage:    callerapiErrorMessage,
	PayloadError:    callerapiIdentityPayloadError,
	IdentityFields:  []string{"id", "key", "email", "username"},
	InvalidResponse: "CallerAPI user response must be an object.",
	MissingIdentity: "CallerAPI returned a user without an id or email.",
}

// QueryIdentity resolves the CallerAPI account of an API key. A key CallerAPI
// rejects is contract.ErrCredentialInvalid; anything else stays a transient failure.
func (e *callerapiExecutor) QueryIdentity(ctx context.Context, credential string) (string, error) {
	return providers.NewIdentityRunner(e.client, e.baseURL, CallerAPIIdentitySpec).QueryIdentity(ctx, credential)
}

func callerapiErrorMessage(raw []byte) string {
	return callerapiMessage(callerapiPayload(raw))
}

// callerapiIdentityPayloadError applies CallerAPI's in-body error status to an
// identity query: an unauthorized payload is a rejected credential, any other
// provider error keeps its action-path mapping. The runner redacts the message.
func callerapiIdentityPayloadError(payload any) error {
	providerError, ok := callerapiProviderError(payload)
	if !ok {
		return nil
	}
	if strings.ToLower(providerError.status) == "unauthorized" {
		return providers.IdentityStatusError("CallerAPI", http.StatusUnauthorized, providerError.message)
	}

	return callerapiPayloadError(providerError, "")
}

func callerapiPayload(raw []byte) any {
	if len(raw) == 0 {
		return nil
	}
	payload, err := providers.ProviderJSONValue(raw)
	if err != nil {
		return string(raw)
	}

	return payload
}

func callerapiHTTPError(status int, message string) error {
	switch {
	case status == http.StatusTooManyRequests || status == http.StatusPaymentRequired:
		return providers.ProviderStatusError(http.StatusTooManyRequests, message)
	case status == http.StatusUnauthorized || status == http.StatusForbidden:
		return providers.ProviderStatusError(http.StatusBadGateway, message)
	case status == http.StatusBadRequest:
		return providers.ProviderStatusError(http.StatusBadRequest, message)
	default:
		return providers.ProviderStatusError(status, message)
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
		return providers.ProviderStatusError(http.StatusBadGateway, providers.ProviderRedactKey(providerError.message, apiKey))
	}

	return providers.ProviderStatusError(http.StatusInternalServerError, providers.ProviderRedactKey(providerError.message, apiKey))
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
