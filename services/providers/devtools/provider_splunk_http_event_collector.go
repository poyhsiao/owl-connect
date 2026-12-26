package devtools

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

type splunkHECExecutor struct {
	client  *http.Client
	baseURL string
}

func NewSplunkHttpEventCollectorExecutor() *splunkHECExecutor {
	return &splunkHECExecutor{client: http.DefaultClient}
}

func (e *splunkHECExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	var credential struct {
		APIKey  string `json:"apiKey"`
		BaseURL string `json:"baseUrl"`
	}
	if err := json.Unmarshal([]byte(req.Credentials), &credential); err != nil || strings.TrimSpace(credential.APIKey) == "" {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The Splunk HTTP Event Collector Connection credential must be JSON with an apiKey.")
	}
	secret := strings.TrimSpace(credential.APIKey)
	baseURL := e.baseURL
	if baseURL == "" {
		normalized, err := splunkHECNormalizeBaseURL(credential.BaseURL)
		if err != nil {
			return nil, err
		}
		baseURL = normalized
	}
	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	path := ""
	var body any
	headers := map[string]string{"authorization": "Splunk " + secret}
	query := url.Values{}
	switch req.ActionID {
	case "splunk_http_event_collector.send_event":
		event, ok := input["event"]
		if !ok || event == nil {
			return nil, contract.Errorf(contract.ErrInvalidInput, "The event field is required.")
		}
		path = "/services/collector/event"
		record := map[string]any{"event": event}
		for _, field := range []string{"time", "host", "source", "sourcetype", "index", "fields"} {
			if value := input[field]; value != nil {
				record[field] = value
			}
		}
		body = record
		headers["content-type"] = "application/json"
		if channel := providers.ProviderOptionalString(input, "channel"); channel != "" {
			headers["x-splunk-request-channel"] = channel
		}
	case "splunk_http_event_collector.send_raw_event":
		event, _ := input["event"].(string)
		path = "/services/collector/raw"
		body = event
		channel := providers.ProviderOptionalString(input, "channel")
		if channel == "" {
			channel = providers.RandomUUID()
		}
		headers["content-type"] = "text/plain; charset=utf-8"
		headers["x-splunk-request-channel"] = channel
		for _, field := range []string{"time", "host", "source", "sourcetype", "index"} {
			if value := input[field]; value != nil {
				query.Set(field, providers.ProviderStringValue(value))
			}
		}
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	target := strings.TrimRight(baseURL, "/") + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	call := providers.ProviderCall{Method: http.MethodPost, URL: target, Headers: headers}
	if raw, ok := body.(string); ok {
		call.RawBody = raw
	} else {
		call.Body = body
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, call)
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	payload, _ := providers.ProviderJSONObject(raw, "Splunk HEC response")
	if status < 200 || status >= 300 {
		code, _ := providers.ProviderInteger(payload["code"])
		return nil, providers.ProviderRedactError(splunkHECStatusError(raw, status, code), secret)
	}
	if payload == nil {
		return nil, providers.ProviderRedactError(contract.Errorf(contract.ErrProviderRequest, "Splunk HEC returned an invalid response."), secret)
	}
	text, hasText := payload["text"].(string)
	code, hasCode := providers.ProviderInteger(payload["code"])
	if !hasText || !hasCode {
		return nil, providers.ProviderRedactError(contract.Errorf(contract.ErrProviderRequest, "Splunk HEC returned an invalid response."), secret)
	}
	result := map[string]any{"text": text, "code": code}
	if ackID, ok := providers.ProviderInteger(payload["ackID"]); ok {
		result["ackID"] = ackID
	}
	return result, nil
}

func splunkHECNormalizeBaseURL(raw string) (string, error) {
	value := strings.TrimSpace(raw)
	parsed, err := url.Parse(value)
	if err != nil || value == "" || parsed.Scheme != "https" || parsed.Host == "" || parsed.User != nil {
		return "", contract.Errorf(contract.ErrInvalidInput, "The Splunk HEC baseUrl must be an HTTPS URL without credentials.")
	}
	return strings.TrimRight(parsed.Scheme+"://"+parsed.Host, "/"), nil
}

func splunkHECStatusError(raw []byte, status, code int) error {
	message := providers.ProviderJSONErrorMessage(raw, "text", "message", "error")
	if message == "" {
		message = "Splunk HEC request failed"
	}
	if status == http.StatusTooManyRequests {
		return &contract.RuntimeError{Code: "rate_limited", Status: status, Message: message}
	}
	if status == http.StatusUnauthorized || status == http.StatusForbidden || code == 4 || code == 21 || code == 22 {
		return providers.ProviderStatusError(http.StatusUnauthorized, message)
	}
	if status == http.StatusBadRequest || status == http.StatusNotFound {
		return contract.Errorf(contract.ErrInvalidInput, "%s.", message)
	}
	return providers.ProviderStatusError(status, message)
}
