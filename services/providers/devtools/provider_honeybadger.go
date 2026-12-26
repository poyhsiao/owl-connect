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

const honeybadgerDefaultBaseURL = "https://api.honeybadger.io"

var honeybadgerAllowedHosts = map[string]bool{"api.honeybadger.io": true, "eu-api.honeybadger.io": true}

type honeybadgerExecutor struct {
	client  *http.Client
	baseURL string // test override
}

func NewHoneybadgerExecutor() *honeybadgerExecutor {
	return &honeybadgerExecutor{client: http.DefaultClient}
}

func (e *honeybadgerExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	apiKey, baseURL, err := honeybadgerCredential(req.Credentials, e.baseURL)
	if err != nil {
		return nil, err
	}
	redact := func(err error) error { return providers.ProviderRedactError(err, apiKey) }
	action := strings.TrimPrefix(req.ActionID, "honeybadger.")
	headers := map[string]string{}
	if action == "report_exception" || action == "report_event" || action == "report_deployment" {
		headers["X-API-Key"] = apiKey
	}

	method := http.MethodPost
	var path string
	var body any
	var rawBody string
	notFoundInvalid := false
	switch action {
	case "report_exception":
		path = "/v1/notices"
		errorObj, err := providers.RequiredObject(req.Input, "error")
		if err != nil {
			return nil, err
		}
		payload := map[string]any{"error": errorObj}
		for _, key := range []string{"server", "request"} {
			if object, ok := req.Input[key].(map[string]any); ok {
				payload[key] = object
			}
		}
		body = payload
	case "report_event":
		path = "/v1/events"
		items, ok := req.Input["events"].([]any)
		if !ok {
			items = []any{}
		}
		lines := make([]string, 0, len(items))
		for _, item := range items {
			object, ok := item.(map[string]any)
			if !ok {
				return nil, contract.Errorf(contract.ErrInvalidInput, "events items must be objects.")
			}
			encoded, err := json.Marshal(object)
			if err != nil {
				return nil, contract.Errorf(contract.ErrInvalidInput, "events must be JSON serializable.")
			}
			lines = append(lines, string(encoded))
		}
		rawBody = strings.Join(lines, "\n")
	case "report_deployment":
		path = "/v1/deploys"
		deploy, err := providers.RequiredObject(req.Input, "deploy")
		if err != nil {
			return nil, err
		}
		body = map[string]any{"deploy": deploy}
	case "report_check_in":
		method, notFoundInvalid = http.MethodGet, true
		id := providers.ProviderOptionalString(req.Input, "id")
		slug := providers.ProviderOptionalString(req.Input, "slug")
		if (id != "" && slug != "") || (id == "" && slug == "") {
			return nil, contract.Errorf(contract.ErrInvalidInput, "Provide either id or slug, but not both.")
		}
		if id != "" {
			path = "/v1/check_in/" + providers.JSEncode(id)
		} else {
			path = "/v1/check_in/" + providers.JSEncode(apiKey) + "/" + providers.JSEncode(slug)
		}
	case "report_check_in_with_payload":
		notFoundInvalid = true
		id, err := providers.ProviderInputString(req.Input, "checkInId")
		if err != nil {
			return nil, err
		}
		checkIn, err := providers.RequiredObject(req.Input, "checkIn")
		if err != nil {
			return nil, err
		}
		path = "/v1/check_in/" + providers.JSEncode(id)
		payload := map[string]any{}
		for _, key := range []string{"status", "stdout", "stderr"} {
			if value := providers.ProviderOptionalString(checkIn, key); value != "" {
				payload[key] = value
			}
		}
		if value, ok, err := providers.ProviderOptionalNumber(checkIn, "duration"); err != nil {
			return nil, err
		} else if ok {
			payload["duration"] = value
		}
		if value, ok, err := providers.ProviderOptionalInt(checkIn, "exitCode"); err != nil {
			return nil, err
		} else if ok {
			payload["exit_code"] = value
		}
		body = map[string]any{"check_in": payload}
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	call := providers.ProviderCall{Method: method, URL: baseURL + path, Headers: headers, Body: body, RawBody: rawBody}
	raw, status, err := providers.DoProviderCall(ctx, e.client, call)
	if err != nil {
		return nil, redact(err)
	}
	if status < 200 || status >= 300 {
		return nil, redact(honeybadgerStatusError(status, providers.APIKeyErrorMessage(raw, status), notFoundInvalid))
	}
	payload, err := providers.ProviderJSONValue(raw)
	if err != nil {
		return nil, redact(err)
	}
	object, _ := payload.(map[string]any)
	if object == nil {
		object = map[string]any{}
	}

	switch action {
	case "report_exception":
		id, ok := object["id"].(string)
		if !ok || id == "" {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Honeybadger notice response is missing id.")
		}
		return map[string]any{"notice": map[string]any{"id": id}}, nil
	case "report_event":
		id, ok := object["id"].(string)
		if !ok || id == "" {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Honeybadger event batch response is missing id.")
		}
		events := []any{}
		if items, ok := object["events"].([]any); ok {
			for _, item := range items {
				if record, ok := item.(map[string]any); ok {
					eventID, _ := record["id"].(string)
					eventStatus, _ := providers.ProviderInteger(record["status"])
					events = append(events, map[string]any{"id": eventID, "status": eventStatus})
				}
			}
		}
		hasErrors, _ := object["errors"].(bool)
		return map[string]any{"batch": map[string]any{"id": id, "errors": hasErrors, "events": events}}, nil
	case "report_deployment":
		deployStatus, ok := object["status"].(string)
		if !ok || deployStatus == "" {
			deployStatus = strings.TrimSpace(string(raw))
		}
		if deployStatus == "" {
			deployStatus = "OK"
		}
		return map[string]any{"deployment": map[string]any{"status": deployStatus}}, nil
	default:
		return map[string]any{"checkIn": map[string]any{"success": true}}, nil
	}
}

func honeybadgerCredential(credentials, override string) (string, string, error) {
	var raw struct {
		APIKey   string            `json:"apiKey"`
		Base     string            `json:"apiBaseUrl"`
		Values   map[string]string `json:"values"`
		Metadata map[string]string `json:"metadata"`
	}
	if err := json.Unmarshal([]byte(credentials), &raw); err != nil || strings.TrimSpace(raw.APIKey) == "" {
		return "", "", contract.Errorf(contract.ErrCredentialInvalid, "The Honeybadger Connection credential needs an apiKey.")
	}
	base := raw.Base
	if base == "" {
		base = raw.Values["apiBaseUrl"]
	}
	if base == "" {
		base = raw.Metadata["apiBaseUrl"]
	}
	if override != "" {
		return strings.TrimSpace(raw.APIKey), override, nil
	}
	if strings.TrimSpace(base) == "" {
		return "", honeybadgerDefaultBaseURL, nil
	}
	parsed, err := url.Parse(strings.TrimSpace(base))
	if err != nil || parsed.Scheme != "https" || parsed.User != nil || parsed.Port() != "" ||
		!honeybadgerAllowedHosts[strings.ToLower(parsed.Hostname())] {
		return "", "", contract.Errorf(contract.ErrCredentialInvalid, "The Honeybadger Connection apiBaseUrl must be an approved Honeybadger API host.")
	}
	path := strings.TrimRight(parsed.Path, "/")

	return strings.TrimSpace(raw.APIKey), parsed.Scheme + "://" + parsed.Host + path, nil
}

func honeybadgerStatusError(status int, message string, notFoundInvalid bool) error {
	if status == http.StatusNotFound && notFoundInvalid {
		return contract.Errorf(contract.ErrInvalidInput, "%s", message)
	}
	if status == http.StatusTooManyRequests {
		return providers.ProviderStatusError(http.StatusTooManyRequests, message)
	}

	return providers.ProviderStatusError(status, message)
}
