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

type quriiriExecutor struct {
	client  *http.Client
	baseURL string
}

func NewQuriiriExecutor() *quriiriExecutor {
	return &quriiriExecutor{client: http.DefaultClient}
}

type quriiriCredential struct {
	APIKey     string `json:"apiKey"`
	APIBaseURL string `json:"apiBaseUrl"`
}

type quriiriRoute struct {
	method   string
	path     string
	pathKey  string
	query    []string
	bodyKeys map[string]string
}

var quriiriRoutes = map[string]quriiriRoute{
	"quriiri.send_sms": {
		method: http.MethodPost, path: "/v1/",
		bodyKeys: map[string]string{
			"sender": "sender", "destination": "destination", "text": "text", "senderType": "sendertype",
			"batchId": "batchid", "billingRef": "billingref", "deliveryReportUrl": "drurl",
			"deliveryReportType": "drtype", "flash": "flash", "validityMinutes": "validity",
			"scheduleTime": "scheduletime",
		},
	},
	"quriiri.get_sms_status":    {path: "/v2/status/sms/", pathKey: "deliveryReportId"},
	"quriiri.list_sms_statuses": {path: "/v2/status/sms", query: []string{"start", "end", "status"}},
	"quriiri.list_sender_ids":   {path: "/v2/senderlist/"},
}

func (e *quriiriExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	route, ok := quriiriRoutes[req.ActionID]
	if !ok {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	var credential quriiriCredential
	if err := json.Unmarshal([]byte(req.Credentials), &credential); err != nil || credential.APIKey == "" || strings.TrimSpace(credential.APIKey) != credential.APIKey {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The Quriiri Connection credential needs a trimmed apiKey and apiBaseUrl.")
	}
	apiKey := credential.APIKey
	baseURL := e.baseURL
	if baseURL == "" {
		var err error
		baseURL, err = quriiriNormalizeBaseURL(credential.APIBaseURL)
		if err != nil {
			return nil, contract.Errorf(contract.ErrCredentialInvalid, "The Quriiri Connection credential needs a valid public apiBaseUrl.")
		}
	}
	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	path := route.path
	if route.pathKey != "" {
		id, err := providers.ProviderInputString(input, route.pathKey)
		if err != nil {
			return nil, err
		}
		path += providers.JSEncode(id)
	}
	target := strings.TrimRight(baseURL, "/") + path
	query := url.Values{}
	for _, key := range route.query {
		if value := providers.ProviderOptionalString(input, key); value != "" {
			query.Set(key, value)
		}
	}
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	call := providers.ProviderCall{
		Method:  route.method,
		URL:     target,
		Headers: map[string]string{"Authorization": "Bearer " + apiKey, "content-type": "application/json"},
	}
	if call.Method == "" {
		call.Method = http.MethodGet
	}
	if len(route.bodyKeys) > 0 {
		body := map[string]any{}
		for inputKey, upstreamKey := range route.bodyKeys {
			if value, ok := input[inputKey]; ok && value != nil {
				body[upstreamKey] = value
			}
		}
		call.Body = body
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, call)
	if err != nil {
		return nil, providers.ProviderRedactAll(err, apiKey)
	}
	payload, _ := providers.ProviderJSONValue(raw)
	if status < 200 || status >= 300 {
		return nil, providers.ProviderRedactError(quriiriStatusError(status, payload, string(raw)), apiKey)
	}
	if payload == nil {
		return map[string]any{}, nil
	}
	if req.ActionID == "quriiri.get_sms_status" {
		return map[string]any{"status": payload}, nil
	}
	return payload, nil
}

func quriiriNormalizeBaseURL(value string) (string, error) {
	parsed, err := url.Parse(strings.TrimSpace(value))
	if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" || parsed.User != nil {
		return "", contract.Errorf(contract.ErrInvalidInput, "apiBaseUrl must be a public HTTP URL without credentials.")
	}
	parsed.RawQuery, parsed.Fragment = "", ""
	return strings.TrimRight(parsed.String(), "/"), nil
}

func quriiriStatusError(status int, payload any, raw string) error {
	message := ""
	if record, ok := payload.(map[string]any); ok {
		if errors, ok := record["errors"].([]any); ok {
			for _, item := range errors {
				if entry, ok := item.(map[string]any); ok {
					if text := providers.ProviderOptionalString(entry, "message"); text != "" {
						message = text
						break
					}
				}
			}
		}
		if message == "" {
			message = providers.ProviderErrorMessage(record)
		}
	}
	if message == "" && strings.TrimSpace(raw) != "" {
		message = strings.TrimSpace(raw)[:min(len(strings.TrimSpace(raw)), 500)]
	}
	if status == http.StatusTooManyRequests {
		return providers.ProviderStatusError(http.StatusTooManyRequests, message)
	}
	if status == http.StatusUnauthorized || status == http.StatusForbidden || status >= 500 {
		return providers.ProviderStatusError(http.StatusBadGateway, message)
	}
	if status >= 400 && status < 500 {
		return contract.Errorf(contract.ErrInvalidInput, "%s", message)
	}
	return providers.ProviderStatusError(status, message)
}
