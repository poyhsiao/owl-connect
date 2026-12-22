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

const sageSalesManagementAPIBaseURL = "https://api.forcemanager.com/api/v4"

type sageSalesManagementCredential struct {
	PublicAPIKey  string `json:"publicApiKey"`
	PrivateAPIKey string `json:"privateApiKey"`
}

type sageResourceConfig struct {
	path      string
	listKey   string
	recordKey string
}

var (
	sageAccounts      = sageResourceConfig{path: "accounts", listKey: "accounts", recordKey: "account"}
	sageContacts      = sageResourceConfig{path: "contacts", listKey: "contacts", recordKey: "contact"}
	sageOpportunities = sageResourceConfig{path: "opportunities", listKey: "opportunities", recordKey: "opportunity"}
)

// sageSalesManagementExecutor implements the Sage Sales Management resource
// actions, the /users identity query, and the Sage Sales Management proxy.
type sageSalesManagementExecutor struct {
	client *http.Client
	apiURL string
}

func NewSageSalesManagementExecutor() *sageSalesManagementExecutor {
	return &sageSalesManagementExecutor{client: http.DefaultClient, apiURL: sageSalesManagementAPIBaseURL}
}

func (e *sageSalesManagementExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	credential, err := readSageSalesManagementCredential(req.Credentials)
	if err != nil {
		return nil, err
	}
	sessionKey, err := e.login(ctx, credential, false)
	if err != nil {
		return nil, err
	}
	config, verb, err := sageResource(req.ActionID)
	if err != nil {
		return nil, err
	}

	switch verb {
	case "schema":
		payload, err := e.request(ctx, sessionKey, http.MethodGet, "/"+config.path+"/schema", nil, nil, nil, false)
		if err != nil {
			return nil, err
		}
		schema, err := sageObject(payload, "schema")
		return map[string]any{"schema": schema, "raw": payload}, err
	case "list":
		query := url.Values{}
		if page, ok, err := providers.ProviderOptionalInt(req.Input, "page"); err != nil {
			return nil, err
		} else if ok {
			query.Set("page", strconv.Itoa(page))
		}
		for field, name := range map[string]string{"where": "where", "order": "order", "lang": "lang"} {
			if text, ok := req.Input[field].(string); ok && strings.TrimSpace(text) != "" {
				query.Set(name, text)
			}
		}
		headers := map[string]string{}
		if count, ok, err := providers.ProviderOptionalInt(req.Input, "count"); err != nil {
			return nil, err
		} else if ok {
			headers["count"] = strconv.Itoa(count)
		}
		if value, ok := req.Input["extraFieldDescription"]; ok {
			headers["extrafielddescription"] = sageTruthyFlag(value)
		}
		payload, err := e.request(ctx, sessionKey, http.MethodGet, "/"+config.path, query, headers, nil, false)
		if err != nil {
			return nil, err
		}
		items, err := sageList(payload, config.listKey)
		return map[string]any{config.listKey: items, "raw": payload}, err
	case "get":
		id, err := sageID(req.Input["id"])
		if err != nil {
			return nil, err
		}
		payload, err := e.request(ctx, sessionKey, http.MethodGet, "/"+config.path+"/"+id, nil, nil, nil, false)
		if err != nil {
			return nil, err
		}
		record, err := sageRecord(payload, config.recordKey)
		return map[string]any{config.recordKey: record, "raw": payload}, err
	case "create":
		data, err := sageObject(req.Input["data"], "data")
		if err != nil {
			return nil, err
		}
		payload, err := e.request(ctx, sessionKey, http.MethodPost, "/"+config.path, nil, nil, data, false)
		if err != nil {
			return nil, err
		}
		record, err := sageRecord(payload, config.recordKey)
		return map[string]any{config.recordKey: record, "raw": payload}, err
	case "update":
		id, err := sageID(req.Input["id"])
		if err != nil {
			return nil, err
		}
		data, err := sageObject(req.Input["data"], "data")
		if err != nil {
			return nil, err
		}
		payload, err := e.request(ctx, sessionKey, http.MethodPut, "/"+config.path+"/"+id, nil, nil, data, false)
		if err != nil {
			return nil, err
		}
		record, err := sageRecord(payload, config.recordKey)
		return map[string]any{config.recordKey: record, "raw": payload}, err
	case "delete":
		id, err := sageID(req.Input["id"])
		if err != nil {
			return nil, err
		}
		payload, status, err := e.requestStatus(ctx, sessionKey, http.MethodDelete, "/"+config.path+"/"+id, false)
		if err != nil {
			return nil, err
		}
		return map[string]any{"ok": true, "status": status, "raw": payload}, nil
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
}

// QueryIdentity logs in and reads the first user to prove the API keys work.
func (e *sageSalesManagementExecutor) QueryIdentity(ctx context.Context, credential string) (string, error) {
	parsed, err := readSageSalesManagementCredential(credential)
	if err != nil {
		return "", err
	}
	sessionKey, err := e.login(ctx, parsed, true)
	if err != nil {
		return "", err
	}
	payload, err := e.request(ctx, sessionKey, http.MethodGet, "/users", nil, nil, nil, true)
	if err != nil {
		return "", err
	}
	user := sageFirstObject(payload)
	if id, ok := user["id"].(float64); ok && id == float64(int64(id)) {
		return strconv.FormatInt(int64(id), 10), nil
	}
	if id, ok := user["id"].(string); ok && id != "" {
		return id, nil
	}

	return "sage-sales-management-account", nil
}

func readSageSalesManagementCredential(credentials string) (sageSalesManagementCredential, error) {
	if strings.TrimSpace(credentials) == "" {
		return sageSalesManagementCredential{}, contract.Errorf(contract.ErrCredentialInvalid, "The Sage Sales Management Connection credential is required.")
	}
	var credential sageSalesManagementCredential
	if err := json.Unmarshal([]byte(credentials), &credential); err != nil {
		return sageSalesManagementCredential{}, contract.Errorf(contract.ErrCredentialInvalid, "The Sage Sales Management Connection credential must be a JSON object.")
	}
	credential.PublicAPIKey = strings.TrimSpace(credential.PublicAPIKey)
	credential.PrivateAPIKey = strings.TrimSpace(credential.PrivateAPIKey)
	if credential.PublicAPIKey == "" {
		return sageSalesManagementCredential{}, contract.Errorf(contract.ErrCredentialInvalid, "publicApiKey is required")
	}
	if credential.PrivateAPIKey == "" {
		return sageSalesManagementCredential{}, contract.Errorf(contract.ErrCredentialInvalid, "privateApiKey is required")
	}

	return credential, nil
}

func (e *sageSalesManagementExecutor) login(ctx context.Context, credential sageSalesManagementCredential, validate bool) (string, error) {
	payload, _, err := e.requestStatusWithBody(ctx, "", http.MethodPost, "/login", nil, nil, map[string]any{
		"username": credential.PublicAPIKey,
		"password": credential.PrivateAPIKey,
	}, validate)
	if err != nil {
		return "", err
	}
	record, ok := payload.(map[string]any)
	if !ok {
		return "", contract.Errorf(contract.ErrProviderRequest, "Sage Sales Management login response missing token")
	}
	token, _ := record["token"].(string)
	token = strings.TrimSpace(token)
	if token == "" {
		return "", contract.Errorf(contract.ErrProviderRequest, "Sage Sales Management login response missing token")
	}

	return token, nil
}

func (e *sageSalesManagementExecutor) request(ctx context.Context, sessionKey, method, path string, query url.Values, extraHeaders map[string]string, body map[string]any, validate bool) (any, error) {
	payload, _, err := e.requestStatusWithBody(ctx, sessionKey, method, path, query, extraHeaders, body, validate)

	return payload, err
}

func (e *sageSalesManagementExecutor) requestStatus(ctx context.Context, sessionKey, method, path string, validate bool) (any, int, error) {
	return e.requestStatusWithBody(ctx, sessionKey, method, path, nil, nil, nil, validate)
}

func (e *sageSalesManagementExecutor) requestStatusWithBody(ctx context.Context, sessionKey, method, path string, query url.Values, extraHeaders map[string]string, body map[string]any, validate bool) (any, int, error) {
	target := e.apiURL + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	headers := map[string]string{"accept": "application/json"}
	if body != nil {
		headers["content-type"] = "application/json"
	}
	if sessionKey != "" {
		headers["x-session-key"] = sessionKey
	}
	for name, value := range extraHeaders {
		headers[name] = value
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{Method: method, URL: target, Body: body, Headers: headers})
	if err != nil {
		return nil, 0, err
	}
	payload, parseErr := sagePayload(raw)
	if status < 200 || status >= 300 {
		messagePayload := payload
		if parseErr != nil {
			messagePayload = strings.TrimSpace(string(raw))
		}
		return nil, status, sageError(status, messagePayload, validate)
	}
	if parseErr != nil {
		return nil, status, parseErr
	}

	return payload, status, nil
}

func sagePayload(raw []byte) (any, error) {
	text := strings.TrimSpace(string(raw))
	if text == "" {
		return nil, nil
	}
	var payload any
	if err := json.Unmarshal([]byte(text), &payload); err != nil {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Sage Sales Management returned invalid JSON")
	}

	return payload, nil
}

func sageError(status int, payload any, validate bool) error {
	message := sageErrorMessage(payload)
	if message == "" {
		message = "Sage Sales Management request failed with status " + strconv.Itoa(status)
	}
	if status == http.StatusTooManyRequests {
		return &contract.RuntimeError{Code: "rate_limited", Status: http.StatusTooManyRequests, Message: message}
	}
	if validate && status >= 400 && status < 500 {
		return contract.Errorf(contract.ErrCredentialInvalid, "%s", message)
	}
	if status == http.StatusBadRequest || status == http.StatusNotFound || status == http.StatusConflict || status == http.StatusUnprocessableEntity {
		return contract.Errorf(contract.ErrInvalidInput, "%s", message)
	}

	return providers.ProviderStatusError(status, message)
}

func sageErrorMessage(payload any) string {
	if text, ok := payload.(string); ok && strings.TrimSpace(text) != "" {
		return strings.TrimSpace(text)
	}
	record, ok := payload.(map[string]any)
	if !ok {
		return ""
	}
	for _, field := range []string{"message", "error", "detail", "error_description"} {
		if text, ok := record[field].(string); ok && strings.TrimSpace(text) != "" {
			return strings.TrimSpace(text)
		}
	}

	return ""
}

func sageResource(actionID string) (sageResourceConfig, string, error) {
	name := strings.TrimPrefix(actionID, "sage_sales_management.")
	config := sageOpportunities
	switch {
	case strings.Contains(name, "account"):
		config = sageAccounts
	case strings.Contains(name, "contact"):
		config = sageContacts
	}
	verb := ""
	switch {
	case strings.HasPrefix(name, "get_") && strings.HasSuffix(name, "_schema"):
		verb = "schema"
	case strings.HasPrefix(name, "list_"):
		verb = "list"
	case strings.HasPrefix(name, "get_"):
		verb = "get"
	case strings.HasPrefix(name, "create_"):
		verb = "create"
	case strings.HasPrefix(name, "update_"):
		verb = "update"
	case strings.HasPrefix(name, "delete_"):
		verb = "delete"
	default:
		return sageResourceConfig{}, "", contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", actionID)
	}

	return config, verb, nil
}

func sageObject(value any, field string) (map[string]any, error) {
	record, ok := value.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Sage Sales Management %s response was not an object", field)
	}

	return record, nil
}

