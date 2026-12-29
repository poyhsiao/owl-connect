package ai

import (
	"context"
	"net/http"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const (
	leonardoAIAPIBaseURL = "https://cloud.leonardo.ai/api/rest/v2"
	leonardoAIV1BaseURL  = "https://cloud.leonardo.ai/api/rest/v1"
)

type leonardoAIExecutor struct {
	client    *http.Client
	baseURL   string
	v1BaseURL string
}

func NewLeonardoAIExecutor() *leonardoAIExecutor {
	return &leonardoAIExecutor{client: http.DefaultClient, baseURL: leonardoAIAPIBaseURL, v1BaseURL: leonardoAIV1BaseURL}
}

func (e *leonardoAIExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	switch req.ActionID {
	case "leonardo_ai.list_models", "leonardo_ai.create_generation", "leonardo_ai.get_generation":
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Leonardo.Ai", providers.APIKeyHeader("authorization", "Bearer "))
	if err != nil {
		return nil, err
	}

	switch req.ActionID {
	case "leonardo_ai.list_models":
		payload, err := e.request(ctx, auth, secret, e.baseURL, http.MethodGet, "/models", nil)
		if err != nil {
			return nil, err
		}
		record, ok := payload.(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Leonardo.Ai models response must be an object.")
		}
		models, _ := record["productionApiAvailableModels"].([]any)
		if models == nil {
			models = []any{}
		}
		return map[string]any{"models": models, "raw": record}, nil
	case "leonardo_ai.create_generation":
		model, err := providers.ProviderInputString(req.Input, "model")
		if err != nil {
			return nil, err
		}
		parameters, ok := req.Input["parameters"].(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrInvalidInput, "parameters must be an object.")
		}
		body := map[string]any{"model": model, "parameters": parameters}
		if value, ok := req.Input["public"]; ok {
			body["public"] = value
		}
		payload, err := e.request(ctx, auth, secret, e.baseURL, http.MethodPost, "/generations", body)
		if err != nil {
			return nil, err
		}
		record, ok := payload.(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Leonardo.Ai generation response must be an object.")
		}
		job, _ := record["sdGenerationJob"].(map[string]any)
		generationID := providers.ProviderOptionalString(job, "generationId")
		if generationID == "" {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Leonardo.Ai response is missing generationId.")
		}
		cost, _ := record["apiCreditCost"].(float64)
		return map[string]any{"generationId": generationID, "apiCreditCost": cost, "raw": record}, nil
	case "leonardo_ai.get_generation":
		id, err := providers.ProviderInputString(req.Input, "generationId")
		if err != nil {
			return nil, err
		}
		payload, err := e.request(ctx, auth, secret, e.v1BaseURL, http.MethodGet, "/generations/"+providers.JSEncode(id), nil)
		if err != nil {
			return nil, err
		}
		record, ok := payload.(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Leonardo.Ai generation response must be an object.")
		}
		generation := record
		if nested, ok := record["generations_by_pk"].(map[string]any); ok {
			generation = nested
		} else if data, ok := record["data"].(map[string]any); ok {
			if object, ok := data["object"].(map[string]any); ok {
				generation = object
			} else {
				generation = data
			}
		}
		images := leonardoAIImages(generation)
		return map[string]any{
			"generation": generation, "status": providers.ProviderNullableString(generation["status"]),
			"images": images, "raw": record,
		}, nil
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
}

func (e *leonardoAIExecutor) request(ctx context.Context, auth providers.APIKeyAuth, secret, baseURL, method, path string, body map[string]any) (any, error) {
	target := strings.TrimRight(baseURL, "/") + path
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: method, URL: target, Headers: map[string]string{auth.HeaderName: auth.HeaderValue}, Body: body,
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	payload, parseErr := providers.ProviderJSONValue(raw)
	if parseErr != nil {
		if status < 200 || status >= 300 {
			payload = strings.TrimSpace(string(raw))
		} else {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Leonardo.Ai response was not valid JSON.")
		}
	}
	if status < 200 || status >= 300 {
		message := providers.ProviderRedactKey(leonardoAIErrorMessage(payload, status), secret)
		return nil, providers.ProviderRedactError(providers.ProviderStatusError(status, message), secret)
	}
	return payload, nil
}

func leonardoAIErrorMessage(payload any, status int) string {
	if record, ok := payload.(map[string]any); ok {
		for _, key := range []string{"error", "message", "detail"} {
			if value := providers.ProviderOptionalString(record, key); value != "" {
				return value
			}
		}
	}
	if text, ok := payload.(string); ok {
		return text
	}
	return ""
}

func leonardoAIImages(generation map[string]any) []any {
	value := generation["images"]
	if value == nil {
		value = generation["generated_images"]
	}
	items, ok := value.([]any)
	if !ok {
		return []any{}
	}
	out := make([]any, 0, len(items))
	for _, item := range items {
		record, ok := item.(map[string]any)
		if !ok {
			continue
		}
		out = append(out, map[string]any{
			"id":     providers.ProviderNullableString(record["id"]),
			"url":    providers.ProviderNullableString(record["url"]),
			"nsfw":   providers.ProviderNullableBool(record["nsfw"]),
			"public": providers.ProviderNullableBool(record["public"]),
			"raw":    record,
		})
	}
	return out
}
