package devtools

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const blazeMeterAPIBaseURL = "https://a.blazemeter.com/api/v4"

// blazeMeterCredential is the api_key Connection credential. apiKey is the
// API secret (the Basic Auth password) and apiKeyId the Basic Auth username.
type blazeMeterCredential struct {
	APIKey   string `json:"apiKey"`
	APIKeyID string `json:"apiKeyId"`
}

// blazeMeterRequest is one BlazeMeter API v4 call. strict rejects malformed
// JSON from successful responses instead of returning the text.
type blazeMeterRequest struct {
	method  string
	path    string
	query   url.Values
	body    map[string]any
	headers map[string]string
	strict  bool
}

type blazeMeterPerformanceExecutor struct {
	client  *http.Client
	baseURL string
}

func NewBlazeMeterPerformanceExecutor() *blazeMeterPerformanceExecutor {
	return &blazeMeterPerformanceExecutor{client: http.DefaultClient, baseURL: blazeMeterAPIBaseURL}
}

func (e *blazeMeterPerformanceExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	request := blazeMeterRequest{strict: false}
	query := url.Values{}
	switch req.ActionID {
	case "blaze_meter_performance.get_user":
		request.path = "/user"
	case "blaze_meter_performance.list_accounts":
		request.path = "/accounts"
		if err := blazeMeterSetPagination(query, req.Input); err != nil {
			return nil, err
		}
	case "blaze_meter_performance.list_workspaces":
		request.path = "/workspaces"
		accountID, _, err := blazeMeterPositiveInt(req.Input, "accountId", true)
		if err != nil {
			return nil, err
		}
		query.Set("accountId", strconv.Itoa(accountID))
		if enabled, ok, err := blazeMeterOptionalBool(req.Input, "enabled"); err != nil {
			return nil, err
		} else if ok {
			query.Set("enabled", strconv.FormatBool(enabled))
		}
		if text, ok, err := blazeMeterOptionalNonEmptyString(req.Input, "textFilter"); err != nil {
			return nil, err
		} else if ok {
			query.Set("textFilter", text)
		}
	case "blaze_meter_performance.list_projects":
		request.path = "/projects"
		workspaceID, _, err := blazeMeterPositiveInt(req.Input, "workspaceId", true)
		if err != nil {
			return nil, err
		}
		query.Set("workspaceId", strconv.Itoa(workspaceID))
		if err := blazeMeterSetPagination(query, req.Input); err != nil {
			return nil, err
		}
	case "blaze_meter_performance.list_tests":
		request.path = "/tests"
		workspaceID, hasWorkspace, err := blazeMeterPositiveInt(req.Input, "workspaceId", false)
		if err != nil {
			return nil, err
		}
		projectID, hasProject, err := blazeMeterPositiveInt(req.Input, "projectId", false)
		if err != nil {
			return nil, err
		}
		if !hasWorkspace && !hasProject {
			return nil, contract.Errorf(contract.ErrInvalidInput, "workspaceId or projectId is required.")
		}
		if hasWorkspace {
			query.Set("workspaceId", strconv.Itoa(workspaceID))
		}
		if hasProject {
			query.Set("projectId", strconv.Itoa(projectID))
		}
		if err := blazeMeterSetPagination(query, req.Input); err != nil {
			return nil, err
		}
	case "blaze_meter_performance.get_test":
		testID, _, err := blazeMeterPositiveInt(req.Input, "testId", true)
		if err != nil {
			return nil, err
		}
		request.path = "/tests/" + strconv.Itoa(testID)
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	credential, err := readBlazeMeterCredential(req.Credentials)
	if err != nil {
		return nil, err
	}
	request.query = query

	return blazeMeterCall(ctx, e.client, e.baseURL, credential, request)
}

// blazeMeterCall sends one request and normalizes the API v4 envelope.
func blazeMeterCall(ctx context.Context, client *http.Client, baseURL string, credential blazeMeterCredential, request blazeMeterRequest) (any, error) {
	target := strings.TrimRight(baseURL, "/") + request.path
	if len(request.query) > 0 {
		target += "?" + request.query.Encode()
	}
	headers := map[string]string{
		"authorization": blazeMeterAuthorization(credential.APIKeyID, credential.APIKey),
	}
	for name, value := range request.headers {
		headers[name] = value
	}
	method := request.method
	if method == "" {
		method = http.MethodGet
	}

	raw, status, err := providers.DoProviderCall(ctx, client, providers.ProviderCall{
		Method:  method,
		URL:     target,
		Headers: headers,
		Body:    request.body,
	})
	authorization := headers["authorization"]
	if err != nil {
		return nil, blazeMeterRedact(providers.ProviderRedactError(err, credential.APIKey), authorization)
	}
	payload, err := blazeMeterPayload(raw, status, request.strict)
	if err != nil {
		return nil, err
	}
	if status < 200 || status >= 300 {
		return nil, blazeMeterStatusError(status, payload, credential.APIKey, authorization)
	}

	return blazeMeterEnvelope(payload), nil
}

func blazeMeterAuthorization(apiKeyID, apiSecret string) string {
	return "Basic " + base64.StdEncoding.EncodeToString([]byte(apiKeyID+":"+apiSecret))
}

func blazeMeterRedact(err error, authorization string) error {
	err = providers.ProviderRedactError(err, strings.TrimPrefix(authorization, "Basic "))

	return providers.ProviderRedactError(err, authorization)
}

func readBlazeMeterCredential(credentials string) (blazeMeterCredential, error) {
	secret, err := providers.ParseAPIKeyCredential(credentials, "BlazeMeter")
	if err != nil {
		return blazeMeterCredential{}, err
	}
	var extra struct {
		APIKeyID string `json:"apiKeyId"`
	}
	if err := json.Unmarshal([]byte(credentials), &extra); err != nil {
		return blazeMeterCredential{}, contract.Errorf(contract.ErrCredentialInvalid, "The BlazeMeter Connection credential must be JSON with an apiKey and apiKeyId.")
	}
	apiKeyID := strings.TrimSpace(extra.APIKeyID)
	if apiKeyID == "" {
		return blazeMeterCredential{}, contract.Errorf(contract.ErrCredentialInvalid, "The BlazeMeter Connection credential needs an apiKeyId.")
	}

	return blazeMeterCredential{APIKey: secret, APIKeyID: apiKeyID}, nil
}

func blazeMeterPayload(raw []byte, status int, strict bool) (any, error) {
	if strings.TrimSpace(string(raw)) == "" {
		return nil, nil
	}
	var payload any
	if err := json.Unmarshal(raw, &payload); err != nil {
		if strict && status >= 200 && status < 300 {
			return nil, contract.Errorf(contract.ErrProviderRequest, "BlazeMeter returned malformed JSON.")
		}

		return string(raw), nil
	}

	return payload, nil
}

func blazeMeterStatusError(status int, payload any, secrets ...string) error {
	message := blazeMeterErrorMessage(payload)
	if message == "" {
		message = http.StatusText(status)
	}
	if message == "" {
		message = "BlazeMeter request failed"
	}
	for _, secret := range secrets {
		message = providers.ProviderRedactKey(message, secret)
	}
	switch {
	case status == http.StatusBadRequest:
		return contract.Errorf(contract.ErrInvalidInput, "%s", message)
	case status == http.StatusUnauthorized || status == http.StatusForbidden:
		return contract.Errorf(contract.ErrCredentialInvalid, "%s", message)
	default:
		return providers.ProviderStatusError(status, message)
	}
}

func blazeMeterErrorMessage(payload any) string {
	envelope, ok := payload.(map[string]any)
	if !ok {
		return ""
	}
	if errorObject, ok := envelope["error"].(map[string]any); ok {
		if message := blazeMeterScalarString(errorObject["message"]); message != "" {
			return message
		}
	}
	if message := blazeMeterScalarString(envelope["message"]); message != "" {
		return message
	}

	return blazeMeterScalarString(envelope["error"])
}

func blazeMeterScalarString(value any) string {
	switch typed := value.(type) {
	case string:
		return strings.TrimSpace(typed)
	case float64, int, int64, bool, json.Number:
		return strings.TrimSpace(fmt.Sprint(typed))
	default:
		return ""
	}
}

// blazeMeterEnvelope mirrors the reference normalization of the API v4
// envelope so every action returns the same shape.
func blazeMeterEnvelope(payload any) map[string]any {
	envelope, ok := payload.(map[string]any)
	if !ok {
		return map[string]any{
			"apiVersion": nil,
			"requestId":  nil,
			"error":      nil,
			"result":     payload,
			"total":      nil,
			"limit":      nil,
			"skip":       nil,
			"hidden":     nil,
			"raw":        map[string]any{},
		}
	}

	return map[string]any{
		"apiVersion": blazeMeterNullableInt(envelope["api_version"]),
		"requestId":  blazeMeterNullableString(envelope["request_id"]),
		"error":      blazeMeterNormalizedError(envelope["error"]),
		"result":     envelope["result"],
		"total":      blazeMeterNullableInt(envelope["total"]),
		"limit":      blazeMeterNullableInt(envelope["limit"]),
		"skip":       blazeMeterNullableInt(envelope["skip"]),
		"hidden":     blazeMeterNullableInt(envelope["hidden"]),
		"raw":        envelope,
	}
}

func blazeMeterNormalizedError(value any) any {
	if value == nil {
		return nil
	}
	errorObject, ok := value.(map[string]any)
	if !ok {
		return map[string]any{"code": nil, "message": blazeMeterNullableString(value)}
	}

	return map[string]any{
		"code":    blazeMeterNullableInt(errorObject["code"]),
		"message": blazeMeterNullableString(errorObject["message"]),
	}
}

func blazeMeterNullableString(value any) any {
	if value == nil {
		return nil
	}

	return fmt.Sprint(value)
}

func blazeMeterNullableInt(value any) any {
	switch typed := value.(type) {
	case nil:
		return nil
	case float64:
		if typed == float64(int64(typed)) {
			return int64(typed)
		}
	case int:
		return int64(typed)
	case int64:
		return typed
	case json.Number:
		if parsed, err := typed.Int64(); err == nil {
			return parsed
		}
	case string:
		if typed == "" {
			return nil
		}
		if parsed, err := strconv.ParseInt(typed, 10, 64); err == nil {
			return parsed
		}
	}

	return nil
}

func blazeMeterSetPagination(query url.Values, input map[string]any) error {
	skip, ok, err := blazeMeterNonNegativeInt(input, "skip", false)
	if err != nil {
		return err
	}
	if ok {
		query.Set("skip", strconv.Itoa(skip))
	}
	limit, ok, err := blazeMeterPositiveInt(input, "limit", false)
	if err != nil {
		return err
	}
	if ok {
		query.Set("limit", strconv.Itoa(limit))
	}

	return blazeMeterSetSort(query, input)
}

func blazeMeterSetSort(query url.Values, input map[string]any) error {
	value, ok := input["sort"]
	if !ok || value == nil {
		return nil
	}
	items, ok := value.([]any)
	if !ok {
		return contract.Errorf(contract.ErrInvalidInput, "sort must be an array of non-empty strings.")
	}
	for _, item := range items {
		text, ok := item.(string)
		if !ok || strings.TrimSpace(text) == "" {
			return contract.Errorf(contract.ErrInvalidInput, "sort must be an array of non-empty strings.")
		}
		query.Add("sort", strings.TrimSpace(text))
	}

	return nil
}

func blazeMeterPositiveInt(input map[string]any, field string, required bool) (int, bool, error) {
	value, ok, err := providers.ProviderOptionalInt(input, field)
	if err != nil {
		return 0, false, err
	}
	if !ok {
		if required {
			return 0, false, contract.Errorf(contract.ErrInvalidInput, "%s is required.", field)
		}

		return 0, false, nil
	}
	if value <= 0 {
		return 0, false, contract.Errorf(contract.ErrInvalidInput, "%s must be a positive integer.", field)
	}

	return value, true, nil
}

func blazeMeterNonNegativeInt(input map[string]any, field string, required bool) (int, bool, error) {
	value, ok, err := providers.ProviderOptionalInt(input, field)
	if err != nil {
		return 0, false, err
	}
	if !ok {
		if required {
			return 0, false, contract.Errorf(contract.ErrInvalidInput, "%s is required.", field)
		}

		return 0, false, nil
	}
	if value < 0 {
		return 0, false, contract.Errorf(contract.ErrInvalidInput, "%s must be a non-negative integer.", field)
	}

	return value, true, nil
}

func blazeMeterOptionalBool(input map[string]any, field string) (bool, bool, error) {
	value, ok := input[field]
	if !ok || value == nil {
		return false, false, nil
	}
	boolean, ok := value.(bool)
	if !ok {
		return false, false, contract.Errorf(contract.ErrInvalidInput, "%s must be a boolean.", field)
	}

	return boolean, true, nil
}

func blazeMeterOptionalNonEmptyString(input map[string]any, field string) (string, bool, error) {
	value, ok := input[field]
	if !ok || value == nil {
		return "", false, nil
	}
	text, ok := value.(string)
	if !ok || strings.TrimSpace(text) == "" {
		return "", false, contract.Errorf(contract.ErrInvalidInput, "%s must be a non-empty string.", field)
	}

	return text, true, nil
}

func blazeMeterOptionalEnum(input map[string]any, field string, allowed []string) (string, bool, error) {
	value, ok := input[field]
	if !ok || value == nil {
		return "", false, nil
	}
	text, ok := value.(string)
	if !ok {
		return "", false, contract.Errorf(contract.ErrInvalidInput, "%s must be a string.", field)
	}
	for _, candidate := range allowed {
		if text == candidate {
			return text, true, nil
		}
	}

	return "", false, contract.Errorf(contract.ErrInvalidInput, "%s must be one of %s.", field, strings.Join(allowed, ", "))
}

// blazeMeterProxy forwards caller requests to the BlazeMeter API with the
// connection's Basic credentials, reusing the bounded generic proxy.
type blazeMeterProxy struct {
	baseURL string
	resolve func(host string) ([]net.IP, error)
}

func NewBlazeMeterPerformanceProxy() *blazeMeterProxy {
	return &blazeMeterProxy{baseURL: blazeMeterAPIBaseURL}
}

func (p *blazeMeterProxy) Proxy(ctx context.Context, req contract.ProxyRequest) (*contract.ProxyResponse, error) {
	credential, err := readBlazeMeterCredential(req.Credentials)
	if err != nil {
		return nil, err
	}
	baseURL := p.baseURL
	if baseURL == "" {
		baseURL = blazeMeterAPIBaseURL
	}
	forwarded, err := json.Marshal(map[string]string{"baseUrl": baseURL, "apiKey": credential.APIKey})
	if err != nil {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The BlazeMeter Connection credential is invalid.")
	}
	req.Credentials = string(forwarded)
	forward := &providers.HTTPProxyExecutor{
		MaxResponseBytes: contract.DefaultProxyMaxResponseBytes,
		Resolve:          p.resolve,
		Headers: func(apiKey string) map[string]string {
			return map[string]string{
				"authorization": blazeMeterAuthorization(credential.APIKeyID, apiKey),
				"accept":        "application/json",
				"user-agent":    providers.ProviderUserAgent,
			}
		},
	}

	response, err := forward.Proxy(ctx, req)
	if err != nil {
		err = blazeMeterRedact(err, blazeMeterAuthorization(credential.APIKeyID, credential.APIKey))
		err = providers.ProviderRedactError(err, credential.APIKeyID+":"+credential.APIKey)

		return nil, providers.ProviderRedactError(err, credential.APIKey)
	}
	if response != nil {
		body := string(response.Body)
		authorization := blazeMeterAuthorization(credential.APIKeyID, credential.APIKey)
		body = providers.ProviderRedactKey(body, authorization)
		body = providers.ProviderRedactKey(body, strings.TrimPrefix(authorization, "Basic "))
		body = providers.ProviderRedactKey(body, credential.APIKeyID+":"+credential.APIKey)
		body = providers.ProviderRedactKey(body, credential.APIKey)
		response.Body = []byte(body)
	}

	return response, nil
}
