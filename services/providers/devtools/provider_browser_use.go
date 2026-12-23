package devtools

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const browserUseBaseURL = "https://api.browser-use.com/api/v3"

type browserUseExecutor struct {
	client  *http.Client
	baseURL string
}

func NewBrowserUseExecutor() *browserUseExecutor {
	return &browserUseExecutor{client: http.DefaultClient, baseURL: browserUseBaseURL}
}

func (e *browserUseExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	switch req.ActionID {
	case "browser_use.run_task", "browser_use.get_session", "browser_use.list_sessions",
		"browser_use.list_session_messages", "browser_use.stop_session", "browser_use.get_billing_account":
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	auth, err := providers.ResolveAPIKey(req.Credentials, "Browser Use", providers.APIKeyHeader("X-Browser-Use-API-Key", ""))
	if err != nil {
		return nil, err
	}

	switch req.ActionID {
	case "browser_use.run_task":
		return e.runTask(ctx, req.Input, auth)
	case "browser_use.get_session":
		return e.getSession(ctx, req.Input, auth)
	case "browser_use.list_sessions":
		return e.listSessions(ctx, req.Input, auth)
	case "browser_use.list_session_messages":
		return e.listSessionMessages(ctx, req.Input, auth)
	case "browser_use.stop_session":
		return e.stopSession(ctx, req.Input, auth)
	default:
		return e.getBillingAccount(ctx, auth)
	}
}

func (e *browserUseExecutor) runTask(ctx context.Context, input map[string]any, auth providers.APIKeyAuth) (any, error) {
	task, err := browserUseRequiredString(input["task"], "task")
	if err != nil {
		return nil, err
	}
	body := make(map[string]any, len(input)+1)
	for key, value := range input {
		body[key] = value
	}
	body["task"] = task

	session, err := e.request(ctx, auth, browserUseRequest{method: http.MethodPost, path: "/sessions", body: body})
	if err != nil {
		return nil, err
	}
	record, err := browserUseRecord(session)
	if err != nil {
		return nil, err
	}
	sessionID, ok := record["id"].(string)
	if !ok || strings.TrimSpace(sessionID) == "" {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Browser Use session response is missing id")
	}

	return map[string]any{"session": session, "sessionId": sessionID}, nil
}

func (e *browserUseExecutor) getSession(ctx context.Context, input map[string]any, auth providers.APIKeyAuth) (any, error) {
	sessionID, err := browserUseRequiredString(input["sessionId"], "sessionId")
	if err != nil {
		return nil, err
	}
	session, err := e.request(ctx, auth, browserUseRequest{method: http.MethodGet, path: "/sessions/" + url.PathEscape(sessionID)})
	if err != nil {
		return nil, err
	}

	return map[string]any{"session": session}, nil
}

func (e *browserUseExecutor) listSessions(ctx context.Context, input map[string]any, auth providers.APIKeyAuth) (any, error) {
	query := url.Values{}
	if value, ok, err := providers.ProviderOptionalInt(input, "page"); err != nil {
		return nil, err
	} else if ok {
		query.Set("page", strconv.Itoa(value))
	}
	if value, ok, err := providers.ProviderOptionalInt(input, "pageSize"); err != nil {
		return nil, err
	} else if ok {
		query.Set("page_size", strconv.Itoa(value))
	}

	return e.request(ctx, auth, browserUseRequest{method: http.MethodGet, path: "/sessions", query: query})
}

func (e *browserUseExecutor) listSessionMessages(ctx context.Context, input map[string]any, auth providers.APIKeyAuth) (any, error) {
	sessionID, err := browserUseRequiredString(input["sessionId"], "sessionId")
	if err != nil {
		return nil, err
	}
	query := url.Values{}
	for _, name := range []string{"after", "before"} {
		if value := providers.ProviderOptionalString(input, name); value != "" {
			query.Set(name, value)
		}
	}
	if value, ok, err := providers.ProviderOptionalInt(input, "limit"); err != nil {
		return nil, err
	} else if ok {
		query.Set("limit", strconv.Itoa(value))
	}

	return e.request(ctx, auth, browserUseRequest{
		method: http.MethodGet,
		path:   "/sessions/" + url.PathEscape(sessionID) + "/messages",
		query:  query,
	})
}

func (e *browserUseExecutor) stopSession(ctx context.Context, input map[string]any, auth providers.APIKeyAuth) (any, error) {
	sessionID, err := browserUseRequiredString(input["sessionId"], "sessionId")
	if err != nil {
		return nil, err
	}
	body := map[string]any{}
	if strategy := providers.ProviderOptionalString(input, "strategy"); strategy != "" {
		body["strategy"] = strategy
	}

	session, err := e.request(ctx, auth, browserUseRequest{
		method: http.MethodPost,
		path:   "/sessions/" + url.PathEscape(sessionID) + "/stop",
		body:   body,
	})
	if err != nil {
		return nil, err
	}

	return map[string]any{"session": session}, nil
}

func (e *browserUseExecutor) getBillingAccount(ctx context.Context, auth providers.APIKeyAuth) (any, error) {
	account, err := e.request(ctx, auth, browserUseRequest{method: http.MethodGet, path: "/billing/account"})
	if err != nil {
		return nil, err
	}

	return map[string]any{"account": account}, nil
}

type browserUseRequest struct {
	method string
	path   string
	query  url.Values
	body   any
}

func (e *browserUseExecutor) request(ctx context.Context, auth providers.APIKeyAuth, request browserUseRequest) (any, error) {
	target := e.baseURL + request.path
	if len(request.query) > 0 {
		target += "?" + request.query.Encode()
	}
	call := providers.ProviderCall{
		Method: request.method,
		URL:    target,
		Headers: map[string]string{
			auth.HeaderName: auth.HeaderValue,
			"accept":        "application/json",
			"content-type":  "application/json",
			"user-agent":    providers.ProviderUserAgent,
		},
	}
	if request.body != nil {
		call.Body = request.body
	}

	raw, status, err := providers.DoProviderCall(ctx, e.client, call)
	if err != nil {
		return nil, providers.ProviderRedactError(err, auth.HeaderValue)
	}
	payload, err := providers.ProviderJSONValue(raw)
	if err != nil {
		return nil, err
	}
	if payload == nil {
		payload = map[string]any{}
	}
	if status < 200 || status >= 300 {
		return nil, providers.ProviderRedactError(browserUseError(status, payload), auth.HeaderValue)
	}

	return payload, nil
}

func browserUseError(status int, payload any) error {
	message := browserUseErrorMessage(payload)
	if message == "" {
		message = "Browser Use request failed with status " + strconv.Itoa(status)
	}
	switch {
	case status == http.StatusTooManyRequests:
		return providers.ProviderStatusError(http.StatusTooManyRequests, message)
	case status == http.StatusUnauthorized:
		return providers.ProviderStatusError(http.StatusUnauthorized, message)
	case status >= 500 || status < 400:
		return providers.ProviderStatusError(http.StatusBadGateway, message)
	default:
		return providers.ProviderStatusError(status, message)
	}
}

func browserUseErrorMessage(payload any) string {
	record, ok := payload.(map[string]any)
	if !ok {
		return ""
	}
	switch detail := record["detail"].(type) {
	case string:
		return detail
	case []any:
		if len(detail) > 0 {
			if item, ok := detail[0].(map[string]any); ok {
				if message, ok := item["msg"].(string); ok {
					return message
				}
			}
		}
	case map[string]any:
		if message, ok := detail["message"].(string); ok {
			return message
		}
	}
	for _, name := range []string{"message", "error"} {
		if message, ok := record[name].(string); ok && message != "" {
			return message
		}
	}

	return ""
}

func browserUseRecord(value any) (map[string]any, error) {
	record, ok := value.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Browser Use returned an invalid JSON object")
	}

	return record, nil
}

func browserUseRequiredString(value any, fieldName string) (string, error) {
	text, ok := value.(string)
	text = strings.TrimSpace(text)
	if !ok || text == "" {
		return "", contract.Errorf(contract.ErrInvalidInput, "%s is required.", fieldName)
	}

	return text, nil
}
