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
	callpageAPIBaseURL           = "https://core.callpage.io"
	callpageCallsHistoryPath     = "/api/v3/external/calls/history"
	callpageGetCallPathPrefix    = "/api/v3/external/calls/"
	callpageUsersPath            = "/api/v1/external/users/all"
	callpageGetUserPath          = "/api/v1/external/users/get"
	callpageWidgetsPath          = "/api/v1/external/widgets/all"
	callpageGetWidgetPath        = "/api/v1/external/widgets/get"
	callpageCreateWidgetCallPath = "/api/v1/external/widgets/call"
)

type callpageExecutor struct {
	client  *http.Client
	baseURL string
}

func NewCallpageExecutor() *callpageExecutor {
	return &callpageExecutor{client: http.DefaultClient, baseURL: callpageAPIBaseURL}
}

func (e *callpageExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	switch req.ActionID {
	case "callpage.list_calls":
		target := e.endpoint(callpageCallsHistoryPath)
		query := target.Query()
		if flag, ok := req.Input["display_hidden"].(bool); ok {
			if flag {
				query.Set("display_hidden", "1")
			} else {
				query.Set("display_hidden", "0")
			}
		}
		callpageAppendIntArray(query, "call_id[]", req.Input["call_ids"])
		callpageAppendString(query, "phone_number", req.Input["phone_number"])
		callpageAppendIntArray(query, "user_ids[]", req.Input["user_ids"])
		callpageAppendStringArray(query, "statuses[]", req.Input["statuses"])
		callpageAppendIntArray(query, "tag_ids[]", req.Input["tag_ids"])
		callpageAppendInt(query, "date_from", req.Input["date_from"])
		callpageAppendInt(query, "date_to", req.Input["date_to"])
		callpageAppendIntArray(query, "widget_ids[]", req.Input["widget_ids"])
		callpageAppendInt(query, "limit", req.Input["limit"])
		callpageAppendInt(query, "offset", req.Input["offset"])
		callpageAppendString(query, "url", req.Input["url"])
		callpageAppendIntArray(query, "incoming_number_ids[]", req.Input["incoming_number_ids"])
		target.RawQuery = query.Encode()

		payload, err := e.request(ctx, req.Credentials, http.MethodGet, target.String(), nil)
		if err != nil {
			return nil, err
		}

		return map[string]any{
			"calls":      callpageArrayOrEmpty(payload["data"]),
			"pagination": callpageRecordOrNil(payload["meta"]),
		}, nil
	case "callpage.get_call":
		id, err := callpageRequiredPositiveInt(req.Input, "call_id")
		if err != nil {
			return nil, err
		}
		payload, err := e.request(ctx, req.Credentials, http.MethodGet, e.endpoint(callpageGetCallPathPrefix+strconv.Itoa(id)).String(), nil)
		if err != nil {
			return nil, err
		}
		call, err := callpageObject(payload["data"], "CallPage call payload")
		if err != nil {
			return nil, err
		}

		return map[string]any{"call": call}, nil
	case "callpage.list_users":
		target := e.endpoint(callpageUsersPath)
		query := target.Query()
		callpageAppendInt(query, "offset", req.Input["offset"])
		callpageAppendInt(query, "limit", req.Input["limit"])
		target.RawQuery = query.Encode()

		payload, err := e.request(ctx, req.Credentials, http.MethodGet, target.String(), nil)
		if err != nil {
			return nil, err
		}

		return map[string]any{
			"users":      callpageArrayOrEmpty(payload["data"]),
			"pagination": callpageRecordOrNil(payload["meta"]),
		}, nil
	case "callpage.get_user":
		if err := callpageValidateUserLookup(req.Input); err != nil {
			return nil, err
		}
		target := e.endpoint(callpageGetUserPath)
		query := target.Query()
		callpageAppendInt(query, "id", req.Input["id"])
		callpageAppendString(query, "email", req.Input["email"])
		target.RawQuery = query.Encode()

		payload, err := e.request(ctx, req.Credentials, http.MethodGet, target.String(), nil)
		if err != nil {
			return nil, err
		}
		user, err := callpageObject(payload["data"], "CallPage user payload")
		if err != nil {
			return nil, err
		}

		return map[string]any{"user": user}, nil
	case "callpage.list_widgets":
		target := e.endpoint(callpageWidgetsPath)
		query := target.Query()
		callpageAppendInt(query, "offset", req.Input["offset"])
		callpageAppendInt(query, "limit", req.Input["limit"])
		target.RawQuery = query.Encode()

		payload, err := e.request(ctx, req.Credentials, http.MethodGet, target.String(), nil)
		if err != nil {
			return nil, err
		}

		return map[string]any{
			"widgets":    callpageArrayOrEmpty(payload["data"]),
			"pagination": callpageRecordOrNil(payload["meta"]),
		}, nil
	case "callpage.get_widget":
		target := e.endpoint(callpageGetWidgetPath)
		query := target.Query()
		callpageAppendInt(query, "widget_id", req.Input["widget_id"])
		target.RawQuery = query.Encode()

		payload, err := e.request(ctx, req.Credentials, http.MethodGet, target.String(), nil)
		if err != nil {
			return nil, err
		}
		widget, err := callpageObject(payload["data"], "CallPage widget payload")
		if err != nil {
			return nil, err
		}

		return map[string]any{"widget": widget}, nil
	case "callpage.create_widget_call":
		if err := callpageValidateWidgetCall(req.Input); err != nil {
			return nil, err
		}
		id, err := callpageRequiredPositiveInt(req.Input, "widget_id")
		if err != nil {
			return nil, err
		}
		tel, err := callpageRequiredString(req.Input, "tel")
		if err != nil {
			return nil, err
		}
		body := map[string]any{"id": id, "tel": tel}
		if value, ok, err := providers.ProviderOptionalInt(req.Input, "department_id"); err == nil && ok {
			body["department_id"] = value
		}
		if value, ok, err := providers.ProviderOptionalInt(req.Input, "manager_id"); err == nil && ok {
			body["manager_id"] = value
		}
		payload, err := e.request(ctx, req.Credentials, http.MethodPost, e.endpoint(callpageCreateWidgetCallPath).String(), body)
		if err != nil {
			return nil, err
		}
		data, err := callpageObject(payload["data"], "CallPage widget call payload")
		if err != nil {
			return nil, err
		}
		callRequestID, ok := callpageInteger(data["id"])
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "CallPage widget call response did not include id.")
		}

		return map[string]any{"call_request_id": callRequestID}, nil
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
}

