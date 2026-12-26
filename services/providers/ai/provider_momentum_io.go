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

const momentumIoAPIBaseURL = "https://api.momentum.io"

var momentumIoQueryFields = map[string][]string{
	"momentum_io.list_users":                {"pageNumber", "pageSize", "licenseAdded", "role"},
	"momentum_io.list_meetings":             {"from", "to", "pageNumber", "pageSize", "salesforceAccountId", "salesforceOpportunityId", "attendeeEmailAddresses", "sourceTypes", "includeDownloadUrl"},
	"momentum_io.list_signal_executions":    {"executionFrom", "executionTo", "pageNumber", "pageSize", "includeCustomInstructions"},
	"momentum_io.list_signal_v2_executions": {"executionFrom", "executionTo", "pageNumber", "pageSize", "includeFollowUpPrompts"},
}

type momentumIoExecutor struct {
	client  *http.Client
	baseURL string
}

func NewMomentumIoExecutor() *momentumIoExecutor {
	return &momentumIoExecutor{client: http.DefaultClient, baseURL: momentumIoAPIBaseURL}
}

func (e *momentumIoExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Momentum.io", providers.APIKeyHeader("x-api-key", ""))
	if err != nil {
		return nil, err
	}

	path, err := momentumIoPath(req.ActionID, req.Input)
	if err != nil {
		return nil, err
	}

	query := url.Values{}
	for _, key := range momentumIoQueryFields[req.ActionID] {
		if value := momentumIoQueryValue(req.Input[key]); value != "" {
			query.Set(key, value)
		}
	}
	requestURL := e.baseURL + path
	if len(query) > 0 {
		requestURL += "?" + query.Encode()
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  http.MethodGet,
		URL:     requestURL,
		Headers: map[string]string{auth.HeaderName: auth.HeaderValue},
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	payload, err := providers.ProviderJSONValue(raw)
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	if status < 200 || status >= 300 {
		return nil, providers.ProviderRedactError(providers.ProviderStatusError(status, momentumIoErrorMessage(payload)), secret)
	}

	return payload, nil
}

func momentumIoPath(action string, input map[string]any) (string, error) {
	switch action {
	case "momentum_io.list_users":
		return "/v1/users", nil
	case "momentum_io.list_signal_prompts":
		return "/v1/signals/prompts", nil
	case "momentum_io.list_signal_definitions":
		return "/v2/signals", nil
	case "momentum_io.list_meetings":
		if input["salesforceAccountId"] != nil && input["salesforceOpportunityId"] != nil {
			return "", contract.Errorf(contract.ErrInvalidInput, "salesforceAccountId cannot be used with salesforceOpportunityId.")
		}
		return "/v1/meetings", nil
	case "momentum_io.list_signal_executions":
		id, err := momentumIoRequiredInt(input["promptId"], "promptId")
		if err != nil {
			return "", err
		}
		if _, err := providers.ProviderInputString(input, "executionFrom"); err != nil {
			return "", err
		}
		return "/v1/signals/" + strconv.Itoa(id) + "/executions", nil
	case "momentum_io.list_signal_v2_executions":
		id, err := momentumIoRequiredInt(input["definitionId"], "definitionId")
		if err != nil {
			return "", err
		}
		if _, err := providers.ProviderInputString(input, "executionFrom"); err != nil {
			return "", err
		}
		return "/v2/signals/" + strconv.Itoa(id) + "/executions", nil
	default:
		return "", contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", action)
	}
}

func momentumIoRequiredInt(value any, field string) (int, error) {
	id, present, err := providers.ProviderOptionalInt(map[string]any{field: value}, field)
	if err != nil || !present {
		return 0, contract.Errorf(contract.ErrInvalidInput, "%s must be an integer.", field)
	}

	return id, nil
}

func momentumIoQueryValue(value any) string {
	switch typed := value.(type) {
	case string:
		return strings.TrimSpace(typed)
	case bool:
		if typed {
			return "true"
		}
		return "false"
	case int:
		return strconv.Itoa(typed)
	case float64:
		return strconv.FormatFloat(typed, 'f', -1, 64)
	case []any:
		parts := make([]string, 0, len(typed))
		for _, item := range typed {
			if text := momentumIoQueryValue(item); text != "" {
				parts = append(parts, text)
			}
		}
		return strings.Join(parts, ",")
	default:
		return ""
	}
}

func momentumIoErrorMessage(payload any) string {
	if object, ok := payload.(map[string]any); ok {
		for _, key := range []string{"message", "error"} {
			if text, ok := object[key].(string); ok && strings.TrimSpace(text) != "" {
				return strings.TrimSpace(text)
			}
		}
	}

	return ""
}
