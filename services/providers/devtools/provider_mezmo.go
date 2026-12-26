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

const mezmoAPIBaseURL = "https://api.mezmo.com"

type mezmoExecutor struct {
	client  *http.Client
	baseURL string
}

func NewMezmoExecutor() *mezmoExecutor {
	return &mezmoExecutor{client: http.DefaultClient, baseURL: mezmoAPIBaseURL}
}

func (e *mezmoExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	switch req.ActionID {
	case "mezmo.get_ingestion_status", "mezmo.get_usage_summary",
		"mezmo.list_app_usages", "mezmo.list_host_usages", "mezmo.list_tag_usages":
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Mezmo", providers.APIKeyHeader("Authorization", "Token "))
	if err != nil {
		return nil, err
	}

	var path string
	query := url.Values{}
	switch req.ActionID {
	case "mezmo.get_ingestion_status":
		path = "/v1/config/ingestion/status"
	case "mezmo.get_usage_summary":
		path = "/v2/usage"
		if err := mezmoAddDateRange(query, req.Input); err != nil {
			return nil, err
		}
	default:
		switch req.ActionID {
		case "mezmo.list_app_usages":
			path = "/v1/usage/apps"
		case "mezmo.list_host_usages":
			path = "/v1/usage/hosts"
		default:
			path = "/v1/usage/tags"
		}
		if err := mezmoAddDateRange(query, req.Input); err != nil {
			return nil, err
		}
		if limit, ok, err := providers.ProviderOptionalInt(req.Input, "limit"); err != nil {
			return nil, err
		} else if ok {
			query.Set("limit", strconv.Itoa(limit))
		}
	}

	target := strings.TrimRight(e.baseURL, "/") + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  http.MethodGet,
		URL:     target,
		Headers: map[string]string{"Authorization": auth.HeaderValue},
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	payload, err := providers.ProviderJSONValue(raw)
	if err != nil {
		return nil, providers.ProviderRedactError(providers.ProviderStatusError(status, err.Error()), secret)
	}
	if status < 200 || status >= 300 {
		return nil, providers.ProviderRedactError(
			providers.ProviderStatusError(status, mezmoErrorMessage(payload, status)), secret)
	}

	switch req.ActionID {
	case "mezmo.get_ingestion_status":
		object, ok := payload.(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Mezmo returned an invalid ingestion status.")
		}
		ingesting, ok := object["isIngesting"].(bool)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Mezmo returned an invalid ingestion status.")
		}
		return map[string]any{"isIngesting": ingesting}, nil
	case "mezmo.get_usage_summary":
		object, ok := payload.(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Mezmo returned an invalid usage summary.")
		}
		if data, ok := object["data"].(map[string]any); ok {
			object = data
		}
		return map[string]any{"usage": object}, nil
	default:
		entries, ok := mezmoUsageEntries(payload)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Mezmo returned an invalid usage list.")
		}
		return map[string]any{"usages": entries}, nil
	}
}

func mezmoAddDateRange(query url.Values, input map[string]any) error {
	for _, field := range []string{"from", "to"} {
		value, err := providers.ProviderInputString(input, field)
		if err != nil {
			return err
		}
		query.Set(field, value)
	}
	return nil
}

func mezmoUsageEntries(payload any) ([]any, bool) {
	if array, ok := payload.([]any); ok {
		return mezmoCheckUsageEntries(array)
	}
	object, ok := payload.(map[string]any)
	if !ok {
		return nil, false
	}
	for _, key := range []string{"data", "usages", "items", "results", "apps", "hosts", "tags"} {
		if array, ok := object[key].([]any); ok {
			return mezmoCheckUsageEntries(array)
		}
	}
	return nil, false
}

func mezmoCheckUsageEntries(array []any) ([]any, bool) {
	for _, item := range array {
		if _, ok := item.(map[string]any); !ok {
			return nil, false
		}
	}
	return array, true
}

func mezmoErrorMessage(payload any, status int) string {
	object, ok := payload.(map[string]any)
	if ok {
		for _, key := range []string{"message", "error", "errorMessage"} {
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
	if text, ok := payload.(string); ok && strings.TrimSpace(text) != "" {
		return strings.TrimSpace(text)
	}
	return "Mezmo request failed with status " + strconv.Itoa(status)
}
