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

const (
	novuDefaultAPIBaseURL = "https://api.novu.co"
	novuEUAPIBaseURL      = "https://eu.api.novu.co"
)

type novuExecutor struct {
	client  *http.Client
	baseURL string
}

func NewNovuExecutor() *novuExecutor {
	return &novuExecutor{client: http.DefaultClient}
}

var novuActionNames = map[string]bool{
	"novu.search_subscribers": true,
	"novu.create_subscriber":  true,
	"novu.get_subscriber":     true,
	"novu.update_subscriber":  true,
	"novu.trigger_event":      true,
}

func (e *novuExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	if !novuActionNames[req.ActionID] {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	if strings.TrimSpace(req.Credentials) == "" {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The Novu Connection credential is required.")
	}
	var credential struct {
		APIKey     string `json:"apiKey"`
		APIBaseURL string `json:"apiBaseUrl"`
	}
	if err := json.Unmarshal([]byte(req.Credentials), &credential); err != nil {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The Novu Connection credential must be JSON.")
	}
	credential.APIKey = strings.TrimSpace(credential.APIKey)
	if credential.APIKey == "" {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The Novu Connection needs an apiKey.")
	}
	validatedBaseURL, err := novuValidateBaseURL(credential.APIBaseURL)
	if err != nil {
		return nil, err
	}
	baseURL := e.baseURL
	if baseURL == "" {
		baseURL = validatedBaseURL
	}

	method := http.MethodGet
	path := ""
	query := url.Values{}
	var body any
	idempotencyKey := providers.ProviderOptionalString(req.Input, "idempotencyKey")
	switch req.ActionID {
	case "novu.search_subscribers":
		path = "/v2/subscribers"
		novuQuery(query, req.Input, "after", "before", "limit", "orderDirection", "orderBy", "includeCursor", "email", "name", "phone", "subscriberId")
	case "novu.create_subscriber":
		method, path = http.MethodPost, "/v2/subscribers"
		subscriberID, err := providers.ProviderInputString(req.Input, "subscriberId")
		if err != nil {
			return nil, err
		}
		if fail, ok := req.Input["failIfExists"].(bool); ok {
			query.Set("failIfExists", strconv.FormatBool(fail))
		}
		payload := novuSubscriberBody(req.Input, subscriberID)
		payload["subscriberId"] = subscriberID
		body = payload
	case "novu.get_subscriber", "novu.update_subscriber":
		subscriberID, err := providers.ProviderInputString(req.Input, "subscriberId")
		if err != nil {
			return nil, err
		}
		path = "/v2/subscribers/" + providers.JSEncode(subscriberID)
		if req.ActionID == "novu.update_subscriber" {
			method, body = http.MethodPatch, novuSubscriberBody(req.Input, "")
		}
	case "novu.trigger_event":
		method, path = http.MethodPost, "/v1/events/trigger"
		name, err := providers.ProviderInputString(req.Input, "name")
		if err != nil {
			return nil, err
		}
		if _, ok := req.Input["to"]; !ok {
			return nil, contract.Errorf(contract.ErrInvalidInput, "to is required.")
		}
		body = novuCompact(map[string]any{
			"name": name, "to": req.Input["to"], "payload": req.Input["payload"],
			"overrides": req.Input["overrides"], "transactionId": req.Input["transactionId"],
			"actor": req.Input["actor"], "tenant": req.Input["tenant"], "context": req.Input["context"],
		})
	}

	target := baseURL + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	headers := map[string]string{
		"Authorization": "ApiKey " + credential.APIKey,
		"accept":        "application/json",
		"content-type":  "application/json",
	}
	if idempotencyKey != "" {
		headers["idempotency-key"] = idempotencyKey
	}
	payload, err := providers.ProviderRequestJSON(ctx, e.client, providers.ProviderCall{
		Method: method, URL: target, Body: body, Headers: headers,
	}, credential.APIKey)
	if err != nil {
		return nil, err
	}
	return novuResult(req.ActionID, payload), nil
}

func novuResult(action string, payload any) any {
	object, ok := payload.(map[string]any)
	if !ok {
		object = map[string]any{}
	}
	switch action {
	case "novu.search_subscribers":
		subscribers, _ := object["data"].([]any)
		if subscribers == nil {
			subscribers = []any{}
		}
		totalCount, _ := object["totalCount"].(float64)
		capped, _ := object["totalCountCapped"].(bool)
		return map[string]any{
			"subscribers": subscribers, "next": object["next"], "previous": object["previous"],
			"totalCount": totalCount, "totalCountCapped": capped, "raw": object,
		}
	case "novu.trigger_event":
		acknowledged, _ := object["acknowledged"].(bool)
		status, _ := object["status"].(string)
		if status == "" {
			status = "error"
		}
		errors := []any{}
		if items, ok := object["error"].([]any); ok {
			errors = items
		}
		return map[string]any{
			"acknowledged": acknowledged, "status": status, "error": errors,
			"transactionId": object["transactionId"], "activityFeedLink": object["activityFeedLink"],
			"jobData": object["jobData"], "raw": object,
		}
	default:
		return map[string]any{"subscriber": object, "raw": object}
	}
}

func novuSubscriberBody(input map[string]any, subscriberID string) map[string]any {
	values := map[string]any{
		"firstName": providers.ProviderOptionalString(input, "firstName"),
		"lastName":  providers.ProviderOptionalString(input, "lastName"),
		"email":     providers.ProviderOptionalString(input, "email"),
		"phone":     providers.ProviderOptionalString(input, "phone"),
		"avatar":    providers.ProviderOptionalString(input, "avatar"),
		"locale":    providers.ProviderOptionalString(input, "locale"),
		"timezone":  providers.ProviderOptionalString(input, "timezone"),
		"data":      input["data"],
	}
	if subscriberID != "" {
		values["subscriberId"] = subscriberID
	}

	return novuCompact(values)
}

func novuCompact(values map[string]any) map[string]any {
	out := map[string]any{}
	for key, value := range values {
		switch typed := value.(type) {
		case nil:
		case string:
			if typed != "" {
				out[key] = typed
			}
		default:
			out[key] = value
		}
	}

	return out
}

func novuQuery(query url.Values, input map[string]any, names ...string) {
	for _, name := range names {
		switch typed := input[name].(type) {
		case string:
			if typed != "" {
				query.Set(name, typed)
			}
		case bool:
			query.Set(name, strconv.FormatBool(typed))
		case float64:
			query.Set(name, strconv.FormatFloat(typed, 'f', -1, 64))
		case int:
			query.Set(name, strconv.Itoa(typed))
		}
	}
}

func novuValidateBaseURL(raw string) (string, error) {
	if strings.TrimSpace(raw) == "" {
		return novuDefaultAPIBaseURL, nil
	}
	value := strings.TrimRight(strings.TrimSpace(raw), "/")
	if value != novuDefaultAPIBaseURL && value != novuEUAPIBaseURL {
		return "", contract.Errorf(contract.ErrCredentialInvalid, "The Novu Connection apiBaseUrl must be https://api.novu.co or https://eu.api.novu.co.")
	}

	return value, nil
}
