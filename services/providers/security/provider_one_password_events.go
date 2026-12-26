package security

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

type onePasswordEventsExecutor struct {
	client  *http.Client
	baseURL string
}

func NewOnePasswordEventsExecutor() *onePasswordEventsExecutor {
	return &onePasswordEventsExecutor{client: http.DefaultClient}
}

var onePasswordEventsPaths = map[string]string{
	"one_password_events.list_audit_events":     "/api/v2/auditevents",
	"one_password_events.list_item_usages":      "/api/v2/itemusages",
	"one_password_events.list_sign_in_attempts": "/api/v2/signinattempts",
}

func (e *onePasswordEventsExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	path, ok := onePasswordEventsPaths[req.ActionID]
	if !ok {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	var credential struct {
		APIKey  string `json:"apiKey"`
		BaseURL string `json:"baseUrl"`
	}
	if err := json.Unmarshal([]byte(req.Credentials), &credential); err != nil {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The 1Password Events API Connection credential must be JSON with apiKey and baseUrl.")
	}
	credential.APIKey = strings.TrimSpace(credential.APIKey)
	if credential.APIKey == "" {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The 1Password Events API Connection needs an apiKey.")
	}
	baseURL := e.baseURL
	if baseURL == "" {
		normalized, err := onePasswordNormalizeBaseURL(credential.BaseURL)
		if err != nil {
			return nil, err
		}
		baseURL = normalized
	}

	input := req.Input
	body := map[string]any{}
	cursor := providers.ProviderOptionalString(input, "cursor")
	startTime := providers.ProviderOptionalString(input, "startTime")
	endTime := providers.ProviderOptionalString(input, "endTime")
	if cursor != "" && (startTime != "" || endTime != "" || input["limit"] != nil) {
		return nil, contract.Errorf(contract.ErrInvalidInput, "cursor cannot be combined with startTime, endTime, or limit.")
	}
	if cursor != "" {
		body["cursor"] = cursor
	}
	if startTime != "" {
		body["start_time"] = startTime
	}
	if endTime != "" {
		body["end_time"] = endTime
	}
	if limit, ok, err := providers.ProviderOptionalInt(input, "limit"); err != nil || ok && (limit < 1 || limit > 1000) {
		return nil, contract.Errorf(contract.ErrInvalidInput, "limit must be between 1 and 1000.")
	} else if ok {
		body["limit"] = limit
	}

	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  http.MethodPost,
		URL:     strings.TrimRight(baseURL, "/") + path,
		Body:    body,
		Headers: map[string]string{"authorization": "Bearer " + credential.APIKey},
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, credential.APIKey)
	}
	object, err := providers.ProviderJSONObject(raw, "1Password Events")
	if err != nil {
		return nil, providers.ProviderRedactError(err, credential.APIKey)
	}
	if status < http.StatusOK || status >= http.StatusMultipleChoices {
		message := onePasswordErrorMessage(object)
		if message == "" {
			message = "1Password Events request failed."
		}
		return nil, providers.ProviderRedactError(providers.ProviderStatusError(status, message), credential.APIKey)
	}
	items, _ := object["items"].([]any)
	if items == nil {
		items = []any{}
	}
	return map[string]any{
		"cursor":  providers.ProviderOptionalString(object, "cursor"),
		"hasMore": object["has_more"] == true,
		"events":  items,
		"raw":     object,
	}, nil
}
