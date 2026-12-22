package productivity

import (
	"context"
	"net/http"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

// ashbyBaseURL is the Ashby API root.
const ashbyBaseURL = "https://api.ashbyhq.com"

// AshbyExecutor implements the Ashby read actions.
type AshbyExecutor struct {
	Client  *http.Client
	BaseURL string
}

func NewAshbyExecutor() *AshbyExecutor {
	return &AshbyExecutor{Client: http.DefaultClient, BaseURL: ashbyBaseURL}
}

func (e *AshbyExecutor) baseURL() string {
	if strings.TrimSpace(e.BaseURL) == "" {
		return ashbyBaseURL
	}

	return strings.TrimRight(e.BaseURL, "/")
}

func (e *AshbyExecutor) client() *http.Client {
	if e.Client == nil {
		return http.DefaultClient
	}

	return e.Client
}

func (e *AshbyExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	endpoints := map[string]string{
		"ashby.api_key_info":      "apiKey.info",
		"ashby.list_jobs":         "job.list",
		"ashby.list_candidates":   "candidate.list",
		"ashby.search_candidates": "candidate.search",
	}
	endpoint, ok := endpoints[req.ActionID]
	if !ok {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	auth, err := providers.ResolveAPIKey(req.Credentials, "Ashby", providers.APIKeyBasic(":"))
	if err != nil {
		return nil, err
	}

	body, err := ashbyRequestBody(req.ActionID, req.Input)
	if err != nil {
		return nil, err
	}

	raw, status, err := providers.DoProviderCall(ctx, e.client(), providers.ProviderCall{
		Method: http.MethodPost,
		URL:    e.baseURL() + "/" + endpoint,
		Body:   body,
		Headers: map[string]string{
			auth.HeaderName: auth.HeaderValue,
			"accept":        "application/json; version=1",
		},
	})
	if err != nil {
		return nil, err
	}
	payload, err := providers.ProviderJSONObject(raw, "Ashby")
	if err != nil {
		return nil, err
	}
	if status < 200 || status >= 300 {
		return nil, providers.ProviderStatusError(status, ashbyErrorMessage(payload))
	}
	if success, ok := payload["success"].(bool); ok && !success {
		return nil, providers.ProviderStatusError(http.StatusBadRequest, ashbyErrorMessage(payload))
	}

	switch req.ActionID {
	case "ashby.api_key_info":
		info, err := ashbyAPIKeyInfo(payload["results"])
		if err != nil {
			return nil, err
		}
		return map[string]any{"apiKey": info}, nil
	case "ashby.list_jobs":
		return ashbyPageResult(payload, "jobs")
	case "ashby.list_candidates":
		return ashbyPageResult(payload, "candidates")
	default:
		candidates, err := ashbyRecordList(payload["results"])
		if err != nil {
			return nil, err
		}
		return map[string]any{"candidates": candidates}, nil
	}
}

func ashbyRequestBody(actionID string, input map[string]any) (map[string]any, error) {
	if actionID == "ashby.api_key_info" {
		return map[string]any{}, nil
	}

	keys := []string{"createdAfter", "cursor", "syncToken", "limit"}
	if actionID == "ashby.list_jobs" {
		keys = append(keys, "status", "openedAfter", "openedBefore", "closedAfter", "closedBefore", "includeUnpublishedJobPostingsIds", "expand")
	}
	if actionID == "ashby.search_candidates" {
		keys = []string{"email", "name"}
	}

	if _, _, err := providers.ProviderOptionalInt(input, "limit"); err != nil {
		return nil, err
	}

	body := map[string]any{}
	for _, key := range keys {
		if value, ok := input[key]; ok && value != nil {
			body[key] = value
		}
	}
	if actionID == "ashby.search_candidates" {
		if _, ok := body["email"]; !ok {
			if _, ok := body["name"]; !ok {
				return nil, contract.Errorf(contract.ErrInvalidInput, "email or name is required.")
			}
		}
	}

	return body, nil
}

func ashbyPageResult(payload map[string]any, key string) (map[string]any, error) {
	records, err := ashbyRecordList(payload["results"])
	if err != nil {
		return nil, err
	}

	return map[string]any{
		"page": map[string]any{
			"moreDataAvailable": payload["moreDataAvailable"] == true,
			"nextCursor":        ashbyNullableString(payload["nextCursor"]),
			"syncToken":         ashbyNullableString(payload["syncToken"]),
		},
		key: records,
	}, nil
}

func ashbyAPIKeyInfo(value any) (map[string]any, error) {
	raw, ok := value.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Ashby returned invalid API key information.")
	}

	scopes := make([]string, 0)
	if list, ok := raw["scopes"].([]any); ok {
		for _, item := range list {
			if scope, ok := item.(string); ok {
				scopes = append(scopes, scope)
			}
		}
	}

	return map[string]any{
		"title":     ashbyNullableString(raw["title"]),
		"createdAt": ashbyNullableString(raw["createdAt"]),
		"scopes":    scopes,
		"raw":       raw,
	}, nil
}

func ashbyRecordList(value any) ([]any, error) {
	list, ok := value.([]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Ashby returned an invalid result list.")
	}
	records := make([]any, 0, len(list))
	for _, item := range list {
		record, ok := item.(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Ashby returned an invalid result item.")
		}
		records = append(records, record)
	}

	return records, nil
}

func ashbyNullableString(value any) any {
	if text, ok := value.(string); ok {
		return text
	}

	return nil
}

func ashbyErrorMessage(payload map[string]any) string {
	if message, ok := payload["message"].(string); ok && strings.TrimSpace(message) != "" {
		return message
	}
	switch errorValue := payload["error"].(type) {
	case string:
		return errorValue
	case map[string]any:
		if message, ok := errorValue["message"].(string); ok {
			return message
		}
		if code, ok := errorValue["code"].(string); ok {
			return code
		}
	}

	return ""
}
