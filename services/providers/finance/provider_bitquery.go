package finance

import (
	"context"
	"net/http"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const bitqueryGraphQLEndpoint = "https://streaming.bitquery.io/graphql"

// BitqueryExecutor runs Bitquery V2 GraphQL HTTP queries.
type BitqueryExecutor struct {
	Client  *http.Client
	BaseURL string
}

func NewBitqueryExecutor() *BitqueryExecutor {
	return &BitqueryExecutor{}
}

func (e *BitqueryExecutor) baseURL() string {
	if e.BaseURL != "" {
		return e.BaseURL
	}

	return bitqueryGraphQLEndpoint
}

func (e *BitqueryExecutor) client() *http.Client {
	if e.Client != nil {
		return e.Client
	}

	return http.DefaultClient
}

func (e *BitqueryExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	if req.ActionID != "bitquery.run_query" {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	auth, err := providers.ResolveAPIKey(req.Credentials, "Bitquery", providers.APIKeyHeader("Authorization", "Bearer "))
	if err != nil {
		return nil, err
	}

	query, err := providers.ProviderInputString(req.Input, "query")
	if err != nil {
		return nil, err
	}

	body := map[string]any{"query": query}
	if variables, ok := req.Input["variables"]; ok && variables != nil {
		object, ok := variables.(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrInvalidInput, "variables must be an object.")
		}
		body["variables"] = object
	}
	if operationName, ok := req.Input["operationName"]; ok && operationName != nil {
		name, ok := operationName.(string)
		if !ok || strings.TrimSpace(name) == "" {
			return nil, contract.Errorf(contract.ErrInvalidInput, "operationName must be a non-empty string.")
		}
		body["operationName"] = name
	}

	raw, status, err := providers.DoProviderCall(ctx, e.client(), providers.ProviderCall{
		Method:  http.MethodPost,
		URL:     e.baseURL(),
		Body:    body,
		Headers: map[string]string{auth.HeaderName: auth.HeaderValue},
	})
	if err != nil {
		return nil, err
	}

	if status < 200 || status >= 300 {
		payload, _ := providers.ProviderJSONValue(raw)
		if payload == nil {
			payload = strings.TrimSpace(string(raw))
		}

		return nil, bitqueryStatusError(status, bitqueryErrorMessage(payload))
	}

	payload, err := providers.ProviderJSONValue(raw)
	if err != nil {
		return nil, err
	}

	envelope, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Bitquery returned a non-object GraphQL response.")
	}
	if _, hasData := envelope["data"]; !hasData {
		if _, hasErrors := envelope["errors"]; !hasErrors {
			if _, hasExtensions := envelope["extensions"]; !hasExtensions {
				return nil, contract.Errorf(contract.ErrProviderRequest, "Bitquery returned an invalid GraphQL response envelope.")
			}
		}
	}

	return envelope, nil
}

func bitqueryStatusError(status int, message string) error {
	if strings.TrimSpace(message) == "" {
		message = "Bitquery request failed"
	}

	return providers.ProviderStatusError(status, message)
}

func bitqueryErrorMessage(payload any) string {
	if text, ok := payload.(string); ok {
		return strings.TrimSpace(text)
	}

	record, ok := payload.(map[string]any)
	if !ok {
		return ""
	}
	if errors, ok := record["errors"].([]any); ok && len(errors) > 0 {
		if first, ok := errors[0].(map[string]any); ok {
			if message, ok := first["message"].(string); ok && strings.TrimSpace(message) != "" {
				return message
			}
		}
	}
	for _, field := range []string{"message", "error"} {
		if message, ok := record[field].(string); ok && strings.TrimSpace(message) != "" {
			return message
		}
	}

	return ""
}
