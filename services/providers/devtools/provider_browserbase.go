package devtools

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const browserbaseBaseURL = "https://api.browserbase.com"

type browserbaseExecutor struct {
	client    *http.Client
	baseURL   string
	projectID string
}

func NewBrowserbaseExecutor() *browserbaseExecutor {
	return &browserbaseExecutor{client: http.DefaultClient, baseURL: browserbaseBaseURL}
}

type browserbaseCredential struct {
	APIKey    string `json:"apiKey"`
	ProjectID string `json:"projectId"`
}

func (e *browserbaseExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	switch req.ActionID {
	case "browserbase.list_projects", "browserbase.get_project", "browserbase.get_project_usage",
		"browserbase.create_context", "browserbase.get_context", "browserbase.refresh_context_upload_credentials",
		"browserbase.delete_context", "browserbase.create_session", "browserbase.list_sessions",
		"browserbase.get_session", "browserbase.request_session_release":
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	auth, err := providers.ResolveAPIKey(req.Credentials, "Browserbase", providers.APIKeyHeader("X-BB-API-Key", ""))
	if err != nil {
		return nil, err
	}
	projectID := e.projectID
	var credential browserbaseCredential
	if err := json.Unmarshal([]byte(req.Credentials), &credential); err == nil {
		projectID = strings.TrimSpace(credential.ProjectID)
	}

	switch req.ActionID {
	case "browserbase.list_projects":
		return e.listProjects(ctx, auth)
	case "browserbase.get_project":
		return e.getProject(ctx, req.Input, auth)
	case "browserbase.get_project_usage":
		return e.getProjectUsage(ctx, req.Input, auth, projectID)
	case "browserbase.create_context":
		return e.createContext(ctx, req.Input, auth, projectID)
	case "browserbase.get_context":
		return e.getContext(ctx, req.Input, auth)
	case "browserbase.refresh_context_upload_credentials":
		return e.refreshContextUploadCredentials(ctx, req.Input, auth)
	case "browserbase.delete_context":
		return e.deleteContext(ctx, req.Input, auth)
	case "browserbase.create_session":
		return e.createSession(ctx, req.Input, auth, projectID)
	case "browserbase.list_sessions":
		return e.listSessions(ctx, req.Input, auth)
	case "browserbase.get_session":
		return e.getSession(ctx, req.Input, auth)
	default:
		return e.requestSessionRelease(ctx, req.Input, auth, projectID)
	}
}

func (e *browserbaseExecutor) listProjects(ctx context.Context, auth providers.APIKeyAuth) (any, error) {
	payload, err := e.request(ctx, auth, browserbaseRequest{path: "/v1/projects"})
	if err != nil {
		return nil, err
	}
	projects := []map[string]any{}
	if items, ok := payload.([]any); ok {
		for _, item := range items {
			project, err := browserbaseNormalizeProject(item)
			if err != nil {
				return nil, err
			}
			projects = append(projects, project)
		}
	}

	return map[string]any{"projects": projects}, nil
}

func (e *browserbaseExecutor) getProject(ctx context.Context, input map[string]any, auth providers.APIKeyAuth) (any, error) {
	id, err := providers.ProviderInputString(input, "id")
	if err != nil {
		return nil, err
	}
	payload, err := e.request(ctx, auth, browserbaseRequest{path: "/v1/projects/" + url.PathEscape(id), notFoundAsInvalidInput: true})
	if err != nil {
		return nil, err
	}
	project, err := browserbaseNormalizeProject(payload)
	if err != nil {
		return nil, err
	}

	return map[string]any{"project": project}, nil
}

func (e *browserbaseExecutor) getProjectUsage(ctx context.Context, input map[string]any, auth providers.APIKeyAuth, projectID string) (any, error) {
	id, err := browserbaseProjectID(input, "id", projectID)
	if err != nil {
		return nil, err
	}
	payload, err := e.request(ctx, auth, browserbaseRequest{path: "/v1/projects/" + url.PathEscape(id) + "/usage", notFoundAsInvalidInput: true})
	if err != nil {
		return nil, err
	}
	record, err := browserbasePayloadObject(payload, "browserbase project usage")
	if err != nil {
		return nil, err
	}
	browserMinutes, err := browserbasePayloadInteger(record, "browserMinutes", "browserbase project usage")
	if err != nil {
		return nil, err
	}
	proxyBytes, err := browserbasePayloadInteger(record, "proxyBytes", "browserbase project usage")
	if err != nil {
		return nil, err
	}

	return map[string]any{"browserMinutes": browserMinutes, "proxyBytes": proxyBytes}, nil
}

func (e *browserbaseExecutor) createContext(ctx context.Context, input map[string]any, auth providers.APIKeyAuth, projectID string) (any, error) {
	id, err := browserbaseProjectID(input, "projectId", projectID)
	if err != nil {
		return nil, err
	}
	payload, err := e.request(ctx, auth, browserbaseRequest{
		method: http.MethodPost,
		path:   "/v1/contexts",
		body:   map[string]any{"projectId": id},
	})
	if err != nil {
		return nil, err
	}

	return browserbaseNormalizeContextUpload(payload)
}

func (e *browserbaseExecutor) getContext(ctx context.Context, input map[string]any, auth providers.APIKeyAuth) (any, error) {
	id, err := providers.ProviderInputString(input, "id")
	if err != nil {
		return nil, err
	}
	payload, err := e.request(ctx, auth, browserbaseRequest{path: "/v1/contexts/" + url.PathEscape(id), notFoundAsInvalidInput: true})
	if err != nil {
		return nil, err
	}
	contextRecord, err := browserbaseNormalizeContext(payload)
	if err != nil {
		return nil, err
	}

	return map[string]any{"context": contextRecord}, nil
}

func (e *browserbaseExecutor) refreshContextUploadCredentials(ctx context.Context, input map[string]any, auth providers.APIKeyAuth) (any, error) {
	id, err := providers.ProviderInputString(input, "id")
	if err != nil {
		return nil, err
	}
	payload, err := e.request(ctx, auth, browserbaseRequest{
		method:                 http.MethodPut,
		path:                   "/v1/contexts/" + url.PathEscape(id),
		notFoundAsInvalidInput: true,
	})
	if err != nil {
		return nil, err
	}

	return browserbaseNormalizeContextUpload(payload)
}

func (e *browserbaseExecutor) deleteContext(ctx context.Context, input map[string]any, auth providers.APIKeyAuth) (any, error) {
	id, err := providers.ProviderInputString(input, "id")
	if err != nil {
		return nil, err
	}
	if _, err := e.request(ctx, auth, browserbaseRequest{
		method:                 http.MethodDelete,
		path:                   "/v1/contexts/" + url.PathEscape(id),
		notFoundAsInvalidInput: true,
	}); err != nil {
		return nil, err
	}

	return map[string]any{"success": true}, nil
}

func (e *browserbaseExecutor) createSession(ctx context.Context, input map[string]any, auth providers.APIKeyAuth, projectID string) (any, error) {
	id, err := browserbaseProjectID(input, "projectId", projectID)
	if err != nil {
		return nil, err
	}
	contextID := providers.ProviderOptionalString(input, "contextId")
	persist, hasPersist := input["persist"].(bool)
	if hasPersist && persist && contextID == "" {
		return nil, contract.Errorf(contract.ErrInvalidInput, "persist requires contextId")
	}

	browserSettings := map[string]any{}
	if value, ok, err := providers.ProviderOptionalInt(input, "timeout"); err != nil {
		return nil, err
	} else if ok {
		browserSettings["timeout"] = value
	}
	if value, ok := input["keepAlive"].(bool); ok {
		browserSettings["keepAlive"] = value
	}
	if value := providers.ProviderOptionalString(input, "region"); value != "" {
		browserSettings["region"] = value
	}
	if contextID != "" {
		contextSettings := map[string]any{"id": contextID}
		if hasPersist {
			contextSettings["persist"] = persist
		}
		browserSettings["context"] = contextSettings
	}

	body := map[string]any{"projectId": id}
	if len(browserSettings) > 0 {
		body["browserSettings"] = browserSettings
	}
	if metadata, ok := input["userMetadata"].(map[string]any); ok {
		body["userMetadata"] = metadata
	}

	payload, err := e.request(ctx, auth, browserbaseRequest{method: http.MethodPost, path: "/v1/sessions", body: body})
	if err != nil {
		return nil, err
	}
	session, err := browserbaseNormalizeSession(payload)
	if err != nil {
		return nil, err
	}

	return map[string]any{"session": session}, nil
}

func (e *browserbaseExecutor) listSessions(ctx context.Context, input map[string]any, auth providers.APIKeyAuth) (any, error) {
	query := url.Values{}
	for _, name := range []string{"status", "q"} {
		if value := providers.ProviderOptionalString(input, name); value != "" {
			query.Set(name, value)
		}
	}
	payload, err := e.request(ctx, auth, browserbaseRequest{path: "/v1/sessions", query: query})
	if err != nil {
		return nil, err
	}
	sessions := []map[string]any{}
	if items, ok := payload.([]any); ok {
		for _, item := range items {
			session, err := browserbaseNormalizeSession(item)
			if err != nil {
				return nil, err
			}
			sessions = append(sessions, session)
		}
	}

	return map[string]any{"sessions": sessions}, nil
}

func (e *browserbaseExecutor) getSession(ctx context.Context, input map[string]any, auth providers.APIKeyAuth) (any, error) {
	id, err := providers.ProviderInputString(input, "id")
	if err != nil {
		return nil, err
	}
	payload, err := e.request(ctx, auth, browserbaseRequest{path: "/v1/sessions/" + url.PathEscape(id), notFoundAsInvalidInput: true})
	if err != nil {
		return nil, err
	}
	session, err := browserbaseNormalizeSession(payload)
	if err != nil {
		return nil, err
	}

	return map[string]any{"session": session}, nil
}

func (e *browserbaseExecutor) requestSessionRelease(ctx context.Context, input map[string]any, auth providers.APIKeyAuth, projectID string) (any, error) {
	id, err := providers.ProviderInputString(input, "id")
	if err != nil {
		return nil, err
	}
	project, err := browserbaseProjectID(input, "projectId", projectID)
	if err != nil {
		return nil, err
	}
	payload, err := e.request(ctx, auth, browserbaseRequest{
		method:                 http.MethodPost,
		path:                   "/v1/sessions/" + url.PathEscape(id),
		body:                   map[string]any{"status": "REQUEST_RELEASE", "projectId": project},
		notFoundAsInvalidInput: true,
	})
	if err != nil {
		return nil, err
	}
	session, err := browserbaseNormalizeSession(payload)
	if err != nil {
		return nil, err
	}

	return map[string]any{"session": session}, nil
}

type browserbaseRequest struct {
	method                 string
	path                   string
	query                  url.Values
	body                   any
	notFoundAsInvalidInput bool
}

func (e *browserbaseExecutor) request(ctx context.Context, auth providers.APIKeyAuth, request browserbaseRequest) (any, error) {
	target := e.baseURL + request.path
	if len(request.query) > 0 {
		target += "?" + request.query.Encode()
	}
	method := request.method
	if method == "" {
		method = http.MethodGet
	}
	headers := map[string]string{auth.HeaderName: auth.HeaderValue, "user-agent": providers.ProviderUserAgent}
	call := providers.ProviderCall{Method: method, URL: target, Headers: headers}
	if request.body != nil {
		call.Body = request.body
		headers["content-type"] = "application/json"
	}

	raw, status, err := providers.DoProviderCall(ctx, e.client, call)
	if err != nil {
		return nil, providers.ProviderRedactError(err, auth.HeaderValue)
	}
	payload := browserbasePayload(raw)
	if status < 200 || status >= 300 {
		return nil, providers.ProviderRedactError(browserbaseError(status, payload, request.notFoundAsInvalidInput), auth.HeaderValue)
	}

	return payload, nil
}

func browserbasePayload(raw []byte) any {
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

func browserbaseError(status int, payload any, notFoundAsInvalidInput bool) error {
	message := browserbaseErrorMessage(payload)
	if message == "" {
		message = "browserbase request failed with " + http.StatusText(status)
	}

	switch {
	case status == http.StatusTooManyRequests:
		return providers.ProviderStatusError(http.StatusTooManyRequests, message)
	case status == http.StatusNotFound && notFoundAsInvalidInput:
		return providers.ProviderStatusError(http.StatusBadRequest, message)
	case status == http.StatusNotFound:
		return providers.ProviderStatusError(http.StatusBadRequest, message)
	case status == http.StatusUnauthorized || status == http.StatusForbidden:
		return providers.ProviderStatusError(http.StatusUnauthorized, message)
	case status >= 400 && status < 500:
		return providers.ProviderStatusError(http.StatusBadRequest, message)
	case status >= 500:
		return providers.ProviderStatusError(http.StatusBadGateway, message)
	default:
		return providers.ProviderStatusError(status, message)
	}
}

func browserbaseErrorMessage(payload any) string {
	if text, ok := payload.(string); ok && strings.TrimSpace(text) != "" {
		return strings.TrimSpace(text)
	}
	record, ok := payload.(map[string]any)
	if !ok {
		return ""
	}
	for _, name := range []string{"message", "error", "error_description"} {
		if value, ok := record[name].(string); ok && strings.TrimSpace(value) != "" {
			return strings.TrimSpace(value)
		}
	}

	return ""
}

func browserbaseNormalizeProject(payload any) (map[string]any, error) {
	record, err := browserbasePayloadObject(payload, "browserbase project")
	if err != nil {
		return nil, err
	}
	project := map[string]any{}
	for _, field := range []string{"id", "createdAt", "updatedAt", "name", "ownerId"} {
		value, err := browserbasePayloadString(record, field, "browserbase project")
		if err != nil {
			return nil, err
		}
		project[field] = value
	}
	defaultTimeout, err := browserbasePayloadInteger(record, "defaultTimeout", "browserbase project")
	if err != nil {
		return nil, err
	}
	project["defaultTimeout"] = defaultTimeout
	if concurrency, ok := browserbaseInteger(record["concurrency"]); ok {
		project["concurrency"] = concurrency
	}

	return project, nil
}

func browserbaseNormalizeContext(payload any) (map[string]any, error) {
	record, err := browserbasePayloadObject(payload, "browserbase context")
	if err != nil {
		return nil, err
	}
	contextRecord := map[string]any{}
	for _, field := range []string{"id", "createdAt", "updatedAt", "projectId"} {
		value, err := browserbasePayloadString(record, field, "browserbase context")
		if err != nil {
			return nil, err
		}
		contextRecord[field] = value
	}

	return contextRecord, nil
}

func browserbaseNormalizeContextUpload(payload any) (map[string]any, error) {
	record, err := browserbasePayloadObject(payload, "browserbase context upload credentials")
	if err != nil {
		return nil, err
	}
	upload := map[string]any{}
	for _, field := range []string{"id", "uploadUrl", "publicKey", "cipherAlgorithm"} {
		value, err := browserbasePayloadString(record, field, "browserbase context upload credentials")
		if err != nil {
			return nil, err
		}
		upload[field] = value
	}
	size, err := browserbasePayloadInteger(record, "initializationVectorSize", "browserbase context upload credentials")
	if err != nil {
		return nil, err
	}
	upload["initializationVectorSize"] = size

	return upload, nil
}

func browserbaseNormalizeSession(payload any) (map[string]any, error) {
	record, err := browserbasePayloadObject(payload, "browserbase session")
	if err != nil {
		return nil, err
	}
	session := map[string]any{}
	for _, field := range []string{"id", "createdAt", "updatedAt", "projectId", "startedAt", "expiresAt", "status", "region"} {
		value, err := browserbasePayloadString(record, field, "browserbase session")
		if err != nil {
			return nil, err
		}
		session[field] = value
	}
	proxyBytes, err := browserbasePayloadInteger(record, "proxyBytes", "browserbase session")
	if err != nil {
		return nil, err
	}
	session["proxyBytes"] = proxyBytes
	keepAlive, ok := record["keepAlive"].(bool)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "browserbase session is missing keepAlive")
	}
	session["keepAlive"] = keepAlive
	for _, field := range []string{"endedAt", "contextId", "connectUrl", "seleniumRemoteUrl", "signingKey"} {
		if value, ok := browserbaseOptionalString(record[field]); ok {
			session[field] = value
		}
	}
	if metadata, ok := record["userMetadata"].(map[string]any); ok {
		session["userMetadata"] = metadata
	}

	return session, nil
}

