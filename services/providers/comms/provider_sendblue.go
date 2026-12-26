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

const sendblueAPIBaseURL = "https://api.sendblue.com"

const sendblueContactsPath = "/api/v2/contacts"

type sendblueExecutor struct {
	client  *http.Client
	baseURL string
}

func NewSendblueExecutor() *sendblueExecutor {
	return &sendblueExecutor{client: http.DefaultClient, baseURL: sendblueAPIBaseURL}
}

func (e *sendblueExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	action := strings.TrimPrefix(req.ActionID, "sendblue.")
	var credential struct {
		APIKey    string `json:"apiKey"`
		APISecret string `json:"apiSecret"`
	}
	if err := json.Unmarshal([]byte(req.Credentials), &credential); err != nil ||
		strings.TrimSpace(credential.APIKey) == "" || strings.TrimSpace(credential.APISecret) == "" {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The Sendblue Connection credential needs an apiKey and apiSecret.")
	}
	secrets := []string{credential.APIKey, credential.APISecret}

	method := http.MethodGet
	endpoint := sendblueContactsPath
	parameters := req.Input
	if parameters == nil {
		parameters = map[string]any{}
	}
	body := make(map[string]any, len(parameters))
	for key, value := range parameters {
		body[key] = value
	}
	switch action {
	case "list_contacts":
		if _, ok := body["limit"]; !ok {
			body["limit"] = 100
		}
		if _, ok := body["offset"]; !ok {
			body["offset"] = 0
		}
	case "count_contacts":
		endpoint += "/count"
	case "get_contact", "delete_contact", "update_contact":
		number, err := providers.ProviderInputString(body, "number")
		if err != nil {
			return nil, err
		}
		delete(body, "number")
		endpoint += "/" + providers.JSEncode(number)
		switch action {
		case "update_contact":
			method = http.MethodPut
		case "delete_contact":
			method = http.MethodDelete
		}
	case "create_contact":
		method = http.MethodPost
	case "bulk_create_contacts":
		method = http.MethodPost
		endpoint += "/bulk"
	case "bulk_delete_contacts":
		method = http.MethodDelete
	case "set_contact_opt_out":
		method = http.MethodPost
		endpoint += "/opt-out"
		if _, ok := body["opted_out"]; !ok {
			body["opted_out"] = true
		}
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	target := strings.TrimRight(e.baseURL, "/") + endpoint
	headers := map[string]string{
		"sb-api-key-id":     credential.APIKey,
		"sb-api-secret-key": credential.APISecret,
		"accept":            "application/json",
	}
	var callBody any
	if method != http.MethodGet && len(body) > 0 {
		callBody = body
		headers["content-type"] = "application/json"
	} else if len(body) > 0 {
		query := url.Values{}
		for key, value := range body {
			if value != nil {
				query.Set(key, providers.ProviderStringValue(value))
			}
		}
		if len(query) > 0 {
			target += "?" + query.Encode()
		}
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: method, URL: target, Headers: headers, Body: callBody,
	})
	if err != nil {
		return nil, providers.ProviderRedactAll(err, secrets...)
	}
	payload, parseErr := providers.ProviderJSONValue(raw)
	record, _ := payload.(map[string]any)
	message := ""
	if record != nil {
		message = providers.ProviderStringOrEmpty(record["message"])
		if message == "" {
			message = providers.ProviderStringOrEmpty(record["error"])
		}
	}
	if status < 200 || status >= 300 || (status >= 200 && status < 300 && record != nil && record["status"] == "ERROR") {
		if message == "" {
			message = "Sendblue request failed."
		}
		effectiveStatus := status
		if effectiveStatus < 400 {
			effectiveStatus = http.StatusBadGateway
		}
		return nil, providers.ProviderRedactAll(sendblueStatusError(effectiveStatus, message), secrets...)
	}
	if parseErr != nil {
		if action == "list_contacts" {
			return nil, providers.ProviderRedactAll(providers.ProviderStatusError(http.StatusBadGateway, "Sendblue contacts is not an array."), secrets...)
		}
		return nil, providers.ProviderRedactAll(providers.ProviderStatusError(http.StatusBadGateway, "Sendblue returned malformed JSON."), secrets...)
	}
	if action == "list_contacts" {
		items, ok := payload.([]any)
		if !ok {
			return nil, providers.ProviderRedactAll(providers.ProviderStatusError(http.StatusBadGateway, "Sendblue contacts is not an array."), secrets...)
		}
		return map[string]any{"contacts": items}, nil
	}
	object, ok := payload.(map[string]any)
	if !ok {
		return nil, providers.ProviderRedactAll(providers.ProviderStatusError(http.StatusBadGateway, "Sendblue response is invalid."), secrets...)
	}
	return object, nil
}

func sendblueStatusError(status int, message string) error {
	if status == http.StatusTooManyRequests {
		return &contract.RuntimeError{Code: "rate_limited", Status: status, Message: message}
	}
	return providers.ProviderStatusError(status, message)
}
