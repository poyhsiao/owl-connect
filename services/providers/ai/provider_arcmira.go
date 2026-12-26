package ai

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const arcmiraBaseURL = "https://api.arcmira.com/v1"

// arcmiraExecutor implements the Arcmira account, entity and transcript actions.
type arcmiraExecutor struct {
	client  *http.Client
	baseURL string
}

func NewArcmiraExecutor() *arcmiraExecutor {
	return &arcmiraExecutor{client: http.DefaultClient, baseURL: arcmiraBaseURL}
}

func (e *arcmiraExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Arcmira", providers.APIKeyHeader("Authorization", "Bearer "))
	if err != nil {
		return nil, err
	}

	result, err := e.perform(ctx, auth, secret, req)
	if err != nil {
		return nil, arcmiraActionError(err)
	}

	return result, nil
}

func (e *arcmiraExecutor) perform(ctx context.Context, auth providers.APIKeyAuth, secret string, req contract.ExecuteRequest) (any, error) {
	switch req.ActionID {
	case "arcmira.get_account":
		return e.request(ctx, auth, secret, "me", nil)
	case "arcmira.resolve_entity":
		return e.request(ctx, auth, secret, "entities/resolve", req.Input)
	case "arcmira.search_transcripts":
		return e.request(ctx, auth, secret, "search", req.Input)
	case "arcmira.get_transcript":
		videoID, err := providers.ProviderInputString(req.Input, "video_id")
		if err != nil {
			return nil, err
		}
		query := make(map[string]any, len(req.Input))
		for name, value := range req.Input {
			if name != "video_id" {
				query[name] = value
			}
		}

		return e.request(ctx, auth, secret, "transcripts/"+url.PathEscape(videoID), query)
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
}

func (e *arcmiraExecutor) request(ctx context.Context, auth providers.APIKeyAuth, secret, path string, input map[string]any) (any, error) {
	target, err := url.Parse(strings.TrimRight(e.baseURL, "/") + "/" + path)
	if err != nil {
		return nil, contract.Errorf(contract.ErrInvalidInput, "The Arcmira request URL is invalid.")
	}
	query := target.Query()
	for name, value := range input {
		if encoded, ok := arcmiraQueryValue(value); ok {
			query.Set(name, encoded)
		}
	}
	target.RawQuery = query.Encode()

	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  http.MethodGet,
		URL:     target.String(),
		Headers: map[string]string{auth.HeaderName: auth.HeaderValue},
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	payload, jsonErr := providers.ProviderJSONValue(raw)
	if jsonErr != nil {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Arcmira returned invalid JSON.")
	}
	if status < 200 || status >= 300 {
		return nil, arcmiraStatusError(status, providers.ProviderRedactKey(arcmiraErrorMessage(payload, status), secret))
	}

	return payload, nil
}

func arcmiraQueryValue(value any) (string, bool) {
	switch typed := value.(type) {
	case string:
		return typed, true
	case float64:
		return strconv.FormatFloat(typed, 'f', -1, 64), true
	case int:
		return strconv.Itoa(typed), true
	case bool:
		return strconv.FormatBool(typed), true
	default:
		return "", false
	}
}

func arcmiraErrorMessage(payload any, status int) string {
	if record, ok := payload.(map[string]any); ok {
		if nested, ok := record["error"].(map[string]any); ok {
			if message, ok := nested["message"].(string); ok && message != "" {
				return message
			}
		}
		if message, ok := record["message"].(string); ok && message != "" {
			return message
		}
	}

	return "Arcmira returned HTTP " + strconv.Itoa(status)
}

// arcmiraStatusError keeps the upstream status so QueryIdentity can tell a
// rejected key from a gateway failure; action calls remap it.
func arcmiraStatusError(status int, message string) error {
	code := "provider_error"
	switch status {
	case http.StatusPaymentRequired:
		code = "insufficient_credit"
	case http.StatusTooManyRequests:
		code = "rate_limited"
	}

	return &contract.RuntimeError{Code: code, Status: status, Message: message}
}

// arcmiraActionError reports a rejected key as a provider failure rather than
// passing the raw 401/403 status through to the caller.
func arcmiraActionError(err error) error {
	var runtimeError *contract.RuntimeError
	if errors.As(err, &runtimeError) && (runtimeError.Status == http.StatusUnauthorized || runtimeError.Status == http.StatusForbidden) {
		return providers.ProviderStatusError(runtimeError.Status, runtimeError.Message)
	}

	return err
}

// QueryIdentity reads the Arcmira account to prove the API key works.
func (e *arcmiraExecutor) QueryIdentity(ctx context.Context, credential string) (string, error) {
	auth, secret, err := providers.ResolveAPIKeySecret(credential, "Arcmira", providers.APIKeyHeader("Authorization", "Bearer "))
	if err != nil {
		return "", err
	}
	payload, err := e.request(ctx, auth, secret, "me", nil)
	if err != nil {
		var runtimeError *contract.RuntimeError
		if errors.As(err, &runtimeError) && (runtimeError.Status == http.StatusUnauthorized || runtimeError.Status == http.StatusForbidden) {
			return "", contract.Errorf(contract.ErrCredentialInvalid, "%s", providers.ProviderRedactKey(runtimeError.Message, secret))
		}
		return "", err
	}
	record, ok := payload.(map[string]any)
	if !ok {
		return "", contract.Errorf(contract.ErrProviderRequest, "Arcmira returned invalid JSON.")
	}
	account, ok := record["account"].(map[string]any)
	if !ok {
		return "", contract.Errorf(contract.ErrProviderRequest, "Arcmira response is missing account.")
	}
	id, ok := account["id"].(string)
	if !ok || strings.TrimSpace(id) == "" {
		return "", contract.Errorf(contract.ErrProviderRequest, "Arcmira account ID is missing.")
	}

	return strings.TrimSpace(id), nil
}
