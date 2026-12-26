package ai

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const (
	anthropicBaseURL    = "https://api.anthropic.com"
	anthropicAPIVersion = "2023-06-01"
)

type anthropicExecutor struct {
	client  *http.Client
	baseURL string
}

func NewAnthropicExecutor() *anthropicExecutor {
	return &anthropicExecutor{client: http.DefaultClient, baseURL: anthropicBaseURL}
}

func (e *anthropicExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	switch req.ActionID {
	case "anthropic.list_models", "anthropic.get_model", "anthropic.create_message", "anthropic.count_message_tokens":
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	auth, err := providers.ResolveAPIKey(req.Credentials, "Anthropic", providers.APIKeyHeader("x-api-key", ""))
	if err != nil {
		return nil, err
	}
	headers := map[string]string{
		"anthropic-version": anthropicAPIVersion,
		"x-api-key":         auth.HeaderValue,
	}

	switch req.ActionID {
	case "anthropic.list_models":
		return e.listModels(ctx, req.Input, headers, auth.HeaderValue)
	case "anthropic.get_model":
		return e.getModel(ctx, req.Input, headers, auth.HeaderValue)
	case "anthropic.create_message":
		return e.createMessage(ctx, req.Input, headers, auth.HeaderValue)
	default:
		return e.countMessageTokens(ctx, req.Input, headers, auth.HeaderValue)
	}
}

func (e *anthropicExecutor) listModels(ctx context.Context, input map[string]any, headers map[string]string, secret string) (any, error) {
	query := url.Values{}
	for _, name := range []string{"before_id", "after_id"} {
		if value := providers.ProviderOptionalString(input, name); value != "" {
			query.Set(name, value)
		}
	}
	if limit, ok, err := providers.ProviderOptionalInt(input, "limit"); err != nil {
		return nil, err
	} else if ok {
		query.Set("limit", strconv.Itoa(limit))
	}

	path := "/v1/models"
	if encoded := query.Encode(); encoded != "" {
		path += "?" + encoded
	}

	return e.request(ctx, secret, providers.ProviderCall{
		Method:  http.MethodGet,
		URL:     e.baseURL + path,
		Headers: headers,
	})
}

func (e *anthropicExecutor) getModel(ctx context.Context, input map[string]any, headers map[string]string, secret string) (any, error) {
	modelID, err := providers.ProviderInputString(input, "model_id")
	if err != nil {
		return nil, err
	}
	if modelID == "." || modelID == ".." || strings.ContainsAny(modelID, "/\\") {
		return nil, contract.Errorf(contract.ErrInvalidInput, "model_id must be a valid model identifier.")
	}

	return e.request(ctx, secret, providers.ProviderCall{
		Method:  http.MethodGet,
		URL:     e.baseURL + "/v1/models/" + url.PathEscape(modelID),
		Headers: headers,
	})
}

func (e *anthropicExecutor) createMessage(ctx context.Context, input map[string]any, headers map[string]string, secret string) (any, error) {
	if stream, ok := input["stream"].(bool); ok && stream {
		return nil, contract.Errorf(contract.ErrInvalidInput, "stream=true is not supported by connector actions.")
	}

	return e.request(ctx, secret, providers.ProviderCall{
		Method:  http.MethodPost,
		URL:     e.baseURL + "/v1/messages",
		Body:    anthropicCompact(input),
		Headers: headers,
	})
}

func (e *anthropicExecutor) countMessageTokens(ctx context.Context, input map[string]any, headers map[string]string, secret string) (any, error) {
	return e.request(ctx, secret, providers.ProviderCall{
		Method:  http.MethodPost,
		URL:     e.baseURL + "/v1/messages/count_tokens",
		Body:    anthropicCompact(input),
		Headers: headers,
	})
}

func (e *anthropicExecutor) request(ctx context.Context, secret string, call providers.ProviderCall) (any, error) {
	raw, status, err := providers.DoProviderCall(ctx, e.client, call)
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	if status < 200 || status >= 300 {
		message := providers.ProviderRedactKey(anthropicErrorMessage(raw, status), secret)
		return nil, providers.ProviderStatusError(status, message)
	}

	payload, err := providers.ProviderJSONValue(raw)
	if err != nil {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Anthropic returned malformed JSON.")
	}

	return payload, nil
}

func anthropicCompact(input map[string]any) map[string]any {
	body := make(map[string]any, len(input))
	for name, value := range input {
		if value != nil {
			body[name] = value
		}
	}

	return body
}

func anthropicErrorMessage(raw []byte, status int) string {
	var payload any
	if err := json.Unmarshal(raw, &payload); err == nil {
		if record, ok := payload.(map[string]any); ok {
			if nested, ok := record["error"].(map[string]any); ok {
				if message, ok := nested["message"].(string); ok && message != "" {
					return message
				}
			}
		}
	}
	if text := strings.TrimSpace(string(raw)); text != "" {
		return text
	}

	return fmt.Sprintf("Anthropic request failed with %d", status)
}
