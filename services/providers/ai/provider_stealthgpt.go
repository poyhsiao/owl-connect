package ai

import (
	"context"
	"net/http"

	"app/services/contract"
	"app/services/providers"
)

const stealthgptAPIBaseURL = "https://www.stealthgpt.ai"

type stealthgptExecutor struct {
	client  *http.Client
	baseURL string
}

func NewStealthgptExecutor() *stealthgptExecutor {
	return &stealthgptExecutor{client: http.DefaultClient, baseURL: stealthgptAPIBaseURL}
}

func (e *stealthgptExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "StealthGPT", providers.APIKeyHeader("api-token", ""))
	if err != nil {
		return nil, err
	}
	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	var method, path string
	var body any
	switch req.ActionID {
	case "stealthgpt.generate_text":
		text, err := providers.ProviderInputString(input, "prompt")
		if err != nil {
			return nil, err
		}
		method, path = http.MethodPost, "/api/stealthify"
		payload := providers.ProviderPickMap(input, "model", "writingMode", "tone", "qualityMode", "isMultilingual", "outputFormat")
		payload["prompt"] = text
		payload["rephrase"] = false
		body = payload
	case "stealthgpt.humanize_text":
		text, err := providers.ProviderInputString(input, "text")
		if err != nil {
			return nil, err
		}
		method, path = http.MethodPost, "/api/stealthify"
		payload := providers.ProviderPickMap(input, "model", "qualityMode", "isMultilingual", "outputFormat")
		payload["prompt"] = text
		payload["rephrase"] = true
		body = payload
	case "stealthgpt.detect_ai_text":
		text, err := providers.ProviderInputString(input, "text")
		if err != nil {
			return nil, err
		}
		method, path = http.MethodPost, "/api/stealthify/detect"
		body = map[string]any{"text": text}
	case "stealthgpt.get_balance":
		method, path = http.MethodGet, "/api/stealthify/balance"
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	headers := map[string]string{auth.HeaderName: auth.HeaderValue, "accept": "application/json"}
	if body != nil {
		headers["content-type"] = "application/json"
	}
	raw, _, err := providers.ProviderRESTCall(ctx, e.client, providers.ProviderCall{
		Method: method, URL: e.baseURL + path, Headers: headers, Body: body,
	}, "StealthGPT", secret, false)
	if err != nil {
		return nil, err
	}
	record, err := providers.ProviderJSONObjectExact(raw, "StealthGPT response")
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	return record, nil
}
