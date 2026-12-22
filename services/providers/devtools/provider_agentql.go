package devtools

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

const agentqlBaseURL = "https://api.agentql.com"

// agentqlExecutor implements AgentQL query, usage and Tetra browser actions.
type agentqlExecutor struct {
	client  *http.Client
	baseURL string
}

func NewAgentqlExecutor() *agentqlExecutor {
	return &agentqlExecutor{client: http.DefaultClient, baseURL: agentqlBaseURL}
}

func (e *agentqlExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	switch req.ActionID {
	case "agentql.query_data", "agentql.get_usage", "agentql.create_browser_session", "agentql.list_session_usage":
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	auth, err := providers.ResolveAPIKey(req.Credentials, "AgentQL", providers.APIKeyHeader("x-api-key", ""))
	if err != nil {
		return nil, err
	}

	switch req.ActionID {
	case "agentql.query_data":
		return e.queryData(ctx, req, auth)
	case "agentql.get_usage":
		return e.request(ctx, auth, http.MethodGet, "/v1/usage", nil, nil, 0)
	case "agentql.create_browser_session":
		return e.createBrowserSession(ctx, req, auth)
	default:
		return e.listSessionUsage(ctx, req, auth)
	}
}

func (e *agentqlExecutor) queryData(ctx context.Context, req contract.ExecuteRequest, auth providers.APIKeyAuth) (any, error) {
	target := agentqlOptionalString(req.Input, "url")
	html := agentqlOptionalString(req.Input, "html")
	query := agentqlOptionalString(req.Input, "query")
	prompt := agentqlOptionalString(req.Input, "prompt")

	if target == "" && html == "" {
		return nil, contract.Errorf(contract.ErrInvalidInput, "url or html is required.")
	}
	if query == "" && prompt == "" {
		return nil, contract.Errorf(contract.ErrInvalidInput, "query or prompt is required.")
	}

	params, err := agentqlQueryParams(req.Input["params"])
	if err != nil {
		return nil, err
	}
	body := map[string]any{}
	agentqlPut(&body, "query", query)
	agentqlPut(&body, "prompt", prompt)
	agentqlPut(&body, "url", target)
	agentqlPut(&body, "html", html)
	if params != nil {
		body["params"] = params
	}

	return e.request(ctx, auth, http.MethodPost, "/v1/query-data", nil, body, 0)
}

func (e *agentqlExecutor) createBrowserSession(ctx context.Context, req contract.ExecuteRequest, auth providers.APIKeyAuth) (any, error) {
	proxy, err := agentqlProxy(req.Input["proxy"])
	if err != nil {
		return nil, err
	}
	body := map[string]any{}
	for _, name := range []string{"browser_ua_preset", "browser_profile", "shutdown_mode", "sub_user_id"} {
		agentqlPut(&body, name, agentqlOptionalString(req.Input, name))
	}
	if value, ok, err := providers.ProviderOptionalInt(req.Input, "inactivity_timeout_seconds"); err != nil {
		return nil, err
	} else if ok {
		body["inactivity_timeout_seconds"] = value
	}
	if proxy != nil {
		body["proxy"] = proxy
	}
	if branding, ok := req.Input["branding"].(bool); ok {
		body["branding"] = branding
	}

	return e.request(ctx, auth, http.MethodPost, "/v1/tetra/sessions", nil, body, http.StatusCreated)
}

func (e *agentqlExecutor) listSessionUsage(ctx context.Context, req contract.ExecuteRequest, auth providers.APIKeyAuth) (any, error) {
	query := url.Values{}
	for _, name := range []string{"sub_user_id", "session_id", "start_after", "end_before", "updated_after", "updated_before", "status"} {
		if value := agentqlOptionalString(req.Input, name); value != "" {
			query.Set(name, value)
		}
	}
	for _, name := range []string{"limit", "page"} {
		if value, ok, err := providers.ProviderOptionalInt(req.Input, name); err != nil {
			return nil, err
		} else if ok {
			query.Set(name, strconv.Itoa(value))
		}
	}

	return e.request(ctx, auth, http.MethodGet, "/v1/tetra/usage", query, nil, 0)
}

func (e *agentqlExecutor) request(ctx context.Context, auth providers.APIKeyAuth, method, path string, query url.Values, body any, expectedStatus int) (any, error) {
	target := e.baseURL + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	headers := map[string]string{
		auth.HeaderName: auth.HeaderValue,
		"accept":        "application/json",
	}
	if method == http.MethodPost {
		headers["content-type"] = "application/json"
		headers["x-tf-request-origin"] = "rest-api-data"
	}

	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  method,
		URL:     target,
		Body:    body,
		Headers: headers,
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, auth.HeaderValue)
	}

	payload, err := providers.ProviderJSONValue(raw)
	if err != nil {
		payload = string(raw)
	}
	failed := status < 200 || status >= 300
	if expectedStatus != 0 {
		failed = status != expectedStatus
	}
	if failed {
		message := agentqlErrorMessage(payload)
		if message == "" {
			message = http.StatusText(status)
		}
		if message == "" {
			message = "agentql request failed"
		}
		return nil, providers.ProviderStatusError(status, providers.ProviderRedactKey(message, auth.HeaderValue))
	}

	return payload, nil
}