func sageFirstObject(payload any) map[string]any {
	var candidate any
	if array, ok := payload.([]any); ok {
		if len(array) > 0 {
			candidate = array[0]
		}
	} else if record, ok := payload.(map[string]any); ok {
		if data, ok := record["data"].([]any); ok && len(data) > 0 {
			candidate = data[0]
		} else if data, ok := record["data"]; ok {
			candidate = data
		} else {
			candidate = record
		}
	}
	record, _ := candidate.(map[string]any)

	return record
}

func sageList(payload any, outputKey string) ([]any, error) {
	mapItems := func(items []any) ([]any, error) {
		out := make([]any, 0, len(items))
		for _, item := range items {
			record, err := sageObject(item, outputKey)
			if err != nil {
				return nil, err
			}
			out = append(out, record)
		}
		return out, nil
	}
	if array, ok := payload.([]any); ok {
		return mapItems(array)
	}
	record, err := sageObject(payload, outputKey)
	if err != nil {
		return nil, err
	}
	if array, ok := record[outputKey].([]any); ok {
		return mapItems(array)
	}
	if array, ok := record["data"].([]any); ok {
		return mapItems(array)
	}

	return nil, contract.Errorf(contract.ErrProviderRequest, "Sage Sales Management %s response missing list data", outputKey)
}

