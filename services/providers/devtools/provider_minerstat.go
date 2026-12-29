package devtools

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const minerstatAPIBaseURL = "https://api.minerstat.com/v2"

type minerstatExecutor struct {
	client  *http.Client
	baseURL string
}

func NewMinerstatExecutor() *minerstatExecutor {
	return &minerstatExecutor{client: http.DefaultClient, baseURL: minerstatAPIBaseURL}
}

func (e *minerstatExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	var path, outputField string
	var queryFields []string
	switch req.ActionID {
	case "minerstat.list_coins":
		path, outputField, queryFields = "/coins", "coins", []string{"list", "algo"}
	case "minerstat.list_hardware":
		path, outputField, queryFields = "/hardware", "hardware", []string{"type", "brand"}
	case "minerstat.list_pools":
		path, outputField, queryFields = "/pools", "pools", []string{"coin", "type"}
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Minerstat", providers.APIKeyHeader("X-API-Key", ""))
	if err != nil {
		return nil, err
	}
	query := url.Values{}
	for _, field := range queryFields {
		if text := strings.TrimSpace(providers.ProviderOptionalString(req.Input, field)); text != "" {
			query.Set(field, text)
		}
	}
	target := strings.TrimRight(e.baseURL, "/") + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  http.MethodGet,
		URL:     target,
		Headers: map[string]string{auth.HeaderName: auth.HeaderValue},
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	payload, err := providers.ProviderJSONValue(raw)
	if err != nil {
		return nil, providers.ProviderRedactError(minerstatStatusError(status, err.Error()), secret)
	}
	if status < 200 || status >= 300 {
		return nil, providers.ProviderRedactError(
			minerstatStatusError(status, minerstatErrorMessage(payload, status)), secret)
	}
	items, ok := payload.([]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Minerstat returned an invalid JSON array.")
	}
	return map[string]any{outputField: items}, nil
}

func minerstatStatusError(status int, message string) error {
	if status == http.StatusPaymentRequired {
		return providers.ProviderStatusError(http.StatusTooManyRequests, message)
	}

	return providers.ProviderStatusError(status, message)
}

func minerstatErrorMessage(payload any, status int) string {
	if text, ok := payload.(string); ok {
		trimmed := strings.TrimSpace(text)
		if trimmed != "" && !strings.HasPrefix(trimmed, "<") {
			if len(trimmed) > 300 {
				trimmed = trimmed[:300]
			}
			return trimmed
		}
	}
	object, ok := payload.(map[string]any)
	if ok {
		for _, key := range []string{"message", "error", "detail"} {
			if text, ok := object[key].(string); ok && strings.TrimSpace(text) != "" {
				return text
			}
		}
		if nested, ok := object["error"].(map[string]any); ok {
			if text, ok := nested["message"].(string); ok && strings.TrimSpace(text) != "" {
				return text
			}
		}
	}
	return "Minerstat request failed with status " + strconv.Itoa(status)
}
