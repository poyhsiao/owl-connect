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

const webinarjamDefaultBaseURL = "https://api.webinarjam.com/webinarjam"

type webinarjamExecutor struct {
	client  *http.Client
	baseURL string
}

func NewWebinarjamExecutor() *webinarjamExecutor {
	return &webinarjamExecutor{client: http.DefaultClient, baseURL: webinarjamDefaultBaseURL}
}

func (e *webinarjamExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "WebinarJam", providers.APIKeyFormBody("api_key"))
	if err != nil {
		return nil, err
	}
	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	var path string
	form := url.Values{}
	switch req.ActionID {
	case "webinarjam.list_webinars":
		path = "/webinars"
	case "webinarjam.get_webinar":
		if !webinarjamPresent(input, "webinarId") {
			return nil, contract.Errorf(contract.ErrInvalidInput, "webinarId is required.")
		}
		path = "/webinar"
		webinarjamSetForm(form, input, "webinarId", "webinar_id")
	case "webinarjam.list_registrants":
		if !webinarjamPresent(input, "webinarId") {
			return nil, contract.Errorf(contract.ErrInvalidInput, "webinarId is required.")
		}
		path = "/registrants"
		webinarjamSetForm(form, input,
			"webinarId", "webinar_id", "scheduleId", "schedule_id",
			"page", "page", "attendedLive", "attended_live",
			"attendedReplay", "attended_replay", "purchased", "purchased",
			"attendedLiveTimestamp", "attended_live_timestamp",
			"attendedReplayTimestamp", "attended_replay_timestamp",
			"dateRange", "date_range", "search", "search",
		)
	case "webinarjam.register_user":
		for _, key := range []string{"webinarId", "firstName", "email", "schedule"} {
			if !webinarjamPresent(input, key) {
				return nil, contract.Errorf(contract.ErrInvalidInput, "%s is required.", key)
			}
		}
		path = "/register"
		webinarjamSetForm(form, input,
			"webinarId", "webinar_id", "firstName", "first_name",
			"lastName", "last_name", "email", "email", "schedule", "schedule",
			"country", "country", "state", "state", "timezoneId", "timezone_id",
			"ipAddress", "ip_address", "phoneCountryCode", "phone_country_code",
			"phone", "phone", "twilioConsent", "twilio_consent",
		)
		if customFields, ok := input["customFields"].(map[string]any); ok {
			for key, value := range customFields {
				switch typed := value.(type) {
				case string, float64, int, bool:
					form.Set(key, webinarjamFormScalar(typed))
				case []any:
					if len(typed) > 0 && webinarjamCustomFieldArray(typed) {
						raw, _ := json.Marshal(typed)
						form.Set(key, string(raw))
					}
				}
			}
		}
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	form.Set(auth.BodyName, auth.BodyValue)

	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  http.MethodPost,
		URL:     strings.TrimRight(e.baseURL, "/") + path,
		Form:    form,
		Headers: map[string]string{"accept": "application/json"},
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	if status < 200 || status >= 300 {
		message := webinarjamMessage(raw)
		if message == "" {
			message = "WebinarJam request failed with HTTP " + strconv.Itoa(status)
		}
		return nil, providers.ProviderRedactError(providers.ProviderStatusError(status, message), secret)
	}
	payload, parseErr := providers.ProviderJSONValue(raw)
	if parseErr != nil {
		message := providers.ProviderRedactKey(strings.TrimSpace(string(raw)), secret)
		if message == "" {
			message = "WebinarJam response was not valid JSON."
		}
		return nil, providers.ProviderRedactError(contract.Errorf(contract.ErrProviderRequest, "%s", message), secret)
	}
	record, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "WebinarJam response was not a JSON object.")
	}
	if statusText := strings.ToLower(strings.TrimSpace(providers.ProviderStringValue(record["status"]))); statusText != "" &&
		statusText != "success" && statusText != "ok" {
		message := webinarjamMessage(raw)
		if message == "" {
			message = "WebinarJam request failed."
		}
		message = providers.ProviderRedactKey(message, secret)
		if strings.Contains(strings.ToLower(message), "api") {
			return nil, providers.ProviderRedactError(&contract.RuntimeError{
				Code: "provider_error", Status: http.StatusUnauthorized, Message: message,
			}, secret)
		}
		return nil, contract.Errorf(contract.ErrInvalidInput, "%s", message)
	}

	switch req.ActionID {
	case "webinarjam.list_webinars":
		return map[string]any{"webinars": webinarjamObjectArray(record, "webinars"), "raw": record}, nil
	case "webinarjam.get_webinar":
		return map[string]any{"webinar": webinarjamObjectFieldOrSelf(record, "webinar"), "raw": record}, nil
	case "webinarjam.list_registrants":
		return map[string]any{"registrants": webinarjamObjectArray(record, "registrants", "attendees", "users", "data"), "raw": record}, nil
	default:
		return map[string]any{"registration": webinarjamObjectFieldOrSelf(record, "user"), "raw": record}, nil
	}
}

func webinarjamPresent(input map[string]any, key string) bool {
	value, ok := input[key]
	if !ok || value == nil {
		return false
	}
	switch typed := value.(type) {
	case string:
		return strings.TrimSpace(typed) != ""
	case float64, int, bool:
		return true
	default:
		return false
	}
}

func webinarjamSetForm(form url.Values, input map[string]any, pairs ...string) {
	for i := 0; i+1 < len(pairs); i += 2 {
		value, ok := input[pairs[i]]
		if !ok || value == nil {
			continue
		}
		switch typed := value.(type) {
		case string:
			if typed != "" {
				form.Set(pairs[i+1], typed)
			}
		case float64, int, bool:
			form.Set(pairs[i+1], webinarjamFormScalar(typed))
		}
	}
}

func webinarjamFormScalar(value any) string {
	switch typed := value.(type) {
	case string:
		return typed
	case float64:
		return strconv.FormatFloat(typed, 'f', -1, 64)
	case int:
		return strconv.Itoa(typed)
	case bool:
		return strconv.FormatBool(typed)
	default:
		return providers.ProviderStringValue(value)
	}
}

func webinarjamCustomFieldArray(items []any) bool {
	for _, item := range items {
		switch item.(type) {
		case string, float64, int:
		default:
			return false
		}
	}
	return true
}

func webinarjamMessage(raw []byte) string {
	value, err := providers.ProviderJSONValue(raw)
	if err != nil {
		return strings.TrimSpace(string(raw))
	}
	if text, ok := value.(string); ok {
		return strings.TrimSpace(text)
	}
	record, ok := value.(map[string]any)
	if !ok {
		return ""
	}
	for _, key := range []string{"message", "error", "reason", "details"} {
		if text, ok := record[key].(string); ok && strings.TrimSpace(text) != "" {
			return strings.TrimSpace(text)
		}
	}
	return ""
}

func webinarjamObjectArray(record map[string]any, keys ...string) []any {
	for _, key := range keys {
		if items, ok := record[key].([]any); ok {
			return items
		}
	}
	if data, ok := record["data"].(map[string]any); ok {
		return webinarjamObjectArray(data, keys...)
	}
	return []any{}
}

func webinarjamObjectFieldOrSelf(record map[string]any, field string) any {
	if value, ok := record[field].(map[string]any); ok {
		return value
	}
	return record
}
