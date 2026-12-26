package devtools

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const linkupAPIBaseURL = "https://api.linkup.so"

type linkupExecutor struct {
	client  *http.Client
	baseURL string
}

func NewLinkupExecutor() *linkupExecutor {
	return &linkupExecutor{client: http.DefaultClient, baseURL: linkupAPIBaseURL}
}

func (e *linkupExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	switch req.ActionID {
	case "linkup.get_credits_balance", "linkup.search_results", "linkup.search_answer",
		"linkup.search_structured_data", "linkup.fetch_webpage":
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Linkup", providers.APIKeyHeader("authorization", "Bearer "))
	if err != nil {
		return nil, err
	}

	method := http.MethodGet
	path := "/v1/credits/balance"
	var body map[string]any
	switch req.ActionID {
	case "linkup.get_credits_balance":
	case "linkup.fetch_webpage":
		url, err := providers.ProviderInputString(req.Input, "url")
		if err != nil {
			return nil, err
		}
		method, path = http.MethodPost, "/v1/fetch"
		body = map[string]any{"url": url}
		for _, field := range []string{"renderJs", "includeRawHtml", "extractImages"} {
			if value, ok := req.Input[field]; ok {
				body[field] = value
			}
		}
	case "linkup.search_results", "linkup.search_answer", "linkup.search_structured_data":
		if err := linkupValidateDateRange(req.Input); err != nil {
			return nil, err
		}
		method, path = http.MethodPost, "/v1/search"
		body = map[string]any{}
		for key, value := range req.Input {
			if value != nil {
				body[key] = value
			}
		}
		switch req.ActionID {
		case "linkup.search_results":
			body["outputType"] = "searchResults"
		case "linkup.search_answer":
			body["outputType"] = "sourcedAnswer"
		case "linkup.search_structured_data":
			schema, err := linkupValidateSchema(req.Input["structuredOutputSchema"])
			if err != nil {
				return nil, err
			}
			body["structuredOutputSchema"] = schema
			body["outputType"] = "structured"
		}
	}

	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: method, URL: strings.TrimRight(e.baseURL, "/") + path,
		Headers: map[string]string{auth.HeaderName: auth.HeaderValue}, Body: body,
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	payload, parseErr := providers.ProviderJSONValue(raw)
	if parseErr != nil {
		if status < 200 || status >= 300 {
			payload = strings.TrimSpace(string(raw))
		} else {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Linkup response was not valid JSON.")
		}
	}
	if status < 200 || status >= 300 {
		message := providers.ProviderRedactKey(linkupErrorMessage(payload, status), secret)
		return nil, providers.ProviderRedactError(providers.ProviderStatusError(status, message), secret)
	}
	if req.ActionID == "linkup.search_structured_data" {
		if record, ok := payload.(map[string]any); ok {
			if _, has := record["data"]; !has {
				return map[string]any{"data": record}, nil
			}
		}
	}
	return payload, nil
}

func linkupValidateDateRange(input map[string]any) error {
	from := providers.ProviderOptionalString(input, "fromDate")
	to := providers.ProviderOptionalString(input, "toDate")
	if from != "" && to != "" && from > to {
		return contract.Errorf(contract.ErrInvalidInput, "fromDate must be before or equal to toDate.")
	}
	return nil
}

func linkupValidateSchema(value any) (string, error) {
	text, ok := value.(string)
	if !ok {
		return "", contract.Errorf(contract.ErrInvalidInput, "structuredOutputSchema must be a JSON object schema.")
	}
	var parsed map[string]any
	if err := json.Unmarshal([]byte(text), &parsed); err != nil || parsed == nil || parsed["type"] != "object" {
		return "", contract.Errorf(contract.ErrInvalidInput, "structuredOutputSchema must be a JSON object schema.")
	}
	return text, nil
}

func linkupErrorMessage(payload any, status int) string {
	if record, ok := payload.(map[string]any); ok {
		for _, key := range []string{"message", "error", "detail"} {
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