func agentqlQueryParams(value any) (map[string]any, error) {
	params, ok := value.(map[string]any)
	if !ok {
		return nil, nil
	}
	proxy, err := agentqlProxy(params["proxy"])
	if err != nil {
		return nil, err
	}
	normalized := map[string]any{}
	for _, name := range []string{"mode", "browser_profile"} {
		agentqlPut(&normalized, name, agentqlString(params[name]))
	}
	if waitFor, ok := agentqlInteger(params["wait_for"]); ok {
		normalized["wait_for"] = waitFor
	}
	for _, name := range []string{"is_scroll_to_bottom_enabled", "is_screenshot_enabled"} {
		if flag, ok := params[name].(bool); ok {
			normalized[name] = flag
		}
	}
	if proxy != nil {
		normalized["proxy"] = proxy
	}

	return normalized, nil
}

func agentqlProxy(value any) (map[string]any, error) {
	proxy, ok := value.(map[string]any)
	if !ok {
		return nil, nil
	}
	proxyType := agentqlString(proxy["type"])
	proxyURL := agentqlString(proxy["url"])
	if proxyType == "custom" && proxyURL == "" {
		return nil, contract.Errorf(contract.ErrInvalidInput, "url is required when proxy type is custom.")
	}
	normalized := map[string]any{}
	agentqlPut(&normalized, "type", proxyType)
	agentqlPut(&normalized, "country_code", strings.ToUpper(agentqlString(proxy["country_code"])))
	agentqlPut(&normalized, "url", proxyURL)
	agentqlPut(&normalized, "username", agentqlString(proxy["username"]))
	agentqlPut(&normalized, "password", agentqlString(proxy["password"]))

	return normalized, nil
}

func agentqlOptionalString(input map[string]any, name string) string {
	return agentqlString(input[name])
}

func agentqlString(value any) string {
	text, ok := value.(string)
	if !ok {
		return ""
	}

	return strings.TrimSpace(text)
}

func agentqlInteger(value any) (int, bool) {
	switch number := value.(type) {
	case float64:
		if number == float64(int(number)) {
			return int(number), true
		}
	case int:
		return number, true
	case json.Number:
		if parsed, err := number.Int64(); err == nil {
			return int(parsed), true
		}
	}

	return 0, false
}

func agentqlPut(body *map[string]any, name, value string) {
	if value != "" {
		(*body)[name] = value
	}
}

func agentqlErrorMessage(payload any) string {
	if text, ok := payload.(string); ok {
		return text
	}
	record, ok := payload.(map[string]any)
	if !ok {
		return ""
	}
	for _, name := range []string{"error_info", "detail", "message"} {
		if text := agentqlString(record[name]); text != "" {
			return text
		}
	}
	if details, ok := record["detail"].([]any); ok {
		for _, item := range details {
			if entry, ok := item.(map[string]any); ok {
				if text := agentqlString(entry["msg"]); text != "" {
					return text
				}
			}
		}
	}

	return ""
}

// agentqlProxyExecutor forwards caller requests to the AgentQL API with the
// connection's key, reusing the bounded generic proxy.
type agentqlProxyExecutor struct {
	forward *providers.HTTPProxyExecutor
}

func NewAgentqlProxy() *agentqlProxyExecutor {
	return &agentqlProxyExecutor{
		forward: &providers.HTTPProxyExecutor{
			MaxResponseBytes: contract.DefaultProxyMaxResponseBytes,
			Authorize: func(apiKey string) (string, string) {
				return "x-api-key", apiKey
			},
		},
	}
}

func (p *agentqlProxyExecutor) Proxy(ctx context.Context, req contract.ProxyRequest) (*contract.ProxyResponse, error) {
	apiKey, err := providers.ParseAPIKeyCredential(req.Credentials, "AgentQL")
	if err != nil {
		return nil, err
	}
	forwarded, err := json.Marshal(map[string]string{"baseUrl": agentqlBaseURL, "apiKey": apiKey})
	if err != nil {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The AgentQL Connection credential is invalid.")
	}
	req.Credentials = string(forwarded)

	return p.forward.Proxy(ctx, req)
}
