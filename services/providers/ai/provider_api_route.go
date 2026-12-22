package ai

import (
	"context"
	"net/http"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const apiRouteBaseURL = "https://global.api-route.com/v1"

// APIRouteExecutor implements the API Route model gateway actions.
type APIRouteExecutor struct {
	Client  *http.Client
	BaseURL string
}

func NewAPIRouteExecutor() *APIRouteExecutor {
	return &APIRouteExecutor{}
}

func (e *APIRouteExecutor) baseURL() string {
	if e.BaseURL != "" {
		return e.BaseURL
	}

	return apiRouteBaseURL
}

func (e *APIRouteExecutor) client() *http.Client {
	if e.Client != nil {
		return e.Client
	}

	return http.DefaultClient
}

func (e *APIRouteExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, err := providers.ResolveAPIKey(req.Credentials, "API Route", providers.APIKeyHeader("Authorization", "Bearer "))
	if err != nil {
		return nil, err
	}

	var call providers.ProviderCall
	call.Headers = map[string]string{auth.HeaderName: auth.HeaderValue}
	switch req.ActionID {
	case "api_route.create_chat_completion":
		if stream, ok := req.Input["stream"].(bool); ok && stream {
			return nil, contract.Errorf(contract.ErrInvalidInput, "stream=true is not supported by connector actions.")
		}
		call.Method = http.MethodPost
		call.URL = e.baseURL() + "/chat/completions"
		call.Body = req.Input
	case "api_route.list_models":
		call.Method = http.MethodGet
		call.URL = e.baseURL() + "/models"
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	raw, status, err := providers.DoProviderCall(ctx, e.client(), call)
	if err != nil {
		return nil, err
	}

	payload, parseErr := providers.ProviderJSONValue(raw)
	if status < 200 || status >= 300 {
		return nil, providers.ProviderStatusError(status, apiRouteErrorMessage(payload))
	}
	if parseErr != nil {
		return nil, parseErr
	}

	record, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "API Route returned a non-object response.")
	}
	if req.ActionID == "api_route.list_models" {
		if _, ok := record["data"].([]any); !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "API Route returned a malformed model list.")
		}
	}

	return record, nil
}

func apiRouteErrorMessage(payload any) string {
	record, ok := payload.(map[string]any)
	if !ok {
		return ""
	}
	if nested, ok := record["error"].(map[string]any); ok {
		if message, ok := nested["message"].(string); ok && strings.TrimSpace(message) != "" {
			return message
		}
	}
	if message, ok := record["message"].(string); ok {
		return message
	}

	return ""
}
