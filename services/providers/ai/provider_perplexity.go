package ai

import (
	"context"
	"net/http"
	"strconv"

	"app/services/contract"
	"app/services/providers"
)

const perplexityBaseURL = "https://api.perplexity.ai"

type perplexityExecutor struct {
	client  *http.Client
	baseURL string
}

func NewPerplexityExecutor() *perplexityExecutor {
	return &perplexityExecutor{client: http.DefaultClient, baseURL: perplexityBaseURL}
}

var perplexityPaths = map[string]string{
	"perplexity.list_models":            "/v1/models",
	"perplexity.search":                 "/search",
	"perplexity.create_chat_completion": "/v1/sonar",
	"perplexity.create_embeddings":      "/v1/embeddings",
}

func (e *perplexityExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	path, ok := perplexityPaths[req.ActionID]
	if !ok {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Perplexity", providers.APIKeyHeader("Authorization", "Bearer "))
	if err != nil {
		return nil, err
	}
	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	switch req.ActionID {
	case "perplexity.create_chat_completion":
		if _, err := providers.ProviderInputString(input, "model"); err != nil {
			return nil, err
		}
		if _, ok := input["messages"].([]any); !ok {
			return nil, contract.Errorf(contract.ErrInvalidInput, "messages must be an array.")
		}
		if stream, ok, err := providers.ProviderOptionalBool(input, "stream"); err != nil {
			return nil, err
		} else if ok && stream {
			return nil, contract.Errorf(contract.ErrInvalidInput, "stream=true is not supported by connector actions.")
		}
	case "perplexity.create_embeddings":
		if _, err := providers.ProviderInputString(input, "model"); err != nil {
			return nil, err
		}
		if _, ok := input["input"]; !ok || input["input"] == nil {
			return nil, contract.Errorf(contract.ErrInvalidInput, "input is required.")
		}
		if dimensions, ok, err := providers.ProviderOptionalInt(input, "dimensions"); err != nil {
			return nil, err
		} else if ok {
			model, _ := input["model"].(string)
			maxDimensions := 2560
			if model == "pplx-embed-v1-0.6b" {
				maxDimensions = 1024
			}
			if dimensions < 128 || dimensions > maxDimensions {
				return nil, contract.Errorf(contract.ErrInvalidInput, "%s dimensions must be between 128 and %d.", model, maxDimensions)
			}
		}
	case "perplexity.search":
		if _, err := providers.ProviderInputString(input, "query"); err != nil {
			return nil, err
		}
	}
	method := http.MethodPost
	var body any
	if req.ActionID == "perplexity.list_models" {
		method = http.MethodGet
	} else {
		fields := map[string]any{}
		for key, value := range input {
			if value != nil {
				fields[key] = value
			}
		}
		body = fields
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  method,
		URL:     e.baseURL + path,
		Body:    body,
		Headers: map[string]string{"Authorization": auth.HeaderValue},
	})
	if err != nil {
		return nil, providers.ProviderRedactAll(err, secret)
	}
	payload, _ := providers.ProviderJSONValue(raw)
	if status < 200 || status >= 300 {
		message := providers.ProviderRedactKey(perplexityErrorMessage(payload, status), secret)
		if status == http.StatusBadRequest || status == http.StatusUnprocessableEntity || status == http.StatusUnauthorized || status == http.StatusForbidden {
			return nil, contract.Errorf(contract.ErrInvalidInput, "%s", message)
		}
		return nil, providers.ProviderStatusError(status, message)
	}
	if payload == nil {
		return map[string]any{}, nil
	}
	return payload, nil
}

func perplexityErrorMessage(payload any, status int) string {
	if message := providers.ProviderErrorMessage(payload); message != "" {
		return message
	}
	return "perplexity request failed with HTTP " + strconv.Itoa(status) + "."
}
