package comms

import (
	"context"
	"net/http"
	"net/url"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const intuifaceDefaultBaseURL = "https://api.intuiface.com/webtriggers/v1"

var intuifaceFilterFields = []string{"experienceNames", "experienceIDs", "playerDeviceNames", "playerIDs", "playerTags"}

type intuifaceExecutor struct {
	client  *http.Client
	baseURL string
}

func NewIntuifaceExecutor() *intuifaceExecutor {
	return &intuifaceExecutor{client: http.DefaultClient, baseURL: intuifaceDefaultBaseURL}
}

func (e *intuifaceExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, apiKey, err := providers.ResolveAPIKeySecret(req.Credentials, "Intuiface", providers.APIKeyHeader("x-api-key", ""))
	if err != nil {
		return nil, err
	}

	action := strings.TrimPrefix(req.ActionID, "intuiface.")
	query := url.Values{}
	method := http.MethodGet
	path := "/availableExperiences"
	switch action {
	case "list_available_experiences":
	case "send_message":
		message, err := providers.ProviderInputString(req.Input, "message")
		if err != nil {
			return nil, err
		}
		method, path = http.MethodPost, "/sendMessage"
		query.Set("message", message)
		for _, field := range []string{"parameter1", "parameter2", "parameter3"} {
			if value := providers.ProviderOptionalString(req.Input, field); value != "" {
				query.Set(field, value)
			}
		}
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	intuifaceAppendFilters(query, req.Input)

	requestURL := strings.TrimRight(e.baseURL, "/") + path + "?" + query.Encode()
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: method, URL: requestURL, Headers: map[string]string{"x-api-key": auth.HeaderValue},
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, apiKey)
	}
	payload, err := providers.ProviderJSONObject(raw, "Intuiface")
	if err != nil {
		return nil, providers.ProviderRedactError(err, apiKey)
	}
	if status < 200 || status >= 300 {
		message := providers.ProviderStringOrEmpty(payload["message"])
		if message == "" {
			message = providers.ProviderStringOrEmpty(payload["error"])
		}
		if message == "" {
			message = http.StatusText(status)
		}
		return nil, providers.ProviderRedactError(providers.ProviderStatusError(status, message), apiKey)
	}
	if err := intuifaceValidateResponse(payload, path); err != nil {
		return nil, providers.ProviderRedactError(err, apiKey)
	}

	return payload, nil
}

func intuifaceAppendFilters(query url.Values, input map[string]any) {
	for _, field := range intuifaceFilterFields {
		value, ok := input[field]
		if !ok || value == nil {
			continue
		}
		switch typed := value.(type) {
		case string:
			if typed != "" {
				query.Set(field, typed)
			}
		case []any:
			items := make([]string, 0, len(typed))
			for _, item := range typed {
				if text, ok := item.(string); ok && text != "" {
					items = append(items, text)
				}
			}
			if len(items) > 0 {
				query.Set(field, strings.Join(items, ","))
			}
		}
	}
}

func intuifaceValidateResponse(response map[string]any, path string) error {
	allowed := map[string]map[string]bool{
		"/sendMessage":          {"sent": true, "noConnectedExperience": true, "noMatchingExperience": true},
		"/availableExperiences": {"connectedExperiences": true, "noConnectedExperience": true, "noMatchingExperience": true},
	}
	if value, ok := response["status"]; ok {
		text, ok := value.(string)
		if !ok || !allowed[path][text] {
			return contract.Errorf(contract.ErrProviderRequest, "Intuiface returned an unexpected status.")
		}
	}
	if value, ok := response["experienceCount"]; ok {
		number, ok := value.(float64)
		if !ok || number != float64(int(number)) || number < 0 {
			return contract.Errorf(contract.ErrProviderRequest, "Intuiface returned an invalid experienceCount.")
		}
	}
	if value, ok := response["timestamp"]; ok {
		if _, ok := value.(string); !ok {
			return contract.Errorf(contract.ErrProviderRequest, "Intuiface returned an invalid timestamp.")
		}
	}
	if value, ok := response["experiences"].([]any); ok {
		for _, item := range value {
			experience, ok := item.(map[string]any)
			if !ok {
				return contract.Errorf(contract.ErrProviderRequest, "Intuiface returned an invalid experience.")
			}
			for _, field := range []string{"id", "name"} {
				if fieldValue, exists := experience[field]; exists {
					if _, ok := fieldValue.(string); !ok {
						return contract.Errorf(contract.ErrProviderRequest, "Intuiface returned an invalid experience %s.", field)
					}
				}
			}
		}
	}
	return nil
}
