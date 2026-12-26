package comms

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

const oneSignalDefaultBaseURL = "https://api.onesignal.com"

type oneSignalExecutor struct {
	client  *http.Client
	baseURL string
}

func NewOneSignalExecutor() *oneSignalExecutor {
	return &oneSignalExecutor{client: http.DefaultClient}
}

func (e *oneSignalExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	var credential struct {
		APIKey string `json:"apiKey"`
		AppID  string `json:"appId"`
	}
	if err := json.Unmarshal([]byte(req.Credentials), &credential); err != nil {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The OneSignal Connection credential must be JSON with apiKey and appId.")
	}
	credential.APIKey = strings.TrimSpace(credential.APIKey)
	credential.AppID = strings.TrimSpace(credential.AppID)
	if credential.APIKey == "" || credential.AppID == "" {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The OneSignal Connection needs apiKey and appId.")
	}
	baseURL := e.baseURL
	if baseURL == "" {
		baseURL = oneSignalDefaultBaseURL
	}
	input := req.Input
	method := http.MethodGet
	path := "/notifications"
	query := url.Values{}
	var body any

	switch req.ActionID {
	case "onesignal_rest_api.create_push_notification":
		if err := oneSignalValidateCreate(input); err != nil {
			return nil, err
		}
		method, path = http.MethodPost, "/notifications"
		query.Set("c", "push")
		payload := make(map[string]any, len(input)+1)
		for key, value := range input {
			if value != nil {
				payload[key] = value
			}
		}
		payload["app_id"] = credential.AppID
		body = payload
	case "onesignal_rest_api.list_messages":
		query.Set("app_id", credential.AppID)
		if limit, ok, err := providers.ProviderOptionalInt(input, "limit"); err != nil || ok && (limit < 1 || limit > 50) {
			return nil, contract.Errorf(contract.ErrInvalidInput, "limit must be between 1 and 50.")
		} else if ok {
			query.Set("limit", strconv.Itoa(limit))
		}
		if offset, ok, err := providers.ProviderOptionalInt(input, "offset"); err != nil || ok && offset < 0 {
			return nil, contract.Errorf(contract.ErrInvalidInput, "offset must be non-negative.")
		} else if ok {
			query.Set("offset", strconv.Itoa(offset))
		}
		if kind, ok, err := providers.ProviderOptionalInt(input, "kind"); err != nil {
			return nil, contract.Errorf(contract.ErrInvalidInput, "kind must be an integer.")
		} else if ok {
			query.Set("kind", strconv.Itoa(kind))
		}
		for _, key := range []string{"template_id", "time_offset"} {
			if value := providers.ProviderOptionalString(input, key); value != "" {
				query.Set(key, value)
			}
		}
	case "onesignal_rest_api.get_message", "onesignal_rest_api.cancel_message":
		messageID, err := providers.ProviderInputString(input, "message_id")
		if err != nil {
			return nil, err
		}
		path = "/notifications/" + providers.JSEncode(messageID)
		query.Set("app_id", credential.AppID)
		if req.ActionID == "onesignal_rest_api.cancel_message" {
			method = http.MethodDelete
		}
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	target := strings.TrimRight(baseURL, "/") + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  method,
		URL:     target,
		Body:    body,
		Headers: map[string]string{"authorization": "Key " + credential.APIKey},
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, credential.APIKey)
	}
	object, err := providers.ProviderJSONObject(raw, "OneSignal")
	if err != nil {
		return nil, providers.ProviderRedactError(err, credential.APIKey)
	}
	if status < http.StatusOK || status >= http.StatusMultipleChoices {
		message := oneSignalErrorMessage(object)
		if message == "" {
			message = "OneSignal request failed."
		}
		return nil, providers.ProviderRedactError(providers.ProviderStatusError(status, message), credential.APIKey)
	}
	return object, nil
}

func oneSignalValidateCreate(input map[string]any) error {
	if _, ok := input["app_id"]; ok {
		return contract.Errorf(contract.ErrInvalidInput, "create_push_notification does not accept app_id because the connector injects it.")
	}
	contents, _ := input["contents"].(map[string]any)
	if len(contents) == 0 && providers.ProviderOptionalString(input, "template_id") == "" {
		return contract.Errorf(contract.ErrInvalidInput, "create_push_notification requires contents or template_id.")
	}
	targeting := 0
	if oneSignalNonEmptyStringArray(input["included_segments"]) {
		targeting++
	}
	if object, ok := input["include_aliases"].(map[string]any); ok && len(object) > 0 {
		targeting++
	}
	if oneSignalNonEmptyStringArray(input["include_subscription_ids"]) {
		targeting++
	}
	if items, ok := input["filters"].([]any); ok {
		for _, item := range items {
			if _, ok := item.(map[string]any); ok {
				targeting++
				break
			}
		}
	}
	if targeting != 1 {
		return contract.Errorf(contract.ErrInvalidInput, "create_push_notification requires exactly one targeting method.")
	}
	return nil
}

func oneSignalNonEmptyStringArray(value any) bool {
	items, ok := value.([]any)
	if !ok {
		return false
	}
	for _, item := range items {
		if text, ok := item.(string); ok && strings.TrimSpace(text) != "" {
			return true
		}
	}
	return false
}

func oneSignalErrorMessage(object map[string]any) string {
	if text := providers.ProviderOptionalString(object, "error"); text != "" {
		return text
	}
	if items, ok := object["errors"].([]any); ok {
		for _, item := range items {
			if text, ok := item.(string); ok && text != "" {
				return text
			}
		}
	}
	if nested, ok := object["errors"].(map[string]any); ok {
		for _, value := range nested {
			if text, ok := value.(string); ok && text != "" {
				return text
			}
		}
	}
	return providers.ProviderOptionalString(object, "message")
}
