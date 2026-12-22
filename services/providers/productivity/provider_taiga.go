package productivity

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

type taigaCredential struct {
	BaseURL  string `json:"baseUrl"`
	Username string `json:"username"`
	Password string `json:"password"`
}

// taigaExecutor implements the Taiga project, user story, task, and issue
// actions, the /users/me identity query, and the Taiga proxy.
type taigaExecutor struct {
	client              *http.Client
	AllowPrivateNetwork bool
}

func NewTaigaExecutor() *taigaExecutor {
	return &taigaExecutor{client: http.DefaultClient, AllowPrivateNetwork: providers.AllowPrivateNetwork()}
}

func (e *taigaExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	credential, err := e.readCredential(req.Credentials)
	if err != nil {
		return nil, err
	}
	token, err := e.authenticate(ctx, credential, false)
	if err != nil {
		return nil, err
	}
	method, path, query, body, outputKey, list, err := taigaActionRequest(req.ActionID, req.Input)
	if err != nil {
		return nil, err
	}
	raw, header, err := e.call(ctx, credential, token, method, path, query, body, false)
	if err != nil {
		return nil, err
	}
	if list {
		return taigaListResult(raw, header, req.Input)
	}
	object, err := providers.ProviderJSONObject(raw, "Taiga "+outputKey)
	if err != nil {
		return nil, err
	}

	return map[string]any{outputKey: object}, nil
}

// QueryIdentity signs in and reads the current user to prove the credential
// works, reporting the instance host and user id.
func (e *taigaExecutor) QueryIdentity(ctx context.Context, credential string) (string, error) {
	parsed, err := e.readCredential(credential)
	if err != nil {
		return "", err
	}
	token, err := e.authenticate(ctx, parsed, true)
	if err != nil {
		return "", err
	}
	raw, _, err := e.call(ctx, parsed, token, http.MethodGet, "/users/me", nil, nil, true)
	if err != nil {
		return "", err
	}
	profile, err := providers.ProviderJSONObject(raw, "Taiga user profile")
	if err != nil {
		return "", err
	}
	username, _ := profile["username"].(string)
	id := ""
	switch value := profile["id"].(type) {
	case string:
		id = strings.TrimSpace(value)
	case float64:
		id = strconv.FormatFloat(value, 'f', -1, 64)
	}
	if id == "" || username == "" {
		return "", contract.Errorf(contract.ErrProviderRequest, "Taiga returned an invalid user profile.")
	}
	host := ""
	if parsedURL, err := url.Parse(parsed.BaseURL); err == nil {
		host = parsedURL.Host
	}

	return "taiga:" + host + ":" + id, nil
}

func (e *taigaExecutor) readCredential(credentials string) (taigaCredential, error) {
	if strings.TrimSpace(credentials) == "" {
		return taigaCredential{}, contract.Errorf(contract.ErrCredentialInvalid, "The Taiga Connection credential is required.")
	}
	var credential taigaCredential
	if err := json.Unmarshal([]byte(credentials), &credential); err != nil {
		return taigaCredential{}, contract.Errorf(contract.ErrCredentialInvalid, "The Taiga Connection credential must be a JSON object.")
	}
	baseURL, err := e.normalizeBaseURL(credential.BaseURL)
	if err != nil {
		return taigaCredential{}, err
	}
	credential.BaseURL = baseURL
	credential.Username = strings.TrimSpace(credential.Username)
	if credential.Username == "" || credential.Password == "" {
		return taigaCredential{}, contract.Errorf(contract.ErrCredentialInvalid, "The Taiga Connection credential needs username and password.")
	}

	return credential, nil
}

