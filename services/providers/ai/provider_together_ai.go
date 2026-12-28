package ai

import (
	"context"
	"net/http"

	"app/services/contract"
	"app/services/providers"
)

const togetherAIBaseURL = "https://api.together.ai/v1"

type togetherAIExecutor struct {
	client  *http.Client
	baseURL string
}

func NewTogetherAIExecutor() *togetherAIExecutor {
	return &togetherAIExecutor{client: http.DefaultClient, baseURL: togetherAIBaseURL}
}

func (e *togetherAIExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	spec := providers.RESTSpec{
		Label:   "Together AI",
		BaseURL: e.baseURL,
		Auth:    providers.APIKeyHeader("Authorization", "Bearer "),
		Headers: map[string]string{"content-type": "application/json"},
		Message: func(payload any, status int) string {
			record, ok := payload.(map[string]any)
			if ok {
				if nested, ok := record["error"].(map[string]any); ok {
					if message, ok := nested["message"].(string); ok && message != "" {
						return message
					}
				}
				if message, ok := record["message"].(string); ok && message != "" {
					return message
				}
			}
			return "Together AI request failed with HTTP " + http.StatusText(status)
		},
		StatusError: func(status int, message string) error {
			if status == http.StatusBadRequest || status == http.StatusUnprocessableEntity {
				return contract.Errorf(contract.ErrInvalidInput, "%s", message)
			}
			return providers.ProviderStatusError(status, message)
		},
		Validate: func(action string, input map[string]any) error {
			if action == "together_ai.create_chat_completion" && input["stream"] == true {
				return contract.Errorf(contract.ErrInvalidInput, "stream=true is not supported by connector actions.")
			}
			return nil
		},
		Routes: map[string]providers.RESTRoute{
			"together_ai.list_models":            {Path: "/models"},
			"together_ai.create_chat_completion": {Method: http.MethodPost, Path: "/chat/completions", ForwardInput: true},
			"together_ai.create_embedding":       {Method: http.MethodPost, Path: "/embeddings", ForwardInput: true},
		},
	}

	return providers.ExecuteREST(ctx, e.client, spec, req)
}
