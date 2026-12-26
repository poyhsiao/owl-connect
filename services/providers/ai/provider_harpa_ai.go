package ai

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"time"

	"app/services/contract"
	"app/services/providers"
)

const (
	harpaAIAPIBaseURL       = "https://api.harpa.ai/api/v1"
	harpaAIResponseOverhead = 10 * time.Second
)

type harpaAIExecutor struct {
	client  *http.Client
	baseURL string
}

func NewHarpaAIExecutor() *harpaAIExecutor {
	return &harpaAIExecutor{client: http.DefaultClient, baseURL: harpaAIAPIBaseURL}
}

func (e *harpaAIExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "HARPA AI", providers.APIKeyHeader("Authorization", "Bearer "))
	if err != nil {
		return nil, err
	}

	body := map[string]any{}
	var timeout time.Duration
	switch req.ActionID {
	case "harpa_ai.search_web":
		query, err := providers.ProviderInputString(req.Input, "query")
		if err != nil {
			return nil, err
		}
		body["action"] = "serp"
		body["query"] = query
	case "harpa_ai.scrape_web_page":
		pageURL, err := providers.ProviderInputString(req.Input, "url")
		if err != nil {
			return nil, err
		}
		body["action"] = "scrape"
		body["url"] = pageURL
	case "harpa_ai.run_ai_command":
		body["action"] = "command"
	case "harpa_ai.run_ai_prompt":
		prompt, err := providers.ProviderInputString(req.Input, "prompt")
		if err != nil {
			return nil, err
		}
		body["action"] = "prompt"
		body["prompt"] = prompt
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	for _, key := range []string{
		"url", "query", "name", "inputs", "resultParam", "grab", "node", "timeout", "connection", "prompt",
	} {
		if value, ok := req.Input[key]; ok && value != nil {
			body[key] = value
		}
	}
	if seconds, ok, err := providers.ProviderOptionalInt(req.Input, "timeout"); err != nil {
		return nil, err
	} else if ok && seconds > 0 {
		timeout = time.Duration(seconds)*time.Second + harpaAIResponseOverhead
	}

	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: http.MethodPost, URL: strings.TrimRight(e.baseURL, "/") + "/grid",
		Body:    body,
		Headers: map[string]string{auth.HeaderName: auth.HeaderValue, "accept": "application/json"},
		Timeout: timeout,
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	payload, parseErr := providers.ProviderJSONValue(raw)
	if status < 200 || status >= 300 {
		return nil, providers.ProviderStatusError(status, providers.ProviderRedactKey(harpaAIErrorMessage(payload, status), secret))
	}
	if parseErr != nil {
		return nil, parseErr
	}

	return map[string]any{"result": payload}, nil
}

func harpaAIErrorMessage(payload any, status int) string {
	if record, ok := payload.(map[string]any); ok {
		for _, key := range []string{"message", "error"} {
			if text, ok := record[key].(string); ok && text != "" {
				return text
			}
		}
	}
	if text, ok := payload.(string); ok && strings.TrimSpace(text) != "" {
		return text
	}

	return fmt.Sprintf("HARPA AI request failed with status %d", status)
}
