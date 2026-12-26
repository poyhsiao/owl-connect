package productivity

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const clariCopilotBaseURL = "https://rest-api.copilot.clari.com"

type clariCopilotExecutor struct {
	client  *http.Client
	baseURL string
}

func NewClariCopilotExecutor() *clariCopilotExecutor {
	return &clariCopilotExecutor{client: http.DefaultClient, baseURL: clariCopilotBaseURL}
}

func (e *clariCopilotExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Clari Copilot", providers.APIKeyHeader("X-Api-Key", ""))
	if err != nil {
		return nil, err
	}
	password, err := clariCopilotAPIPassword(req.Credentials)
	if err != nil {
		return nil, err
	}

	query := url.Values{}
	switch req.ActionID {
	case "clari_copilot.list_users":
	case "clari_copilot.list_topics":
		clariCopilotScalars(query, req.Input, "filterModifiedLt", "filterModifiedGt")
	case "clari_copilot.list_calls":
		clariCopilotScalars(query, req.Input,
			"skip", "limit", "filterTimeGt", "filterTimeLt", "filterModifiedGt", "filterModifiedLt",
			"filterDurationGt", "filterDurationLt", "sortTime", "sortProcessed",
			"includePrivate", "includeAudio", "includeVideo", "includePagination")
		for _, key := range []string{"filterUser", "filterAttendees", "filterTopics", "filterStatus", "filterType", "filterSourceId"} {
			clariCopilotArray(query, key, req.Input[key])
		}
	case "clari_copilot.get_call_details":
		id, err := providers.ProviderInputString(req.Input, "id")
		if err != nil {
			return nil, err
		}
		query.Set("id", id)
		clariCopilotScalars(query, req.Input, "includeAudio", "includeVideo")
	case "clari_copilot.list_scorecards":
		clariCopilotScalars(query, req.Input, "skip", "limit", "filterTimeGt", "filterTimeLt", "filterRepId", "filterScorerId")
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	path := map[string]string{
		"clari_copilot.list_users":       "/users",
		"clari_copilot.list_topics":      "/v2/topics",
		"clari_copilot.list_calls":       "/calls",
		"clari_copilot.get_call_details": "/call-details",
		"clari_copilot.list_scorecards":  "/scorecard",
	}[req.ActionID]
	target := strings.TrimRight(e.baseURL, "/") + path
	if encoded := query.Encode(); encoded != "" {
		target += "?" + encoded
	}

	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: http.MethodGet,
		URL:    target,
		Headers: map[string]string{
			"accept":         "application/json",
			"x-api-key":      auth.HeaderValue,
			"x-api-password": password,
		},
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}

	payload, decodeErr := providers.ProviderJSONValue(raw)
	if status < 200 || status >= 300 {
		if decodeErr != nil {
			payload = strings.TrimSpace(string(raw))
		}
		message := clariCopilotErrorMessage(payload)
		if message == "" {
			message = http.StatusText(status)
		}
		if message == "" {
			message = "Clari Copilot request failed with status " + strconv.Itoa(status)
		}
		return nil, providers.ProviderStatusError(status, providers.ProviderRedactKey(message, secret))
	}
	if decodeErr != nil {
		return nil, providers.ProviderRedactError(decodeErr, secret)
	}
	if err := clariCopilotValidateResponse(req.ActionID, payload); err != nil {
		return nil, err
	}

	return payload, nil
}

type clariCopilotResponseField struct {
	name    string
	isArray bool
}

var clariCopilotResponseFields = map[string]clariCopilotResponseField{
	"clari_copilot.list_users":       {name: "users", isArray: true},
	"clari_copilot.list_topics":      {name: "topics", isArray: true},
	"clari_copilot.list_calls":       {name: "calls", isArray: true},
	"clari_copilot.get_call_details": {name: "call"},
	"clari_copilot.list_scorecards":  {name: "scorecards", isArray: true},
}

func clariCopilotValidateResponse(action string, payload any) error {
	field, ok := clariCopilotResponseFields[action]
	if !ok {
		return nil
	}
	record, ok := payload.(map[string]any)
	if !ok {
		return contract.Errorf(contract.ErrProviderRequest, "Clari Copilot returned an invalid %s response.", field.name)
	}
	if field.isArray {
		if _, ok := record[field.name].([]any); !ok {
			return contract.Errorf(contract.ErrProviderRequest, "Clari Copilot returned an invalid %s field.", field.name)
		}
		return nil
	}
	if _, ok := record[field.name].(map[string]any); !ok {
		return contract.Errorf(contract.ErrProviderRequest, "Clari Copilot returned an invalid %s field.", field.name)
	}

	return nil
}

func clariCopilotAPIPassword(credentials string) (string, error) {
	var credential struct {
		APIPassword string `json:"apiPassword"`
	}
	if err := json.Unmarshal([]byte(credentials), &credential); err != nil {
		return "", contract.Errorf(contract.ErrCredentialInvalid, "The Clari Copilot Connection credential must be JSON.")
	}
	password := strings.TrimSpace(credential.APIPassword)
	if password == "" {
		return "", contract.Errorf(contract.ErrCredentialInvalid, "The Clari Copilot Connection credential needs an apiPassword.")
	}

	return password, nil
}

func clariCopilotScalars(query url.Values, input map[string]any, keys ...string) {
	for _, key := range keys {
		value, ok := input[key]
		if !ok || value == nil {
			continue
		}
		formatted := clariCopilotQueryValue(value)
		if formatted != "" {
			query.Set(key, formatted)
		}
	}
}

func clariCopilotArray(query url.Values, key string, value any) {
	items, ok := value.([]any)
	if !ok {
		return
	}
	for _, item := range items {
		if formatted := clariCopilotQueryValue(item); formatted != "" {
			query.Add(key, formatted)
		}
	}
}

func clariCopilotQueryValue(value any) string {
	switch typed := value.(type) {
	case nil:
		return ""
	case string:
		return typed
	case bool:
		return strconv.FormatBool(typed)
	case float64:
		return strconv.FormatFloat(typed, 'f', -1, 64)
	case int:
		return strconv.Itoa(typed)
	default:
		return providers.ProviderStringValue(typed)
	}
}

func clariCopilotErrorMessage(payload any) string {
	if text, ok := payload.(string); ok && strings.TrimSpace(text) != "" {
		return strings.TrimSpace(text)
	}
	record, ok := payload.(map[string]any)
	if !ok {
		return ""
	}
	for _, key := range []string{"message", "error", "detail"} {
		if text, ok := record[key].(string); ok && strings.TrimSpace(text) != "" {
			return strings.TrimSpace(text)
		}
	}
	if errors, ok := record["errors"].([]any); ok {
		for _, item := range errors {
			if text, ok := item.(string); ok && strings.TrimSpace(text) != "" {
				return strings.TrimSpace(text)
			}
		}
	}

	return ""
}
