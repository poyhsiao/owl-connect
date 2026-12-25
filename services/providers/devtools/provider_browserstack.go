package devtools

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const browserstackBaseURL = "https://api.browserstack.com"

type browserstackExecutor struct {
	client   *http.Client
	baseURL  string
	username string
}

func NewBrowserstackExecutor() *browserstackExecutor {
	return &browserstackExecutor{client: http.DefaultClient, baseURL: browserstackBaseURL}
}

type browserstackCredential struct {
	APIKey   string `json:"apiKey"`
	Username string `json:"username"`
}

func (e *browserstackExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	switch req.ActionID {
	case "browserstack.list_builds", "browserstack.list_build_sessions",
		"browserstack.get_session", "browserstack.update_session_status":
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	_, accessKey, err := providers.ResolveAPIKeySecret(req.Credentials, "BrowserStack", providers.APIKeyHeader("Authorization", "Basic "))
	if err != nil {
		return nil, err
	}
	username := e.username
	var credential browserstackCredential
	if err := json.Unmarshal([]byte(req.Credentials), &credential); err == nil {
		username = strings.TrimSpace(credential.Username)
	}
	if username == "" {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The BrowserStack Connection credential needs a username.")
	}
	authorization := "Basic " + base64.StdEncoding.EncodeToString([]byte(username+":"+accessKey))

	switch req.ActionID {
	case "browserstack.list_builds":
		return e.listBuilds(ctx, req.Input, authorization, accessKey)
	case "browserstack.list_build_sessions":
		return e.listBuildSessions(ctx, req.Input, authorization, accessKey)
	case "browserstack.get_session":
		return e.getSession(ctx, req.Input, authorization, accessKey)
	default:
		return e.updateSessionStatus(ctx, req.Input, authorization, accessKey)
	}
}

func (e *browserstackExecutor) listBuilds(ctx context.Context, input map[string]any, authorization, secret string) (any, error) {
	query := url.Values{}
	if err := browserstackPagination(input, query); err != nil {
		return nil, err
	}
	if value := providers.ProviderOptionalString(input, "status"); value != "" {
		query.Set("status", value)
	}
	if value, ok, err := providers.ProviderOptionalInt(input, "project_id"); err != nil {
		return nil, err
	} else if ok {
		query.Set("projectId", strconv.Itoa(value))
	}

	payload, err := e.request(ctx, http.MethodGet, "/automate/builds.json", query, nil, authorization, secret)
	if err != nil {
		return nil, err
	}
	builds, err := browserstackWrappedArray(payload, "automation_build", "BrowserStack builds response")
	if err != nil {
		return nil, err
	}

	return map[string]any{"builds": builds}, nil
}

func (e *browserstackExecutor) listBuildSessions(ctx context.Context, input map[string]any, authorization, secret string) (any, error) {
	buildID, err := providers.ProviderInputString(input, "build_id")
	if err != nil {
		return nil, err
	}
	query := url.Values{}
	if err := browserstackPagination(input, query); err != nil {
		return nil, err
	}
	if value := providers.ProviderOptionalString(input, "status"); value != "" {
		query.Set("status", value)
	}

	payload, err := e.request(ctx, http.MethodGet, "/automate/builds/"+url.PathEscape(buildID)+"/sessions.json", query, nil, authorization, secret)
	if err != nil {
		return nil, err
	}
	sessions, err := browserstackWrappedArray(payload, "automation_session", "BrowserStack sessions response")
	if err != nil {
		return nil, err
	}

	return map[string]any{"sessions": sessions}, nil
}

func (e *browserstackExecutor) getSession(ctx context.Context, input map[string]any, authorization, secret string) (any, error) {
	sessionID, err := providers.ProviderInputString(input, "session_id")
	if err != nil {
		return nil, err
	}
	payload, err := e.request(ctx, http.MethodGet, "/automate/sessions/"+url.PathEscape(sessionID)+".json", nil, nil, authorization, secret)
	if err != nil {
		return nil, err
	}
	session, err := browserstackWrappedObject(payload, "automation_session", "BrowserStack session response")
	if err != nil {
		return nil, err
	}

	return map[string]any{"session": session}, nil
}

func (e *browserstackExecutor) updateSessionStatus(ctx context.Context, input map[string]any, authorization, secret string) (any, error) {
	sessionID, err := providers.ProviderInputString(input, "session_id")
	if err != nil {
		return nil, err
	}
	status, err := providers.ProviderInputString(input, "status")
	if err != nil {
		return nil, err
	}
	reason, err := providers.ProviderInputString(input, "reason")
	if err != nil {
		return nil, err
	}

	payload, err := e.request(ctx, http.MethodPut, "/automate/sessions/"+url.PathEscape(sessionID)+".json", nil,
		map[string]any{"status": status, "reason": reason}, authorization, secret)
	if err != nil {
		return nil, err
	}
	session, err := browserstackWrappedObject(payload, "automation_session", "BrowserStack session response")
	if err != nil {
		return nil, err
	}

	return map[string]any{"session": session}, nil
}

func (e *browserstackExecutor) request(ctx context.Context, method, path string, query url.Values, body any, authorization, secret string) (any, error) {
	target := e.baseURL + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	headers := map[string]string{
		"accept":        "application/json",
		"authorization": authorization,
		"user-agent":    providers.ProviderUserAgent,
	}
	call := providers.ProviderCall{Method: method, URL: target, Headers: headers}
	if body != nil {
		call.Body = body
		headers["content-type"] = "application/json"
	}

	raw, status, err := providers.DoProviderCall(ctx, e.client, call)
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	payload := browserstackPayload(raw)
	if status < 200 || status >= 300 {
		return nil, providers.ProviderRedactError(browserstackError(status, payload), secret)
	}

	return payload, nil
}

func browserstackPagination(input map[string]any, query url.Values) error {
	for _, name := range []string{"limit", "offset"} {
		if value, ok, err := providers.ProviderOptionalInt(input, name); err != nil {
			return err
		} else if ok {
			query.Set(name, strconv.Itoa(value))
		}
	}

	return nil
}

func browserstackPayload(raw []byte) any {
	text := strings.TrimSpace(string(raw))
	if text == "" {
		return nil
	}
	var payload any
	if err := json.Unmarshal(raw, &payload); err != nil {
		return text
	}

	return payload
}

func browserstackError(status int, payload any) error {
	message := browserstackErrorMessage(payload)
	if message == "" {
		message = "BrowserStack request failed with " + strconv.Itoa(status)
	}

	return providers.ProviderStatusError(status, message)
}

func browserstackErrorMessage(payload any) string {
	if text, ok := payload.(string); ok && strings.TrimSpace(text) != "" {
		return strings.TrimSpace(text)
	}
	record, ok := payload.(map[string]any)
	if !ok {
		return ""
	}
	for _, name := range []string{"message", "error", "error_message", "detail"} {
		if value, ok := record[name].(string); ok && strings.TrimSpace(value) != "" {
			return strings.TrimSpace(value)
		}
	}

	return ""
}

func browserstackWrappedArray(payload any, key, label string) ([]map[string]any, error) {
	items, ok := payload.([]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "%s must be an array", label)
	}
	records := make([]map[string]any, 0, len(items))
	for _, item := range items {
		record, err := browserstackWrappedObject(item, key, label)
		if err != nil {
			return nil, err
		}
		records = append(records, record)
	}

	return records, nil
}

func browserstackWrappedObject(payload any, key, label string) (map[string]any, error) {
	root, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "%s must include %s", label, key)
	}
	record, ok := root[key].(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "%s must include %s", label, key)
	}

	return record, nil
}
