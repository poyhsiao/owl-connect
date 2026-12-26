package marketing

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const mixmaxAPIBaseURL = "https://api.mixmax.com"

type mixmaxExecutor struct {
	client  *http.Client
	baseURL string
}

func NewMixmaxExecutor() *mixmaxExecutor {
	return &mixmaxExecutor{client: http.DefaultClient, baseURL: mixmaxAPIBaseURL}
}

var mixmaxListQueryKeys = []string{"name", "expand", "folder", "limit", "next", "previous", "fields"}
var mixmaxRecipientQueryKeys = []string{"analyticsFrom", "limit", "offset", "sortBy", "sortDesc", "includeVariables"}
var mixmaxSearchQueryKeys = []string{"query", "sequenceId", "offset", "limit"}

func (e *mixmaxExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Mixmax", providers.APIKeyHeader("x-api-token", ""))
	if err != nil {
		return nil, err
	}

	method, path, query, body, err := mixmaxBuildRequest(req.ActionID, req.Input)
	if err != nil {
		return nil, err
	}
	requestURL := e.baseURL + path
	if len(query) > 0 {
		requestURL += "?" + query.Encode()
	}
	call := providers.ProviderCall{
		Method:  method,
		URL:     requestURL,
		Headers: map[string]string{auth.HeaderName: auth.HeaderValue},
	}
	if body != nil {
		call.Body = body
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, call)
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	payload, err := providers.ProviderJSONValue(raw)
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	if status < 200 || status >= 300 {
		return nil, providers.ProviderRedactError(providers.ProviderStatusError(status, mixmaxErrorMessage(payload)), secret)
	}

	return payload, nil
}

func mixmaxBuildRequest(action string, input map[string]any) (string, string, url.Values, map[string]any, error) {
	query := url.Values{}
	switch action {
	case "mixmax.list_sequences":
		if input["next"] != nil && input["previous"] != nil {
			return "", "", nil, nil, contract.Errorf(contract.ErrInvalidInput, "Use either next or previous, not both.")
		}
		for _, key := range mixmaxListQueryKeys {
			if value := mixmaxQueryValue(input[key]); value != "" {
				query.Set(key, value)
			}
		}
		return http.MethodGet, "/v1/sequences", query, nil, nil
	case "mixmax.list_sequence_recipients":
		sequenceID, err := providers.ProviderInputString(input, "sequenceId")
		if err != nil {
			return "", "", nil, nil, err
		}
		offset, _, err := providers.ProviderOptionalInt(input, "offset")
		if err != nil {
			return "", "", nil, nil, err
		}
		limit, present, err := providers.ProviderOptionalInt(input, "limit")
		if err != nil {
			return "", "", nil, nil, err
		}
		if !present {
			limit = 50
		}
		if offset+limit > 10000 {
			return "", "", nil, nil, contract.Errorf(contract.ErrInvalidInput, "offset plus limit cannot exceed 10000.")
		}
		query.Set("limit", strconv.Itoa(limit))
		for _, key := range mixmaxRecipientQueryKeys {
			if value := mixmaxQueryValue(input[key]); value != "" {
				query.Set(key, value)
			}
		}
		query.Set("limit", strconv.Itoa(limit))
		if offset > 0 {
			query.Set("offset", strconv.Itoa(offset))
		}
		return http.MethodGet, "/v1/sequences/" + providers.JSEncode(sequenceID) + "/recipients", query, nil, nil
	case "mixmax.add_sequence_recipients":
		sequenceID, err := providers.ProviderInputString(input, "sequenceId")
		if err != nil {
			return "", "", nil, nil, err
		}
		recipients, ok := input["recipients"].([]any)
		if !ok || len(recipients) == 0 {
			return "", "", nil, nil, contract.Errorf(contract.ErrInvalidInput, "recipients must be a non-empty array.")
		}
		for _, value := range recipients {
			recipient, ok := value.(map[string]any)
			if !ok {
				return "", "", nil, nil, contract.Errorf(contract.ErrInvalidInput, "Each recipient must be an object.")
			}
			if variables, ok := recipient["variables"].(map[string]any); ok {
				email, _ := recipient["email"].(string)
				if variables["email"] != email && variables["Email"] != email {
					return "", "", nil, nil, contract.Errorf(contract.ErrInvalidInput, "Recipient variables must include email or Email matching the recipient email.")
				}
			}
		}
		body := map[string]any{"recipients": recipients}
		for _, key := range []string{"scheduledAt", "enrich", "allowMissingVariables"} {
			if value := input[key]; value != nil {
				body[key] = value
			}
		}
		return http.MethodPost, "/v1/sequences/" + providers.JSEncode(sequenceID) + "/recipients", nil, body, nil
	case "mixmax.search_sequence_recipients":
		if input["query"] == nil && input["recipients"] == nil {
			return "", "", nil, nil, contract.Errorf(contract.ErrInvalidInput, "query or recipients is required.")
		}
		for _, key := range mixmaxSearchQueryKeys {
			if value := mixmaxQueryValue(input[key]); value != "" {
				query.Set(key, value)
			}
		}
		if list, ok := input["recipients"].([]any); ok {
			for _, item := range list {
				if value := mixmaxQueryValue(item); value != "" {
					query.Add("recipients", value)
				}
			}
		}
		return http.MethodGet, "/v1/sequences/search", query, nil, nil
	default:
		return "", "", nil, nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", action)
	}
}

func mixmaxQueryValue(value any) string {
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
	default:
		return ""
	}
}

func mixmaxErrorMessage(payload any) string {
	if object, ok := payload.(map[string]any); ok {
		if text, ok := object["message"].(string); ok && strings.TrimSpace(text) != "" {
			return strings.TrimSpace(text)
		}
		if nested, ok := object["error"].(map[string]any); ok {
			if text, ok := nested["message"].(string); ok && strings.TrimSpace(text) != "" {
				return strings.TrimSpace(text)
			}
		}
		if text, ok := object["error"].(string); ok && strings.TrimSpace(text) != "" {
			return strings.TrimSpace(text)
		}
	}

	return ""
}
