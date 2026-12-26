package ai

import (
	"context"
	"net/http"

	"app/services/contract"
	"app/services/providers"
)

const deutschlandgptBaseURL = "https://api.deutschlandgpt.de/v2"

type deutschlandgptExecutor struct {
	client  *http.Client
	baseURL string
}

func NewDeutschlandgptExecutor() *deutschlandgptExecutor {
	return &deutschlandgptExecutor{}
}

func (e *deutschlandgptExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	switch req.ActionID {
	case "deutschlandgpt.list_models", "deutschlandgpt.create_chat_completion", "deutschlandgpt.create_embeddings":
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "DeutschlandGPT", providers.APIKeyHeader("Authorization", "Bearer "))
	if err != nil {
		return nil, err
	}
	if err := e.validateInput(req.ActionID, req.Input); err != nil {
		return nil, err
	}
	headers := providers.ProviderRequestHeaders(auth, map[string]string{"content-type": "application/json"})

	switch req.ActionID {
	case "deutschlandgpt.list_models":
		return e.call(ctx, http.MethodGet, "/models", headers, nil, secret)
	case "deutschlandgpt.create_chat_completion":
		return e.call(ctx, http.MethodPost, "/chat/completions", headers, compactInput(req.Input), secret)
	default:
		return e.call(ctx, http.MethodPost, "/embeddings", headers, compactInput(req.Input), secret)
	}
}

func (e *deutschlandgptExecutor) validateInput(action string, input map[string]any) error {
	switch action {
	case "deutschlandgpt.create_chat_completion":
		if stream, ok, err := providers.ProviderOptionalBool(input, "stream"); err != nil {
			return err
		} else if ok && stream {
			return contract.Errorf(contract.ErrInvalidInput, "stream=true is not supported.")
		}
		if temperature, ok, err := providers.ProviderOptionalNumber(input, "temperature"); err != nil {
			return err
		} else if ok && (temperature < 0 || temperature > 2) {
			return contract.Errorf(contract.ErrInvalidInput, "temperature must be between 0 and 2.")
		}
		if maxTokens, ok, err := providers.ProviderOptionalInt(input, "max_completion_tokens"); err != nil {
			return err
		} else if ok && maxTokens < 1 {
			return contract.Errorf(contract.ErrInvalidInput, "max_completion_tokens must be at least 1.")
		}
		messages, ok, err := providers.ProviderOptionalList(input, "messages")
		if err != nil || !ok || len(messages) == 0 {
			return contract.Errorf(contract.ErrInvalidInput, "messages must be a non-empty array.")
		}
		for _, item := range messages {
			message, ok := item.(map[string]any)
			if !ok {
				return contract.Errorf(contract.ErrInvalidInput, "messages must contain objects.")
			}
			_, hasContent := message["content"].(string)
			role := providers.ProviderOptionalString(message, "role")
			if !hasContent && !(role == "assistant" && message["tool_calls"] != nil) {
				return contract.Errorf(contract.ErrInvalidInput, "message content is required unless an assistant requests tools.")
			}
			if role == "tool" && providers.ProviderOptionalString(message, "tool_call_id") == "" {
				return contract.Errorf(contract.ErrInvalidInput, "tool messages require tool_call_id.")
			}
		}
	case "deutschlandgpt.create_embeddings":
		value, ok := input["input"]
		if !ok {
			return contract.Errorf(contract.ErrInvalidInput, "input is required.")
		}
		switch typed := value.(type) {
		case string:
			if typed == "" {
				return contract.Errorf(contract.ErrInvalidInput, "input must be a non-empty string or array of strings.")
			}
		case []any:
			if len(typed) == 0 {
				return contract.Errorf(contract.ErrInvalidInput, "input must be a non-empty string or array of strings.")
			}
			for _, item := range typed {
				if _, ok := item.(string); !ok {
					return contract.Errorf(contract.ErrInvalidInput, "input array must contain strings.")
				}
			}
		default:
			return contract.Errorf(contract.ErrInvalidInput, "input must be a string or array of strings.")
		}
	}

	return nil
}

func (e *deutschlandgptExecutor) call(ctx context.Context, method, path string, headers map[string]string, body any, secret string) (any, error) {
	client := e.client
	if client == nil {
		client = http.DefaultClient
	}
	base := e.baseURL
	if base == "" {
		base = deutschlandgptBaseURL
	}

	return providers.ProviderCallJSON(ctx, client, providers.ProviderCall{
		Method:  method,
		URL:     base + path,
		Body:    body,
		Headers: headers,
	}, "DeutschlandGPT", secret)
}

func compactInput(input map[string]any) map[string]any {
	result := make(map[string]any, len(input))
	for key, value := range input {
		if value != nil {
			result[key] = value
		}
	}

	return result
}

func NewDeutschlandgptProxy() *providers.PinnedProxy {
	return providers.NewPinnedProxy("DeutschlandGPT", deutschlandgptBaseURL, func(apiKey string) (string, string) {
		return "Authorization", "Bearer " + apiKey
	})
}
