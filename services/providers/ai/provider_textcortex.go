package ai

import (
	"context"
	"net/http"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const textcortexBaseURL = "https://api.textcortex.com/v1"

type textcortexExecutor struct {
	client  *http.Client
	baseURL string
}

func NewTextcortexExecutor() *textcortexExecutor {
	return &textcortexExecutor{client: http.DefaultClient, baseURL: textcortexBaseURL}
}

func (e *textcortexExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	spec := providers.RESTSpec{
		Label:   "TextCortex",
		BaseURL: e.baseURL,
		Auth:    providers.APIKeyHeader("Authorization", "Bearer "),
		Headers: map[string]string{"accept": "application/json", "content-type": "application/json"},
		Message: func(payload any, _ int) string { return providers.ProviderRESTPayloadMessage(payload) },
		Validate: func(action string, input map[string]any) error {
			switch action {
			case "textcortex.retrieve_model":
				_, err := providers.ProviderInputString(input, "modelId")
				return err
			case "textcortex.create_chat_completion":
				if _, err := providers.ProviderInputString(input, "model"); err != nil {
					return err
				}
				if input["messages"] == nil {
					return contract.Errorf(contract.ErrInvalidInput, "messages is required.")
				}
				if stream, ok, err := providers.OptionalBool(input, "stream"); err != nil {
					return err
				} else if ok && stream {
					return contract.Errorf(contract.ErrInvalidInput, "stream=true is not supported by connector actions.")
				}
			}
			return nil
		},
		Prepare: func(action string, input map[string]any) (map[string]any, error) {
			if action != "textcortex.create_chat_completion" {
				return input, nil
			}
			body := map[string]any{}
			if extra, ok := input["extra"].(map[string]any); ok {
				for key, value := range extra {
					body[key] = value
				}
			}
			mapping := map[string]string{
				"model": "model", "messages": "messages", "temperature": "temperature", "topP": "top_p",
				"maxTokens": "max_tokens", "maxCompletionTokens": "max_completion_tokens",
				"presencePenalty": "presence_penalty", "frequencyPenalty": "frequency_penalty",
				"stop": "stop", "n": "n", "stream": "stream", "responseFormat": "response_format",
				"tools": "tools", "toolChoice": "tool_choice", "user": "user",
			}
			for src, dst := range mapping {
				if value, ok := input[src]; ok && value != nil {
					body[dst] = value
				}
			}
			return body, nil
		},
		ResolvePath: func(_, path string, input map[string]any) (string, error) {
			if !strings.Contains(path, "__ID__") {
				return path, nil
			}
			id, err := providers.ProviderInputString(input, "modelId")
			if err != nil {
				return "", err
			}
			return strings.ReplaceAll(path, "__ID__", providers.JSEncode(id)), nil
		},
		Transform: func(action string, payload any, _ http.Header, _ map[string]any) (any, error) {
			record, ok := payload.(map[string]any)
			if !ok {
				return nil, contract.Errorf(contract.ErrProviderRequest, "TextCortex response must be an object.")
			}
			switch action {
			case "textcortex.list_models":
				items, ok := record["data"].([]any)
				if !ok {
					return nil, contract.Errorf(contract.ErrProviderRequest, "TextCortex response missing models.")
				}
				models := make([]any, 0, len(items))
				for _, item := range items {
					models = append(models, textcortexNormalizeModel(item))
				}
				object := providers.ProviderOptionalString(record, "object")
				if object == "" {
					object = "list"
				}
				return map[string]any{"object": object, "models": models}, nil
			case "textcortex.retrieve_model":
				return map[string]any{"model": textcortexNormalizeModel(record)}, nil
			case "textcortex.create_chat_completion":
				return map[string]any{
					"id":      record["id"],
					"object":  record["object"],
					"created": record["created"],
					"model":   record["model"],
					"choices": record["choices"],
					"usage":   record["usage"],
					"raw":     record,
				}, nil
			}
			return record, nil
		},
		Routes: map[string]providers.RESTRoute{
			"textcortex.list_models":            {Path: "/models"},
			"textcortex.retrieve_model":         {Path: "/models/__ID__"},
			"textcortex.create_chat_completion": {Method: http.MethodPost, Path: "/chat/completions", ForwardInput: true},
		},
	}

	return providers.ExecuteREST(ctx, e.client, spec, req)
}

func textcortexNormalizeModel(value any) map[string]any {
	record, ok := value.(map[string]any)
	if !ok {
		return map[string]any{}
	}
	return map[string]any{
		"id":      record["id"],
		"object":  record["object"],
		"created": record["created"],
		"ownedBy": record["owned_by"],
		"raw":     record,
	}
}
