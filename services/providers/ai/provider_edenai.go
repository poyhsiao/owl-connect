package ai

import (
	"context"
	"net/http"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const edenAIBaseURL = "https://api.edenai.run/v3"

// EdenAIExecutor implements the Eden AI model list and chat completion actions.
type EdenAIExecutor struct {
	Client  *http.Client
	BaseURL string
}

func NewEdenAIExecutor() *EdenAIExecutor {
	return &EdenAIExecutor{}
}

func (e *EdenAIExecutor) baseURL() string {
	if e.BaseURL != "" {
		return e.BaseURL
	}

	return edenAIBaseURL
}

func (e *EdenAIExecutor) client() *http.Client {
	if e.Client != nil {
		return e.Client
	}

	return http.DefaultClient
}

func (e *EdenAIExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, err := providers.ResolveAPIKey(req.Credentials, "Eden AI", providers.APIKeyHeader("Authorization", "Bearer "))
	if err != nil {
		return nil, err
	}

	var call providers.ProviderCall
	call.Headers = map[string]string{auth.HeaderName: auth.HeaderValue}
	switch req.ActionID {
	case "edenai.list_models":
		call.Method = http.MethodGet
		call.URL = e.baseURL() + "/models"
	case "edenai.create_chat_completion":
		if stream, ok := req.Input["stream"].(bool); ok && stream {
			return nil, contract.Errorf(contract.ErrInvalidInput, "stream=true is not supported by connector actions.")
		}
		call.Method = http.MethodPost
		call.URL = e.baseURL() + "/chat/completions"
		call.Body = req.Input
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	raw, status, err := providers.DoProviderCall(ctx, e.client(), call)
	if err != nil {
		return nil, err
	}

	payload, parseErr := providers.ProviderJSONValue(raw)
	if status < 200 || status >= 300 {
		return nil, providers.ProviderStatusError(status, edenAIErrorMessage(raw, payload))
	}
	if parseErr != nil || len(strings.TrimSpace(string(raw))) == 0 {
		return nil, contract.Errorf(contract.ErrProviderRequest, "edenai returned malformed JSON.")
	}

	return payload, nil
}

func edenAIErrorMessage(raw []byte, payload any) string {
	record, ok := payload.(map[string]any)
	if !ok {
		return strings.TrimSpace(string(raw))
	}
	if nested, ok := record["error"].(map[string]any); ok {
		if text, ok := nested["message"].(string); ok && text != "" {
			return text
		}
	}
	for _, field := range []string{"message", "detail"} {
		if text, ok := record[field].(string); ok && text != "" {
			return text
		}
	}

	return ""
}
