package services

import (
	"context"
	"net/http"
	"net/url"
	"strings"

	"app/services/contract"
)

const context7BaseURL = "https://context7.com/api"

// Context7Executor implements the Context7 library search and documentation actions.
type Context7Executor struct {
	Client  *http.Client
	BaseURL string
}

func newContext7Executor() *Context7Executor {
	return &Context7Executor{}
}

func (e *Context7Executor) baseURL() string {
	if e.BaseURL != "" {
		return e.BaseURL
	}

	return context7BaseURL
}

func (e *Context7Executor) client() *http.Client {
	if e.Client != nil {
		return e.Client
	}

	return http.DefaultClient
}

func (e *Context7Executor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, err := resolveAPIKey(req.Credentials, "Context7", apiKeyHeader("Authorization", "Bearer "))
	if err != nil {
		return nil, err
	}

	values := url.Values{}
	var path string
	switch req.ActionID {
	case "context7.search_libraries":
		path = "/v2/libs/search"
		libraryName, err := providerInputString(req.Input, "libraryName")
		if err != nil {
			return nil, err
		}
		query, err := providerInputString(req.Input, "query")
		if err != nil {
			return nil, err
		}
		values.Set("libraryName", libraryName)
		values.Set("query", query)
	case "context7.get_documentation_context":
		path = "/v2/context"
		libraryID, err := providerInputString(req.Input, "libraryId")
		if err != nil {
			return nil, err
		}
		query, err := providerInputString(req.Input, "query")
		if err != nil {
			return nil, err
		}
		values.Set("libraryId", libraryID)
		values.Set("query", query)
		values.Set("type", "json")
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	if fast, ok := req.Input["fast"].(bool); ok {
		values.Set("fast", boolText(fast))
	}

	raw, status, err := doProviderCall(ctx, e.client(), providerCall{
		Method:  http.MethodGet,
		URL:     e.baseURL() + path + "?" + values.Encode(),
		Headers: map[string]string{auth.HeaderName: auth.HeaderValue},
	})
	if err != nil {
		return nil, err
	}

	payload, parseErr := providerJSONValue(raw)
	if status != http.StatusOK {
		return nil, context7StatusError(status, context7ErrorMessage(payload))
	}
	if parseErr != nil {
		return nil, parseErr
	}

	return payload, nil
}

func boolText(value bool) string {
	if value {
		return "true"
	}

	return "false"
}

func context7ErrorMessage(payload any) string {
	record, ok := payload.(map[string]any)
	if !ok {
		return ""
	}
	for _, field := range []string{"message", "error"} {
		if text, ok := record[field].(string); ok && strings.TrimSpace(text) != "" {
			return text
		}
	}

	return ""
}

func context7StatusError(status int, message string) error {
	if strings.TrimSpace(message) == "" {
		message = "Context7 request failed"
	}

	switch status {
	case http.StatusAccepted:
		return providerStatusError(http.StatusServiceUnavailable, message)
	case http.StatusMovedPermanently:
		return providerStatusError(http.StatusBadRequest, message)
	case http.StatusTooManyRequests:
		return providerStatusError(status, message)
	case http.StatusPaymentRequired:
		return providerStatusError(status, message)
	case http.StatusUnauthorized, http.StatusForbidden:
		return providerStatusError(status, message)
	default:
		if status >= 400 && status < 500 {
			return providerStatusError(http.StatusBadRequest, message)
		}

		return providerStatusError(status, message)
	}
}
