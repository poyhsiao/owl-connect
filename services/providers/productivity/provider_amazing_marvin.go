package productivity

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

const amazingMarvinBaseURL = "https://serv.amazingmarvin.com/api"

// amazingMarvinExecutor implements the Amazing Marvin item and list actions.
type amazingMarvinExecutor struct {
	client  *http.Client
	baseURL string
}

func NewAmazingMarvinExecutor() *amazingMarvinExecutor {
	return &amazingMarvinExecutor{client: http.DefaultClient, baseURL: amazingMarvinBaseURL}
}

func (e *amazingMarvinExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Amazing Marvin", providers.APIKeyHeader("X-API-Token", ""))
	if err != nil {
		return nil, err
	}
	endpoint, method, list, err := amazingMarvinAction(req.ActionID)
	if err != nil {
		return nil, err
	}

	headers := map[string]string{auth.HeaderName: auth.HeaderValue}
	if value, ok := req.Input["autoComplete"]; ok {
		headers["X-Auto-Complete"] = amazingMarvinString(value)
	}
	target := strings.TrimRight(e.baseURL, "/") + endpoint
	body := make(map[string]any, len(req.Input))
	for key, value := range req.Input {
		if key != "autoComplete" {
			body[key] = value
		}
	}
	var responseHeader http.Header
	call := providers.ProviderCall{Method: method, URL: target, Headers: headers, ResponseHeader: &responseHeader}
	if method == http.MethodGet {
		query := url.Values{}
		for key, value := range body {
			query.Set(key, amazingMarvinString(value))
		}
		if len(query) > 0 {
			call.URL = target + "?" + query.Encode()
		}
	} else {
		call.Body = body
	}

	raw, status, err := providers.DoProviderCall(ctx, e.client, call)
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	payload, parsed := amazingMarvinPayload(raw)
	if status >= 200 && status < 300 && !parsed && (method == http.MethodGet || strings.Contains(responseHeader.Get("content-type"), "json")) {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Amazing Marvin returned invalid JSON")
	}
	if status < 200 || status >= 300 {
		return nil, providers.ProviderStatusError(status, providers.ProviderRedactKey(amazingMarvinErrorMessage(payload, status), secret))
	}
	if list {
		items, ok := payload.([]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Amazing Marvin returned an invalid item list")
		}

		return map[string]any{"items": items}, nil
	}

	return map[string]any{"result": payload}, nil
}

func amazingMarvinAction(actionID string) (endpoint, method string, list bool, err error) {
	switch actionID {
	case "amazing_marvin.create_task":
		return "/addTask", http.MethodPost, false, nil
	case "amazing_marvin.create_project":
		return "/addProject", http.MethodPost, false, nil
	case "amazing_marvin.complete_task":
		return "/markDone", http.MethodPost, false, nil
	case "amazing_marvin.list_today_items":
		return "/todayItems", http.MethodGet, true, nil
	case "amazing_marvin.list_done_items":
		return "/doneItems", http.MethodGet, true, nil
	case "amazing_marvin.list_due_items":
		return "/dueItems", http.MethodGet, true, nil
	case "amazing_marvin.list_children":
		return "/children", http.MethodGet, true, nil
	case "amazing_marvin.list_categories":
		return "/categories", http.MethodGet, true, nil
	case "amazing_marvin.list_labels":
		return "/labels", http.MethodGet, true, nil
	default:
		return "", "", false, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", actionID)
	}
}

// amazingMarvinPayload keeps the reference's leniency: a text body is returned
// as text unless a successful GET or a JSON content type promised JSON.
func amazingMarvinPayload(raw []byte) (any, bool) {
	text := strings.TrimSpace(string(raw))
	if text == "" {
		return nil, true
	}
	var payload any
	if err := json.Unmarshal(raw, &payload); err != nil {
		return text, false
	}

	return payload, true
}

func amazingMarvinErrorMessage(payload any, status int) string {
	message := ""
	if record, ok := payload.(map[string]any); ok {
		for _, key := range []string{"message", "error"} {
			if text, ok := record[key].(string); ok {
				message = text
				break
			}
		}
	}
	if message == "" {
		if text, ok := payload.(string); ok {
			message = text
		}
	}
	if message != "" {
		return "Amazing Marvin: " + message
	}

	return "Amazing Marvin request failed (" + strconv.Itoa(status) + ")"
}

// amazingMarvinString mirrors JavaScript's String() for the scalar and array
// values that reach query parameters.
func amazingMarvinString(value any) string {
	switch typed := value.(type) {
	case nil:
		return "null"
	case string:
		return typed
	case []any:
		parts := make([]string, 0, len(typed))
		for _, item := range typed {
			parts = append(parts, amazingMarvinString(item))
		}

		return strings.Join(parts, ",")
	case map[string]any:
		return "[object Object]"
	default:
		return providers.ProviderStringValue(typed)
	}
}
