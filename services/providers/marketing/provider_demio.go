package marketing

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

const demioAPIBaseURL = "https://my.demio.com/api/v1"

type demioExecutor struct {
	client  *http.Client
	baseURL string
}

func NewDemioExecutor() *demioExecutor {
	return &demioExecutor{client: http.DefaultClient, baseURL: demioAPIBaseURL}
}

var demioActionNames = map[string]bool{
	"demio.list_events":             true,
	"demio.get_event":               true,
	"demio.get_event_session":       true,
	"demio.register_attendee":       true,
	"demio.list_event_participants": true,
}

func (e *demioExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	if !demioActionNames[req.ActionID] {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Demio", providers.APIKeyHeader("Api-Key", ""))
	if err != nil {
		return nil, err
	}
	var credential struct {
		APISecret string `json:"apiSecret"`
	}
	if err := json.Unmarshal([]byte(req.Credentials), &credential); err != nil {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The Demio Connection credential must be JSON with an apiKey and apiSecret.")
	}
	apiSecret := strings.TrimSpace(credential.APISecret)
	if apiSecret == "" {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The Demio Connection credential needs an apiSecret.")
	}
	redact := func(err error) error {
		return providers.ProviderRedactError(providers.ProviderRedactError(err, secret), apiSecret)
	}

	method, path := http.MethodGet, ""
	var query url.Values
	var body any
	switch req.ActionID {
	case "demio.list_events":
		path = "/events"
		query = url.Values{}
		if eventType := providers.ProviderOptionalString(req.Input, "type"); eventType != "" {
			query.Set("type", eventType)
		}
	case "demio.get_event":
		id, ok, err := providers.ProviderOptionalInt(req.Input, "id")
		if err != nil || !ok {
			return nil, contract.Errorf(contract.ErrInvalidInput, "id must be an integer.")
		}
		path = "/event/" + strconv.Itoa(id)
		query = url.Values{}
		if active, ok := req.Input["active"]; ok {
			query.Set("active", strconv.FormatBool(active == true))
		}
	case "demio.get_event_session":
		id, ok, err := providers.ProviderOptionalInt(req.Input, "id")
		if err != nil || !ok {
			return nil, contract.Errorf(contract.ErrInvalidInput, "id must be an integer.")
		}
		dateID, ok, err := providers.ProviderOptionalInt(req.Input, "date_id")
		if err != nil || !ok {
			return nil, contract.Errorf(contract.ErrInvalidInput, "date_id must be an integer.")
		}
		path = "/event/" + strconv.Itoa(id) + "/date/" + strconv.Itoa(dateID)
	case "demio.register_attendee":
		_, hasID, err := providers.ProviderOptionalInt(req.Input, "id")
		if err != nil {
			return nil, err
		}
		refURL := providers.ProviderOptionalString(req.Input, "ref_url")
		if !hasID && refURL == "" {
			return nil, contract.Errorf(contract.ErrInvalidInput, "Either id or ref_url must identify the Demio event.")
		}
		method, path = http.MethodPut, "/event/register"
		body = demioRegistrationInput(req.Input)
	case "demio.list_event_participants":
		dateID, ok, err := providers.ProviderOptionalInt(req.Input, "date_id")
		if err != nil || !ok {
			return nil, contract.Errorf(contract.ErrInvalidInput, "date_id must be an integer.")
		}
		path = "/report/" + strconv.Itoa(dateID) + "/participants"
		query = url.Values{}
		if status := providers.ProviderOptionalString(req.Input, "status"); status != "" {
			query.Set("status", status)
		}
	}

	headers := map[string]string{
		auth.HeaderName: auth.HeaderValue,
		"api-secret":    apiSecret,
	}
	if body != nil {
		headers["content-type"] = "application/json"
	}
	target := e.baseURL + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: method, URL: target, Headers: headers, Body: body,
	})
	if err != nil {
		return nil, redact(err)
	}
	payload, err := providers.ProviderJSONValue(raw)
	if err != nil {
		return nil, redact(err)
	}
	if status < 200 || status >= 300 {
		message := demioErrorMessage(payload)
		if message == "" {
			message = strings.TrimSpace(string(raw))
		}
		return nil, redact(providers.ProviderStatusError(status, message))
	}

	return payload, nil
}

func demioRegistrationInput(input map[string]any) map[string]any {
	trimmedFields := map[string]bool{
		"name": true, "email": true, "last_name": true, "company": true, "website": true, "phone_number": true,
	}
	out := make(map[string]any, len(input))
	for key, value := range input {
		if text, ok := value.(string); ok && trimmedFields[key] {
			out[key] = strings.TrimSpace(text)
			continue
		}
		if value != nil {
			out[key] = value
		}
	}

	return out
}

func demioErrorMessage(payload any) string {
	switch typed := payload.(type) {
	case string:
		return strings.TrimSpace(typed)
	case map[string]any:
		if messages, ok := typed["messages"].([]any); ok {
			parts := make([]string, 0, len(messages))
			for _, item := range messages {
				if text, ok := item.(string); ok && strings.TrimSpace(text) != "" {
					parts = append(parts, strings.TrimSpace(text))
				}
			}
			if len(parts) > 0 {
				return strings.Join(parts, "; ")
			}
		}
		for _, key := range []string{"message", "error"} {
			if value, ok := typed[key].(string); ok && strings.TrimSpace(value) != "" {
				return strings.TrimSpace(value)
			}
		}
	}

	return ""
}
