package ai

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const openrouterAPIBaseURL = "https://openrouter.ai/api/v1"

type openrouterExecutor struct {
	client  *http.Client
	baseURL string
}

func NewOpenrouterExecutor() *openrouterExecutor {
	return &openrouterExecutor{client: http.DefaultClient, baseURL: openrouterAPIBaseURL}
}

func (e *openrouterExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "OpenRouter", providers.APIKeyHeader("Authorization", "Bearer "))
	if err != nil {
		return nil, err
	}

	method := http.MethodGet
	var path string
	query := url.Values{}
	var body any
	headers := map[string]string{"Authorization": auth.HeaderValue}
	switch req.ActionID {
	case "openrouter.create_chat_completion":
		if req.Input["stream"] == true {
			return nil, contract.Errorf(contract.ErrInvalidInput, "stream=true is not supported by connector actions.")
		}
		method, path = http.MethodPost, "/chat/completions"
		body = openrouterChatBody(req.Input)
	case "openrouter.create_coinbase_charge":
		method, path = http.MethodPost, "/credits/coinbase"
		body = openrouterCompactBody(req.Input)
	case "openrouter.create_message":
		if req.Input["stream"] == true {
			return nil, contract.Errorf(contract.ErrInvalidInput, "stream=true is not supported by connector actions.")
		}
		method, path = http.MethodPost, "/messages"
		body = openrouterCompactBody(req.Input)
	case "openrouter.get_credits":
		path = "/credits"
	case "openrouter.get_current_key":
		path = "/key"
	case "openrouter.get_generation":
		id, err := providers.ProviderInputString(req.Input, "id")
		if err != nil {
			return nil, err
		}
		path = "/generation"
		query.Set("id", id)
	case "openrouter.get_models_count":
		path = "/models/count"
		if value := providers.ProviderOptionalString(req.Input, "outputModalities"); value != "" {
			query.Set("output_modalities", value)
		}
	case "openrouter.list_available_models":
		path = "/models"
		if value := providers.ProviderOptionalString(req.Input, "category"); value != "" {
			query.Set("category", value)
		}
		if value := providers.ProviderOptionalString(req.Input, "supportedParameters"); value != "" {
			query.Set("supported_parameters", value)
		}
		if value := providers.ProviderOptionalString(req.Input, "outputModalities"); value != "" {
			query.Set("output_modalities", value)
		}
		for _, key := range []string{"useRss", "useRssChatLinks"} {
			if value, ok, err := providers.OptionalBool(req.Input, key); err != nil {
				return nil, err
			} else if ok {
				target := "use_rss"
				if key == "useRssChatLinks" {
					target = "use_rss_chat_links"
				}
				query.Set(target, strconv.FormatBool(value))
			}
		}
	case "openrouter.list_embedding_models":
		path = "/embeddings/models"
	case "openrouter.list_model_endpoints":
		author, err := providers.ProviderInputString(req.Input, "author")
		if err != nil {
			return nil, err
		}
		slug, err := providers.ProviderInputString(req.Input, "slug")
		if err != nil {
			return nil, err
		}
		path = "/models/" + providers.JSEncode(author) + "/" + providers.JSEncode(slug) + "/endpoints"
	case "openrouter.list_providers":
		path = "/providers"
	case "openrouter.list_user_models":
		path = "/models/user"
	case "openrouter.list_zdr_endpoints":
		path = "/endpoints/zdr"
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	if referer := providers.ProviderOptionalString(req.Input, "httpReferer"); referer != "" {
		headers["HTTP-Referer"] = referer
	}
	if title := providers.ProviderOptionalString(req.Input, "xTitle"); title != "" {
		headers["X-Title"] = title
	}
	if body != nil {
		headers["content-type"] = "application/json"
	}
	target := strings.TrimRight(e.baseURL, "/") + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	responseHeaders := http.Header{}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:         method,
		URL:            target,
		Body:           body,
		Headers:        headers,
		ResponseHeader: &responseHeaders,
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	payload, decodeErr := providers.ProviderJSONValue(raw)
	if status < 200 || status >= 300 {
		message := openrouterErrorMessage(payload)
		if message == "" {
			message = strings.TrimSpace(string(raw))
		}
		if message == "" {
			message = http.StatusText(status)
		}
		return nil, providers.ProviderRedactError(providers.ProviderStatusError(status, message), secret)
	}
	if req.ActionID == "openrouter.list_available_models" {
		contentType := strings.ToLower(responseHeaders.Get("content-type"))
		if strings.Contains(contentType, "xml") || strings.Contains(contentType, "rss") || strings.HasPrefix(contentType, "text/") {
			return map[string]any{"rss": string(raw)}, nil
		}
	}
	if decodeErr != nil {
		return nil, providers.ProviderRedactError(decodeErr, secret)
	}

	return payload, nil
}

func openrouterCompactBody(input map[string]any) map[string]any {
	body := make(map[string]any, len(input))
	for key, value := range input {
		if key == "httpReferer" || key == "xTitle" || value == nil {
			continue
		}
		body[key] = value
	}

	return body
}

func openrouterChatBody(input map[string]any) map[string]any {
	body := openrouterCompactBody(input)
	if _, ok := body["tools"]; !ok {
		if functions, ok := input["functions"].([]any); ok {
			tools := make([]any, 0, len(functions))
			for _, fn := range functions {
				tools = append(tools, map[string]any{"type": "function", "function": fn})
			}
			body["tools"] = tools
		}
	}
	if _, ok := body["tool_choice"]; !ok {
		switch choice := input["function_call"].(type) {
		case string:
			if choice == "none" || choice == "auto" {
				body["tool_choice"] = choice
			}
		case map[string]any:
			if name, ok := choice["name"].(string); ok && name != "" {
				body["tool_choice"] = map[string]any{"type": "function", "function": map[string]any{"name": name}}
			}
		}
	}
	delete(body, "functions")
	delete(body, "function_call")

	return body
}

func openrouterErrorMessage(payload any) string {
	record, ok := payload.(map[string]any)
	if !ok {
		return ""
	}
	if nested, ok := record["error"].(map[string]any); ok {
		if message, ok := nested["message"].(string); ok && strings.TrimSpace(message) != "" {
			return strings.TrimSpace(message)
		}
	}
	if message, ok := record["message"].(string); ok && strings.TrimSpace(message) != "" {
		return strings.TrimSpace(message)
	}

	return ""
}