func browserbaseProjectID(input map[string]any, key, projectID string) (string, error) {
	if value := providers.ProviderOptionalString(input, key); value != "" {
		return value, nil
	}
	if projectID != "" {
		return projectID, nil
	}

	return "", contract.Errorf(contract.ErrInvalidInput, "projectId is required")
}

func browserbasePayloadObject(payload any, label string) (map[string]any, error) {
	record, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "%s response is invalid", label)
	}

	return record, nil
}

func browserbasePayloadString(record map[string]any, key, label string) (string, error) {
	value, ok := browserbaseOptionalString(record[key])
	if !ok {
		return "", contract.Errorf(contract.ErrProviderRequest, "%s is missing %s", label, key)
	}

	return value, nil
}

func browserbasePayloadInteger(record map[string]any, key, label string) (int64, error) {
	value, ok := browserbaseInteger(record[key])
	if !ok {
		return 0, contract.Errorf(contract.ErrProviderRequest, "%s is missing %s", label, key)
	}

	return value, nil
}

func browserbaseInteger(value any) (int64, bool) {
	number, ok := value.(float64)
	if !ok || number != float64(int64(number)) {
		return 0, false
	}

	return int64(number), true
}

func browserbaseOptionalString(value any) (string, bool) {
	text, ok := value.(string)
	if !ok {
		return "", false
	}
	text = strings.TrimSpace(text)
	if text == "" {
		return "", false
	}

	return text, true
}