func (e *callpageExecutor) endpoint(path string) *url.URL {
	target, _ := url.Parse(strings.TrimRight(e.baseURL, "/") + path)

	return target
}

func (e *callpageExecutor) request(ctx context.Context, credentials, method, target string, body map[string]any) (map[string]any, error) {
	auth, secret, err := providers.ResolveAPIKeySecret(credentials, "CallPage", providers.APIKeyHeader("Authorization", ""))
	if err != nil {
		return nil, err
	}
	call := providers.ProviderCall{
		Method:  method,
		URL:     target,
		Headers: map[string]string{auth.HeaderName: auth.HeaderValue},
	}
	if body != nil {
		call.Body = body
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, call)
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}

	payload := callpagePayload(raw)
	record, isRecord := payload.(map[string]any)
	hasError := false
	providerCode := 0
	if isRecord {
		hasError, _ = record["hasError"].(bool)
		providerCode, _ = callpageInteger(record["errorCode"])
	}

	if status < 200 || status >= 300 || hasError {
		message := callpageMessage(payload)
		if message == "" {
			message = http.StatusText(status)
		}
		if message == "" {
			message = "CallPage request failed"
		}
		message = providers.ProviderRedactKey(message, secret)

		normalized := status
		if normalized == 0 {
			normalized = providerCode
		}
		if normalized == 0 {
			normalized = http.StatusInternalServerError
		}
		switch normalized {
		case http.StatusBadRequest, http.StatusNotFound, http.StatusUnprocessableEntity:
			return nil, providers.ProviderStatusError(http.StatusBadRequest, message)
		default:
			return nil, providers.ProviderStatusError(normalized, message)
		}
	}

	if !isRecord {
		return nil, contract.Errorf(contract.ErrProviderRequest, "CallPage returned an invalid response envelope.")
	}

	return record, nil
}

func callpagePayload(raw []byte) any {
	if strings.TrimSpace(string(raw)) == "" {
		return nil
	}

	var payload any
	if err := json.Unmarshal(raw, &payload); err != nil {
		return string(raw)
	}

	return payload
}

