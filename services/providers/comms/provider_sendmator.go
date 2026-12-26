package comms

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const sendmatorAPIBaseURL = "https://api.sendmator.com/api/v1"

type sendmatorExecutor struct {
	client  *http.Client
	baseURL string
}

func NewSendmatorExecutor() *sendmatorExecutor {
	return &sendmatorExecutor{client: http.DefaultClient, baseURL: sendmatorAPIBaseURL}
}

func (e *sendmatorExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	action := strings.TrimPrefix(req.ActionID, "sendmator.")
	var credential struct {
		APIKey string `json:"apiKey"`
		TeamID string `json:"teamId"`
		Values struct {
			TeamID string `json:"teamId"`
		} `json:"values"`
	}
	if err := json.Unmarshal([]byte(req.Credentials), &credential); err != nil || strings.TrimSpace(credential.APIKey) == "" {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The Sendmator Connection credential needs an apiKey.")
	}
	teamID := strings.TrimSpace(credential.TeamID)
	if teamID == "" {
		teamID = strings.TrimSpace(credential.Values.TeamID)
	}
	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	method := http.MethodGet
	path := "/contacts"
	var body any
	var err error
	query := url.Values{}
	switch action {
	case "list_contacts":
		for _, key := range []string{"limit", "starting_after", "tag", "is_active", "search", "created_after", "created_before"} {
			if value, ok := input[key]; ok && value != nil {
				query.Set(key, providers.ProviderStringValue(value))
			}
		}
	case "create_contact":
		method = http.MethodPost
		body, err = sendmatorContactBody(input)
		if err != nil {
			return nil, err
		}
	case "get_contact", "update_contact", "delete_contact":
		id, err := providers.ProviderInputString(input, "contact_id")
		if err != nil {
			return nil, err
		}
		path += "/" + providers.JSEncode(id)
		if action == "update_contact" {
			method = http.MethodPut
			body, err = sendmatorContactBody(input)
			if err != nil {
				return nil, err
			}
		} else if action == "delete_contact" {
			method = http.MethodDelete
		}
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	headers := map[string]string{"X-API-Key": credential.APIKey, "accept": "application/json"}
	if teamID != "" {
		headers["X-Team-ID"] = teamID
	}
	if body != nil {
		headers["content-type"] = "application/json"
	}
	target := strings.TrimRight(e.baseURL, "/") + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: method, URL: target, Headers: headers, Body: body,
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, credential.APIKey)
	}
	payload, parseErr := providers.ProviderJSONValue(raw)
	if status < 200 || status >= 300 {
		message := providers.ProviderJSONErrorMessage(raw, "message", "error", "detail")
		if message == "" {
			message = "sendmator request failed."
		}
		return nil, providers.ProviderRedactError(sendmatorStatusError(status, message), credential.APIKey)
	}
	record, ok := payload.(map[string]any)
	if parseErr != nil || !ok {
		return nil, providers.ProviderRedactError(providers.ProviderStatusError(http.StatusBadGateway, "sendmator returned an invalid JSON object."), credential.APIKey)
	}
	if action == "list_contacts" {
		data, ok := record["data"].([]any)
		if !ok {
			return nil, providers.ProviderRedactError(providers.ProviderStatusError(http.StatusBadGateway, "sendmator /contacts returned invalid data."), credential.APIKey)
		}
		return map[string]any{
			"contacts":    data,
			"has_more":    record["has_more"] == true,
			"next_cursor": providers.ProviderNullableString(record["next_cursor"]),
		}, nil
	}
	return record, nil
}

func sendmatorContactBody(input map[string]any) (map[string]any, error) {
	body := map[string]any{}
	for _, key := range []string{"external_id", "email", "first_name", "last_name", "is_active", "custom_fields", "metadata"} {
		if value, ok := input[key]; ok && value != nil {
			body[key] = value
		}
	}
	if tags, ok := input["tags"]; ok && tags != nil {
		items, ok := tags.([]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrInvalidInput, "tags must be an array.")
		}
		values := make([]any, 0, len(items))
		for _, item := range items {
			values = append(values, providers.ProviderStringValue(item))
		}
		body["tags"] = values
	}
	return body, nil
}

func sendmatorStatusError(status int, message string) error {
	if status == http.StatusTooManyRequests {
		return &contract.RuntimeError{Code: "rate_limited", Status: status, Message: message}
	}
	return providers.ProviderStatusError(status, message)
}