func sageRecord(payload any, outputKey string) (map[string]any, error) {
	record, err := sageObject(payload, outputKey)
	if err != nil {
		return nil, err
	}
	if value, ok := record[outputKey]; ok {
		return sageObject(value, outputKey)
	}
	if data, ok := record["data"]; ok {
		return sageObject(data, "data")
	}

	return record, nil
}

func sageID(value any) (string, error) {
	if number, ok := value.(float64); ok && number > 0 && number == float64(int64(number)) {
		return strconv.FormatInt(int64(number), 10), nil
	}
	if text, ok := value.(string); ok {
		if number, err := strconv.Atoi(text); err == nil && number > 0 {
			return strconv.Itoa(number), nil
		}
	}

	return "", contract.Errorf(contract.ErrInvalidInput, "id must be a positive integer")
}

func sageTruthyFlag(value any) string {
	truthy := false
	switch typed := value.(type) {
	case bool:
		truthy = typed
	case string:
		truthy = typed != ""
	case float64:
		truthy = typed != 0
	}
	if truthy {
		return "1"
	}

	return "0"
}

// sageSalesManagementProxy forwards caller requests to the Sage API with the
// session key, reusing the bounded generic proxy.
type sageSalesManagementProxy struct {
	executor *sageSalesManagementExecutor
}

func NewSageSalesManagementProxy() *sageSalesManagementProxy {
	return &sageSalesManagementProxy{executor: NewSageSalesManagementExecutor()}
}

func (p *sageSalesManagementProxy) Proxy(ctx context.Context, req contract.ProxyRequest) (*contract.ProxyResponse, error) {
	credential, err := readSageSalesManagementCredential(req.Credentials)
	if err != nil {
		return nil, err
	}
	sessionKey, err := p.executor.login(ctx, credential, false)
	if err != nil {
		return nil, err
	}
	forward := &providers.HTTPProxyExecutor{
		MaxResponseBytes: contract.DefaultProxyMaxResponseBytes,
		Headers: func(string) map[string]string {
			return map[string]string{"x-session-key": sessionKey}
		},
	}
	forwarded, err := json.Marshal(map[string]string{"baseUrl": p.executor.apiURL, "apiKey": sessionKey})
	if err != nil {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The Sage Sales Management Connection credential is invalid.")
	}
	req.Credentials = string(forwarded)

	return forward.Proxy(ctx, req)
}
