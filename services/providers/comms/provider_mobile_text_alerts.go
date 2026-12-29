package comms

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const mobileTextAlertsAPIBaseURL = "https://api.mobile-text-alerts.com/v3"

var mobileTextAlertsMutationFields = []string{
	"firstName", "lastName", "email", "number", "e164Number", "groupIds", "subscriberFields",
}

type mobileTextAlertsExecutor struct {
	client  *http.Client
	baseURL string
}

func NewMobileTextAlertsExecutor() *mobileTextAlertsExecutor {
	return &mobileTextAlertsExecutor{client: http.DefaultClient, baseURL: mobileTextAlertsAPIBaseURL}
}

func (e *mobileTextAlertsExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Mobile Text Alerts", providers.APIKeyHeader("Authorization", "Bearer "))
	if err != nil {
		return nil, err
	}

	method, path, body, err := mobileTextAlertsBuildRequest(req.ActionID, req.Input)
	if err != nil {
		return nil, err
	}

	query := url.Values{}
	for _, key := range []string{"page", "pageSize", "query", "sortBy", "sortDirection", "allSubscribers"} {
		if value := mobileTextAlertsQueryValue(req.Input[key]); value != "" {
			query.Set(key, value)
		}
	}
	requestURL := e.baseURL + path
	if len(query) > 0 {
		requestURL += "?" + query.Encode()
	}
	call := providers.ProviderCall{
		Method:  method,
		URL:     requestURL,
		Headers: map[string]string{auth.HeaderName: auth.HeaderValue},
	}
	if body != nil {
		call.Body = body
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, call)
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	payload, err := providers.ProviderJSONValue(raw)
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	if status < 200 || status >= 300 {
		return nil, providers.ProviderRedactError(providers.ProviderStatusError(status, mobileTextAlertsErrorMessage(payload)), secret)
	}

	return payload, nil
}

func mobileTextAlertsBuildRequest(action string, input map[string]any) (string, string, map[string]any, error) {
	switch action {
	case "mobile_text_alerts.list_subscribers":
		return http.MethodGet, "/subscribers", nil, nil
	case "mobile_text_alerts.create_subscriber":
		return http.MethodPost, "/subscribers", mobileTextAlertsPickBody(input), nil
	case "mobile_text_alerts.get_subscriber", "mobile_text_alerts.update_subscriber", "mobile_text_alerts.delete_subscriber":
		id, err := providers.ProviderInputString(input, "subscriberId")
		if err != nil {
			return "", "", nil, err
		}
		path := "/subscribers/" + providers.JSEncode(id)
		switch action {
		case "mobile_text_alerts.get_subscriber":
			return http.MethodGet, path, nil, nil
		case "mobile_text_alerts.update_subscriber":
			return http.MethodPatch, path, mobileTextAlertsPickBody(input), nil
		default:
			return http.MethodDelete, path, nil, nil
		}
	default:
		return "", "", nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", action)
	}
}

func mobileTextAlertsPickBody(input map[string]any) map[string]any {
	body := map[string]any{}
	for _, field := range mobileTextAlertsMutationFields {
		if value, ok := input[field]; ok && value != nil {
			body[field] = value
		}
	}

	return body
}

func mobileTextAlertsQueryValue(value any) string {
	switch typed := value.(type) {
	case string:
		return strings.TrimSpace(typed)
	case bool:
		if typed {
			return "true"
		}
		return "false"
	case int:
		return strconv.Itoa(typed)
	case float64:
		return strconv.FormatFloat(typed, 'f', -1, 64)
	default:
		return ""
	}
}

func mobileTextAlertsErrorMessage(payload any) string {
	if object, ok := payload.(map[string]any); ok {
		if message, ok := object["message"].(string); ok && strings.TrimSpace(message) != "" {
			return strings.TrimSpace(message)
		}
	}

	return ""
}
