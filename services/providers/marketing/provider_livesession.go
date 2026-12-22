package marketing

import (
	"context"
	"math"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const (
	livesessionBaseURL      = "https://api.livesession.io/v1"
	livesessionSessionsPath = "/sessions"
)

// LivesessionExecutor implements the LiveSession session list action.
type LivesessionExecutor struct {
	Client  *http.Client
	BaseURL string
}

func NewLivesessionExecutor() *LivesessionExecutor {
	return &LivesessionExecutor{}
}

func (e *LivesessionExecutor) baseURL() string {
	if e.BaseURL != "" {
		return e.BaseURL
	}

	return livesessionBaseURL
}

func (e *LivesessionExecutor) client() *http.Client {
	if e.Client != nil {
		return e.Client
	}

	return http.DefaultClient
}

func (e *LivesessionExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	if req.ActionID != "livesession.list_sessions" {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	auth, err := providers.ResolveAPIKey(req.Credentials, "LiveSession", providers.APIKeyHeader("Authorization", "Bearer "))
	if err != nil {
		return nil, err
	}

	query, err := livesessionQuery(req.Input)
	if err != nil {
		return nil, err
	}

	raw, status, err := providers.DoProviderCall(ctx, e.client(), providers.ProviderCall{
		Method:  http.MethodGet,
		URL:     e.baseURL() + livesessionSessionsPath + query,
		Headers: map[string]string{auth.HeaderName: auth.HeaderValue},
	})
	if err != nil {
		return nil, err
	}

	payload, parseErr := livesessionPayload(raw)
	if status < 200 || status >= 300 {
		return nil, livesessionStatusError(status, livesessionErrorMessage(payload))
	}
	if parseErr != nil {
		return nil, parseErr
	}

	return livesessionNormalize(payload)
}

func livesessionQuery(input map[string]any) (string, error) {
	values := url.Values{}
	for _, name := range []string{"page", "size"} {
		number, present, err := providers.ProviderOptionalInt(input, name)
		if err != nil {
			return "", err
		}
		if present {
			values.Set(name, strconv.Itoa(number))
		}
	}
	for inputName, queryName := range map[string]string{
		"email":     "email",
		"visitorId": "visitor_id",
		"timezone":  "tz",
		"dateFrom":  "date_from",
		"dateTo":    "date_to",
	} {
		value, ok := input[inputName].(string)
		if ok && strings.TrimSpace(value) != "" {
			values.Set(queryName, value)
		}
	}

	if len(values) == 0 {
		return "", nil
	}

	return "?" + values.Encode(), nil
}

// livesessionPayload decodes JSON, keeping a plain-text body as a message map
// like the reference executor.
func livesessionPayload(raw []byte) (any, error) {
	text := strings.TrimSpace(string(raw))
	if text == "" {
		return map[string]any{}, nil
	}

	payload, err := providers.ProviderJSONValue(raw)
	if err != nil {
		return map[string]any{"message": text}, nil
	}

	return payload, nil
}

func livesessionNormalize(payload any) (map[string]any, error) {
	body, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "LiveSession returned an invalid session list payload.")
	}
	page, ok := body["page"].(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "LiveSession returned invalid pagination metadata.")
	}
	sessions, ok := body["sessions"].([]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "LiveSession returned invalid sessions.")
	}

	total, ok := livesessionNonNegative(body["total"])
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "LiveSession returned invalid total.")
	}
	pageNum, ok := livesessionInteger(page["num"])
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "LiveSession returned invalid page.num.")
	}
	pageSize, ok := livesessionInteger(page["size"])
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "LiveSession returned invalid page.size.")
	}

	normalized := make([]any, 0, len(sessions))
	for _, item := range sessions {
		session, ok := item.(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "LiveSession returned invalid sessions.")
		}
		record, err := livesessionSession(session)
		if err != nil {
			return nil, err
		}
		normalized = append(normalized, record)
	}

	return map[string]any{
		"total":    total,
		"page":     map[string]any{"num": pageNum, "size": pageSize},
		"sessions": normalized,
		"raw":      body,
	}, nil
}

func livesessionSession(value map[string]any) (map[string]any, error) {
	id, ok := value["id"].(string)
	if !ok || id == "" {
		return nil, contract.Errorf(contract.ErrProviderRequest, "LiveSession returned invalid session.id.")
	}
	var normalizedVisitor any
	if visitor := value["visitor"]; visitor != nil {
		object, ok := visitor.(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "LiveSession returned invalid nested object.")
		}
		normalizedVisitor = object
	}

	return map[string]any{
		"id":                id,
		"websiteId":         livesessionNullableString(value["website_id"]),
		"sessionUrl":        livesessionNullableString(value["session_url"]),
		"creationTimestamp": livesessionNullableInteger(value["creation_timestamp"]),
		"duration":          livesessionNullableInteger(value["duration"]),
		"device":            livesessionNullableString(value["device"]),
		"visitor":           normalizedVisitor,
		"raw":               value,
	}, nil
}

func livesessionNullableString(value any) any {
	if text, ok := value.(string); ok {
		return text
	}

	return nil
}

func livesessionNullableInteger(value any) any {
	if value == nil {
		return nil
	}
	if number, ok := livesessionInteger(value); ok {
		return number
	}

	return nil
}

func livesessionInteger(value any) (int, bool) {
	switch number := value.(type) {
	case int:
		return number, true
	case float64:
		if math.IsNaN(number) || math.IsInf(number, 0) || number != math.Trunc(number) {
			return 0, false
		}

		return int(number), true
	default:
		return 0, false
	}
}

func livesessionNonNegative(value any) (int, bool) {
	number, ok := livesessionInteger(value)
	if !ok || number < 0 {
		return 0, false
	}

	return number, true
}

func livesessionErrorMessage(payload any) string {
	body, ok := payload.(map[string]any)
	if !ok {
		return ""
	}
	if text, ok := body["error"].(string); ok && text != "" {
		return text
	}
	if nested, ok := body["error"].(map[string]any); ok {
		if text, ok := nested["message"].(string); ok && text != "" {
			return text
		}
	}
	if text, ok := body["message"].(string); ok {
		return text
	}

	return ""
}

func livesessionStatusError(status int, message string) error {
	if strings.TrimSpace(message) == "" {
		message = "LiveSession API request failed"
	}

	switch status {
	case http.StatusTooManyRequests:
		return providers.ProviderStatusError(status, message)
	case http.StatusBadRequest, http.StatusUnprocessableEntity:
		return providers.ProviderStatusError(http.StatusBadRequest, message)
	case http.StatusNotFound:
		return providers.ProviderStatusError(http.StatusNotFound, message)
	default:
		return providers.ProviderStatusError(status, message)
	}
}
