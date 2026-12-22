package ai

import (
	"context"
	"math"
	"net/http"

	"app/services/contract"
	"app/services/providers"
)

const (
	kieAIBaseURL           = "https://api.kie.ai"
	kieAIDownloadURLExpiry = 20 * 60
)

// kieAIExecutor implements the KIE.AI credit and download URL actions.
type kieAIExecutor struct {
	client  *http.Client
	baseURL string
}

func NewKieAIExecutor() *kieAIExecutor {
	return &kieAIExecutor{client: http.DefaultClient, baseURL: kieAIBaseURL}
}

func (e *kieAIExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, err := providers.ResolveAPIKey(req.Credentials, "KIE.AI", providers.APIKeyHeader("Authorization", "Bearer "))
	if err != nil {
		return nil, err
	}

	switch req.ActionID {
	case "kie_ai.get_account_credits":
		payload, err := e.request(ctx, auth, http.MethodGet, "/api/v1/chat/credit", nil)
		if err != nil {
			return nil, err
		}
		code, err := kieAIInteger(payload, "code")
		if err != nil {
			return nil, err
		}
		message, err := kieAIString(payload, "msg")
		if err != nil {
			return nil, err
		}
		credits, err := kieAIInteger(payload, "data")
		if err != nil {
			return nil, err
		}

		return map[string]any{"code": code, "message": message, "credits": credits}, nil

	case "kie_ai.get_download_url":
		url, err := providers.ProviderInputString(req.Input, "url")
		if err != nil {
			return nil, err
		}
		payload, err := e.request(ctx, auth, http.MethodPost, "/api/v1/common/download-url", map[string]any{"url": url})
		if err != nil {
			return nil, err
		}
		code, err := kieAIInteger(payload, "code")
		if err != nil {
			return nil, err
		}
		message, err := kieAIString(payload, "msg")
		if err != nil {
			return nil, err
		}
		downloadURL, err := kieAIString(payload, "data")
		if err != nil {
			return nil, err
		}

		return map[string]any{
			"code":             code,
			"message":          message,
			"downloadUrl":      downloadURL,
			"expiresInSeconds": kieAIDownloadURLExpiry,
		}, nil

	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
}

func (e *kieAIExecutor) request(
	ctx context.Context,
	auth providers.APIKeyAuth,
	method string,
	path string,
	body map[string]any,
) (map[string]any, error) {
	call := providers.ProviderCall{
		Method:  method,
		URL:     e.baseURL + path,
		Headers: map[string]string{auth.HeaderName: auth.HeaderValue},
	}
	if body != nil {
		call.Body = body
	}

	raw, status, err := providers.DoProviderCall(ctx, e.client, call)
	if err != nil {
		return nil, err
	}

	payload, err := providers.ProviderJSONObject(raw, "KIE.AI response")
	if err != nil {
		return nil, contract.Errorf(contract.ErrProviderRequest, "KIE.AI returned a non-JSON response.")
	}

	code := status
	if value, ok := payload["code"].(float64); ok && value >= 0 {
		code = int(value)
	}
	message, _ := payload["msg"].(string)
	if message == "" {
		message = http.StatusText(status)
	}
	if status < 200 || status >= 300 || code != http.StatusOK {
		switch code {
		case http.StatusUnprocessableEntity:
			return nil, contract.Errorf(contract.ErrInvalidInput, "%s", message)
		case http.StatusUnauthorized, http.StatusForbidden:
			return nil, providers.ProviderStatusError(http.StatusUnauthorized, message)
		case http.StatusTooManyRequests:
			return nil, providers.ProviderStatusError(http.StatusTooManyRequests, message)
		}
		if code < 400 {
			code = http.StatusBadGateway
		}

		return nil, providers.ProviderStatusError(code, message)
	}

	return payload, nil
}

func kieAIInteger(payload map[string]any, field string) (int, error) {
	value, ok := payload[field].(float64)
	if !ok || value != math.Trunc(value) {
		return 0, contract.Errorf(contract.ErrProviderRequest, "KIE.AI %s must be an integer.", field)
	}

	return int(value), nil
}

func kieAIString(payload map[string]any, field string) (string, error) {
	value, ok := payload[field].(string)
	if !ok {
		return "", contract.Errorf(contract.ErrProviderRequest, "KIE.AI %s must be a string.", field)
	}

	return value, nil
}