func callpageMessage(payload any) string {
	if text, ok := payload.(string); ok && strings.TrimSpace(text) != "" {
		return strings.TrimSpace(text)
	}
	record, ok := payload.(map[string]any)
	if !ok {
		return ""
	}
	if message, ok := record["message"].(string); ok {
		return strings.TrimSpace(message)
	}

	return ""
}

func callpageInteger(value any) (int, bool) {
	number, ok, err := providers.ProviderOptionalInt(map[string]any{"value": value}, "value")
	if err != nil || !ok {
		return 0, false
	}

	return number, true
}

func callpageObject(value any, label string) (map[string]any, error) {
	record, ok := value.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "%s is missing.", label)
	}

	return record, nil
}

func callpageArrayOrEmpty(value any) []any {
	if items, ok := value.([]any); ok {
		return items
	}

	return []any{}
}

func callpageRecordOrNil(value any) any {
	if record, ok := value.(map[string]any); ok {
		return record
	}

	return nil
}

func callpageAppendString(query url.Values, key string, value any) {
	text, ok := value.(string)
	if !ok {
		return
	}
	if trimmed := strings.TrimSpace(text); trimmed != "" {
		query.Set(key, trimmed)
	}
}

func callpageAppendInt(query url.Values, key string, value any) {
	if number, ok := callpageInteger(value); ok {
		query.Set(key, strconv.Itoa(number))
	}
}

func callpageAppendIntArray(query url.Values, key string, value any) {
	items, ok := value.([]any)
	if !ok {
		return
	}
	for _, item := range items {
		if number, ok := callpageInteger(item); ok {
			query.Add(key, strconv.Itoa(number))
		}
	}
}

func callpageAppendStringArray(query url.Values, key string, value any) {
	items, ok := value.([]any)
	if !ok {
		return
	}
	for _, item := range items {
		text, ok := item.(string)
		if !ok {
			continue
		}
		if trimmed := strings.TrimSpace(text); trimmed != "" {
			query.Add(key, trimmed)
		}
	}
}

func callpageRequiredPositiveInt(input map[string]any, name string) (int, error) {
	value, ok, err := providers.ProviderOptionalInt(input, name)
	if err != nil {
		return 0, err
	}
	if !ok || value <= 0 {
		return 0, contract.Errorf(contract.ErrInvalidInput, "%s must be a positive integer.", name)
	}

	return value, nil
}

func callpageRequiredString(input map[string]any, name string) (string, error) {
	value := strings.TrimSpace(providers.ProviderOptionalString(input, name))
	if value == "" {
		return "", contract.Errorf(contract.ErrInvalidInput, "%s is required.", name)
	}

	return value, nil
}

func callpageValidateUserLookup(input map[string]any) error {
	id, hasID := input["id"]
	email, hasEmail := input["email"]
	hasID = hasID && id != nil
	hasEmail = hasEmail && email != nil
	if !hasID && !hasEmail {
		return contract.Errorf(contract.ErrInvalidInput, "Either id or email is required.")
	}
	if hasID && hasEmail {
		return contract.Errorf(contract.ErrInvalidInput, "Provide either id or email, not both.")
	}

	return nil
}

func callpageValidateWidgetCall(input map[string]any) error {
	department, hasDepartment := input["department_id"]
	manager, hasManager := input["manager_id"]
	hasDepartment = hasDepartment && department != nil
	hasManager = hasManager && manager != nil
	if hasDepartment && hasManager {
		return contract.Errorf(contract.ErrInvalidInput, "department_id and manager_id cannot be used together.")
	}

	return nil
}

type callpageProxy struct {
	executor *callpageExecutor
}

func NewCallpageProxy() *callpageProxy {
	return &callpageProxy{executor: NewCallpageExecutor()}
}

// Proxy forwards a caller request to CallPage with the raw API token.
func (p *callpageProxy) Proxy(ctx context.Context, req contract.ProxyRequest) (*contract.ProxyResponse, error) {
	_, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "CallPage", providers.APIKeyHeader("Authorization", ""))
	if err != nil {
		return nil, err
	}
	forwarded, err := json.Marshal(map[string]string{"baseUrl": p.executor.baseURL, "apiKey": secret})
	if err != nil {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The CallPage Connection credential is invalid.")
	}
	req.Credentials = string(forwarded)
	forward := &providers.HTTPProxyExecutor{
		MaxResponseBytes: contract.DefaultProxyMaxResponseBytes,
		Authorize: func(apiKey string) (string, string) {
			return "Authorization", apiKey
		},
	}

	return forward.Proxy(ctx, req)
}
