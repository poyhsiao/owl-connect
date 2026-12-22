package ai

import (
	"context"
	"net/http"
	"time"

	"app/services/contract"
	"app/services/providers"
)

const (
	cheaperInferenceAPIBaseURL = "https://api.cheaperinference.com/v1"
	cheaperInferenceAPIVersion = "2023-06-01"
	// Long completions routinely exceed the shared 30 second provider timeout.
	cheaperInferenceInferenceTimeout = 5 * time.Minute
)

// cheaperInferenceExecutor implements the Cheaper Inference model listing and completions.
type cheaperInferenceExecutor struct {
	client  *http.Client
	baseURL string
}

func NewCheaperInferenceExecutor() *cheaperInferenceExecutor {
	return &cheaperInferenceExecutor{client: http.DefaultClient, baseURL: cheaperInferenceAPIBaseURL}
}

func (e *cheaperInferenceExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, err := providers.ResolveAPIKey(req.Credentials, "Cheaper Inference", providers.APIKeyHeader("Authorization", "Bearer "))
	if err != nil {
		return nil, err
	}

	call := providers.ProviderCall{Method: http.MethodGet, URL: e.baseURL + "/models"}
	switch req.ActionID {
	case "cheaperinference.list_models":
	case "cheaperinference.create_chat_completion":
		if stream, _ := req.Input["stream"].(bool); stream {
			return nil, contract.Errorf(contract.ErrInvalidInput, "stream=true is not supported by connector actions.")
		}
		call.Method = http.MethodPost
		call.URL = e.baseURL + "/chat/completions"
		call.Body = req.Input
		call.Timeout = cheaperInferenceInferenceTimeout
	case "cheaperinference.create_message":
		if stream, _ := req.Input["stream"].(bool); stream {
			return nil, contract.Errorf(contract.ErrInvalidInput, "stream=true is not supported by connector actions.")
		}
		call.Method = http.MethodPost
		call.URL = e.baseURL + "/messages"
		call.Body = req.Input
		call.Timeout = cheaperInferenceInferenceTimeout
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	call.Headers = map[string]string{auth.HeaderName: auth.HeaderValue}
	if req.ActionID == "cheaperinference.create_message" {
		call.Headers["anthropic-version"] = cheaperInferenceAPIVersion
	}

	raw, status, err := providers.DoProviderCall(ctx, e.client, call)
	if err != nil {
		return nil, err
	}
	if status < 200 || status >= 300 {
		return nil, providers.ProviderStatusError(status, cheaperInferenceErrorMessage(raw, status))
	}

	payload, err := providers.ProviderJSONValue(raw)
	if err != nil {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Cheaper Inference returned malformed JSON.")
	}

	return payload, nil
}

func cheaperInferenceErrorMessage(raw []byte, status int) string {
	if len(raw) == 0 {
		return "Cheaper Inference request failed with status " + http.StatusText(status)
	}
	value, err := providers.ProviderJSONValue(raw)
	if err != nil {
		return string(raw)
	}
	if record, ok := value.(map[string]any); ok {
		if nested, ok := record["error"].(map[string]any); ok {
			if message, ok := nested["message"].(string); ok && message != "" {
				return message
			}
		}
		if message, ok := record["message"].(string); ok && message != "" {
			return message
		}
	}

	return string(raw)
}