// normalizeBaseURL accepts an https instance URL and appends /api/v1.
func (e *taigaExecutor) normalizeBaseURL(value string) (string, error) {
	trimmed := strings.TrimSpace(value)
	if trimmed == "" {
		return "", contract.Errorf(contract.ErrCredentialInvalid, "The Taiga Connection credential needs baseUrl.")
	}
	parsed, err := url.Parse(trimmed)
	if err != nil || parsed.Scheme == "" || parsed.Host == "" {
		return "", contract.Errorf(contract.ErrCredentialInvalid, "The Taiga Connection baseUrl must be an absolute https URL.")
	}
	if parsed.Scheme != "https" {
		return "", contract.Errorf(contract.ErrCredentialInvalid, "The Taiga Connection baseUrl must use HTTPS.")
	}
	if parsed.User != nil || parsed.RawQuery != "" || parsed.Fragment != "" {
		return "", contract.Errorf(contract.ErrCredentialInvalid, "The Taiga Connection baseUrl must not include credentials, a query string, or a fragment.")
	}
	if !e.AllowPrivateNetwork {
		if err := providers.CheckPublicProviderTarget(parsed.Hostname()); err != nil {
			return "", contract.Errorf(contract.ErrCredentialInvalid, "The Taiga Connection baseUrl must not target a private address.")
		}
	}
	path := strings.TrimRight(parsed.Path, "/")
	if !strings.HasSuffix(path, "/api/v1") {
		path += "/api/v1"
	}

	return parsed.Scheme + "://" + parsed.Host + path, nil
}

func (e *taigaExecutor) authenticate(ctx context.Context, credential taigaCredential, validate bool) (string, error) {
	raw, _, err := e.call(ctx, credential, "", http.MethodPost, "/auth", nil, map[string]any{
		"type":     "normal",
		"username": credential.Username,
		"password": credential.Password,
	}, validate)
	if err != nil {
		return "", err
	}
	payload, err := providers.ProviderJSONObject(raw, "Taiga authentication response")
	if err != nil {
		return "", err
	}
	token, _ := payload["auth_token"].(string)
	if token == "" {
		return "", contract.Errorf(contract.ErrProviderRequest, "Taiga authentication returned no auth_token.")
	}

	return token, nil
}

func (e *taigaExecutor) call(ctx context.Context, credential taigaCredential, token, method, path string, query url.Values, body map[string]any, validate bool) ([]byte, http.Header, error) {
	target := credential.BaseURL + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	headers := map[string]string{"content-type": "application/json"}
	if token != "" {
		headers["authorization"] = "Bearer " + token
	}
	var header http.Header
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:         method,
		URL:            target,
		Body:           body,
		Headers:        headers,
		ResponseHeader: &header,
	})
	if err != nil {
		return nil, nil, err
	}
	if status < 200 || status >= 300 {
		message := fmt.Sprintf("Taiga request failed with status %d.", status)
		switch {
		case status == http.StatusBadRequest || status == http.StatusNotFound:
			return nil, nil, contract.Errorf(contract.ErrInvalidInput, "%s", message)
		case (status == http.StatusUnauthorized || status == http.StatusForbidden) && validate:
			return nil, nil, contract.Errorf(contract.ErrCredentialInvalid, "%s", message)
		default:
			return nil, nil, providers.ProviderStatusError(status, message)
		}
	}

	return raw, header, nil
}

// taigaActionRequest maps one action id onto its Taiga REST call.
func taigaActionRequest(actionID string, input map[string]any) (method, path string, query url.Values, body map[string]any, outputKey string, list bool, err error) {
	name := strings.TrimPrefix(actionID, "taiga.")
	resource := "issues"
	switch {
	case strings.HasSuffix(name, "projects"):
		resource = "projects"
	case strings.HasSuffix(name, "user_stories"):
		resource = "userstories"
	case strings.HasSuffix(name, "tasks"):
		resource = "tasks"
	case strings.HasSuffix(name, "issues"):
		resource = "issues"
	case strings.Contains(name, "user_story"):
		resource = "userstories"
	case strings.Contains(name, "project"):
		resource = "projects"
	case strings.Contains(name, "task"):
		resource = "tasks"
	}
	outputKey = strings.TrimSuffix(resource, "s")
	if resource == "userstories" {
		outputKey = "userStory"
	}
	if strings.HasPrefix(name, "list_") {
		query = url.Values{}
		for key, value := range input {
			if key == "page" || key == "pageSize" {
				continue
			}
			taigaSetQuery(query, key, value)
		}
		taigaSetQuery(query, "page", input["page"])
		taigaSetQuery(query, "page_size", input["pageSize"])
		return http.MethodGet, "/" + resource, query, nil, "items", true, nil
	}
	idKey := map[string]string{"projects": "projectId", "userstories": "userStoryId", "tasks": "taskId", "issues": "issueId"}[resource]
	id, err := taigaPathID(input[idKey], idKey)
	if err != nil {
		return "", "", nil, nil, "", false, err
	}
	switch {
	case strings.HasPrefix(name, "get_"):
		return http.MethodGet, "/" + resource + "/" + id, nil, nil, outputKey, false, nil
	case strings.HasPrefix(name, "create_"):
		return http.MethodPost, "/" + resource, nil, input, outputKey, false, nil
	case strings.HasPrefix(name, "update_"):
		body = make(map[string]any, len(input))
		for key, value := range input {
			if key != idKey {
				body[key] = value
			}
		}
		return http.MethodPatch, "/" + resource + "/" + id, nil, body, outputKey, false, nil
	default:
		return "", "", nil, nil, "", false, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", actionID)
	}
}

func taigaSetQuery(query url.Values, key string, value any) {
	switch typed := value.(type) {
	case nil:
		return
	case string:
		query.Set(key, typed)
	case float64:
		query.Set(key, strconv.FormatFloat(typed, 'f', -1, 64))
	case bool:
		query.Set(key, strconv.FormatBool(typed))
	case []any:
		for _, item := range typed {
			taigaSetQuery(query, key, item)
		}
	default:
		query.Set(key, fmt.Sprint(typed))
	}
}

func taigaPathID(value any, field string) (string, error) {
	switch typed := value.(type) {
	case string:
		if strings.TrimSpace(typed) != "" {
			return url.PathEscape(typed), nil
		}
	case float64:
		return strconv.FormatFloat(typed, 'f', -1, 64), nil
	}

	return "", contract.Errorf(contract.ErrInvalidInput, "%s is required.", field)
}

func taigaListResult(raw []byte, header http.Header, input map[string]any) (map[string]any, error) {
	payload, err := providers.ProviderJSONValue(raw)
	if err != nil {
		return nil, err
	}
	items, ok := payload.([]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Taiga returned an invalid list response.")
	}
	pageSize := taigaHeaderInteger(header, "x-paginated-by", taigaInputInt(input["pageSize"], 30))
	count := taigaHeaderInteger(header, "x-pagination-count", len(items))
	pages := 0
	if pageSize > 0 {
		pages = (count + pageSize - 1) / pageSize
	}

	return map[string]any{
		"items": items,
		"pagination": map[string]any{
			"page":     taigaHeaderInteger(header, "x-pagination-current", taigaInputInt(input["page"], 1)),
			"pageSize": pageSize,
			"pages":    pages,
			"count":    count,
		},
	}, nil
}

func taigaHeaderInteger(header http.Header, name string, fallback int) int {
	raw := strings.TrimSpace(header.Get(name))
	if raw == "" {
		return fallback
	}
	value, err := strconv.Atoi(raw)
	if err != nil || value < 0 {
		return fallback
	}

	return value
}

func taigaInputInt(value any, fallback int) int {
	if number, ok := value.(float64); ok && number == float64(int(number)) && number >= 0 {
		return int(number)
	}

	return fallback
}

// taigaProxy forwards caller requests to the Taiga instance with a freshly
// minted Bearer token, reusing the bounded generic proxy.
type taigaProxy struct {
	executor *taigaExecutor
	forward  *providers.HTTPProxyExecutor
}

func NewTaigaProxy() *taigaProxy {
	return &taigaProxy{
		executor: &taigaExecutor{client: http.DefaultClient, AllowPrivateNetwork: providers.AllowPrivateNetwork()},
		forward:  &providers.HTTPProxyExecutor{MaxResponseBytes: contract.DefaultProxyMaxResponseBytes},
	}
}

func (p *taigaProxy) Proxy(ctx context.Context, req contract.ProxyRequest) (*contract.ProxyResponse, error) {
	credential, err := p.executor.readCredential(req.Credentials)
	if err != nil {
		return nil, err
	}
	token, err := p.executor.authenticate(ctx, credential, false)
	if err != nil {
		return nil, err
	}
	forwarded, err := json.Marshal(map[string]string{"baseUrl": credential.BaseURL, "apiKey": token})
	if err != nil {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The Taiga Connection credential is invalid.")
	}
	req.Credentials = string(forwarded)

	return p.forward.Proxy(ctx, req)
}
