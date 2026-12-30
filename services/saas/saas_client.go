package saas

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"

	"go.laravel.com/httpclient"

	"app/models"
)

// ProviderConfig is one remote provider configuration returned by discovery.
type ProviderConfig struct {
	ID              string   `json:"id"`
	Service         string   `json:"service"`
	DisplayName     string   `json:"displayName"`
	CallbackURL     string   `json:"callbackUrl"`
	EffectiveScopes []string `json:"effectiveScopes"`
	ActionIDs       []string `json:"actionIds"`
	ProxyAvailable  bool     `json:"proxyAvailable"`
}

// Discovery is the managed project's execution capability document.
type Discovery struct {
	ProjectID       string           `json:"projectId"`
	ProviderConfigs []ProviderConfig `json:"providerConfigs"`
}

// AccountSelector identifies one remote connected account for execution.
type AccountSelector struct {
	ProviderConfigID   string `json:"providerConfigId"`
	ExternalUserID     string `json:"userId"`
	ConnectedAccountID string `json:"connectedAccountId"`
}

// ActionResult is the remote side of one SaaS action execution.
type ActionResult struct {
	ExecutionID string
	ActionID    string
	Output      any
}

// ProxyResult is the remote side of one SaaS proxy execution.
type ProxyResult struct {
	ExecutionID string
	Status      int
	Headers     map[string]string
	Data        any
}

// Client is the execution and discovery boundary of the managed project.
// Tests replace it with a fake; the HTTP implementation talks to the same
// /v1/saas API as the OAuth Remote seam.
type Client interface {
	Discover(ctx context.Context, project *models.ManagedProject) (*Discovery, error)
	ExecuteAction(ctx context.Context, project *models.ManagedProject, selector AccountSelector, actionID string, input any) (*ActionResult, error)
	ExecuteProxy(ctx context.Context, project *models.ManagedProject, selector AccountSelector, service string, request ProxyRequestInput) (*ProxyResult, error)
}

// ProxyRequestInput is the normalized proxy request forwarded to the managed
// project.
type ProxyRequestInput struct {
	Endpoint string            `json:"endpoint"`
	Method   string            `json:"method"`
	Query    map[string]any    `json:"query,omitempty"`
	Headers  map[string]string `json:"headers,omitempty"`
	Body     any               `json:"body,omitempty"`
}

type httpClient struct{}

func (s *Service) client() Client {
	if s.Client == nil {
		return httpClient{}
	}

	return s.Client
}

func (httpClient) Discover(ctx context.Context, project *models.ManagedProject) (*Discovery, error) {
	var raw struct {
		ProjectID       *string `json:"projectId"`
		ProviderConfigs []struct {
			ID              *string  `json:"id"`
			Service         *string  `json:"service"`
			DisplayName     *string  `json:"displayName"`
			CallbackURL     *string  `json:"callbackUrl"`
			EffectiveScopes []string `json:"effectiveScopes"`
			ActionIDs       []string `json:"actionIds"`
			ProxyAvailable  *bool    `json:"proxyAvailable"`
		} `json:"providerConfigs"`
	}
	if err := requestJSON(ctx, project, http.MethodGet, "/oauth/provider-configs", nil, 30*time.Second, &raw); err != nil {
		return nil, err
	}
	if raw.ProjectID == nil || *raw.ProjectID == "" || raw.ProviderConfigs == nil {
		return nil, protocolError("SaaS returned fields that do not match the expected API contract.")
	}
	discovery := &Discovery{ProjectID: *raw.ProjectID, ProviderConfigs: make([]ProviderConfig, 0, len(raw.ProviderConfigs))}
	seen := map[string]bool{}
	for _, item := range raw.ProviderConfigs {
		if item.ID == nil || *item.ID == "" || item.Service == nil || *item.Service == "" ||
			item.DisplayName == nil || item.CallbackURL == nil || item.ProxyAvailable == nil ||
			item.EffectiveScopes == nil || item.ActionIDs == nil {
			return nil, protocolError("SaaS returned fields that do not match the expected API contract.")
		}
		if seen[*item.ID] {
			return nil, protocolError("SaaS discovery contains duplicate configuration IDs.")
		}
		seen[*item.ID] = true
		callback, err := url.Parse(*item.CallbackURL)
		if err != nil || (callback.Scheme != "http" && callback.Scheme != "https") || callback.Host == "" {
			return nil, protocolError("SaaS returned fields that do not match the expected API contract.")
		}
		for _, scope := range item.EffectiveScopes {
			if scope == "" {
				return nil, protocolError("SaaS returned fields that do not match the expected API contract.")
			}
		}
		for _, actionID := range item.ActionIDs {
			if actionID == "" {
				return nil, protocolError("SaaS returned fields that do not match the expected API contract.")
			}
		}
		discovery.ProviderConfigs = append(discovery.ProviderConfigs, ProviderConfig{
			ID:              *item.ID,
			Service:         *item.Service,
			DisplayName:     *item.DisplayName,
			CallbackURL:     *item.CallbackURL,
			EffectiveScopes: item.EffectiveScopes,
			ActionIDs:       item.ActionIDs,
			ProxyAvailable:  *item.ProxyAvailable,
		})
	}

	return discovery, nil
}

func (httpClient) ExecuteAction(ctx context.Context, project *models.ManagedProject, selector AccountSelector, actionID string, input any) (*ActionResult, error) {
	body := map[string]any{
		"providerConfigId":   selector.ProviderConfigID,
		"userId":             selector.ExternalUserID,
		"connectedAccountId": selector.ConnectedAccountID,
		"input":              input,
	}
	raw, err := executeRequest(ctx, project, http.MethodPost, "/actions/"+url.PathEscape(actionID), body, 300*time.Second)
	if err != nil {
		return nil, err
	}
	if _, present := raw.data["output"]; !present {
		return nil, protocolError("SaaS returned an incompatible action result.")
	}
	executionID, ok := raw.identifierField("executionId")
	if !ok {
		return nil, protocolError("SaaS returned fields that do not match the expected API contract.")
	}
	resultAction, ok := raw.data["actionId"].(string)
	if !ok || resultAction != actionID {
		return nil, protocolError("SaaS returned an incompatible action result.")
	}
	return &ActionResult{ExecutionID: executionID, ActionID: resultAction, Output: raw.data["output"]}, nil
}

func (httpClient) ExecuteProxy(ctx context.Context, project *models.ManagedProject, selector AccountSelector, service string, request ProxyRequestInput) (*ProxyResult, error) {
	body := map[string]any{
		"providerConfigId":   selector.ProviderConfigID,
		"userId":             selector.ExternalUserID,
		"connectedAccountId": selector.ConnectedAccountID,
		"request":            request,
	}
	raw, err := executeRequest(ctx, project, http.MethodPost, "/proxy/"+url.PathEscape(service), body, 300*time.Second)
	if err != nil {
		return nil, err
	}
	if metaService, _ := raw.meta["service"].(string); metaService != service {
		return nil, protocolError("SaaS returned an incompatible proxy result.")
	}
	executionID, ok := rawIdentifier(raw.meta["executionId"])
	if !ok {
		return nil, protocolError("SaaS returned fields that do not match the expected API contract.")
	}
	for key := range raw.data {
		switch key {
		case "status", "headers", "data":
		default:
			return nil, protocolError("SaaS returned an incompatible proxy result.")
		}
	}
	statusValue, ok := numberValue(raw.data["status"])
	if !ok || statusValue < 200 || statusValue > 599 {
		return nil, protocolError("SaaS returned an incompatible proxy result.")
	}
	headers := map[string]string{}
	if rawHeaders, ok := raw.data["headers"].(map[string]any); ok {
		for key, value := range rawHeaders {
			text, ok := value.(string)
			if !ok {
				return nil, protocolError("SaaS returned invalid proxy headers.")
			}
			headers[key] = text
		}
	} else {
		return nil, protocolError("SaaS returned invalid proxy headers.")
	}
	if contentType := headerValue(headers, "content-type"); contentType != "" && !supportsProxyContentType(contentType) {
		return nil, protocolError("SaaS proxy supports only JSON and UTF-8 text responses.")
	}
	if _, present := raw.data["data"]; !present {
		return nil, protocolError("SaaS returned an incompatible proxy result.")
	}

	return &ProxyResult{ExecutionID: executionID, Status: statusValue, Headers: headers, Data: raw.data["data"]}, nil
}

func executeRequest(ctx context.Context, project *models.ManagedProject, method, path string, body any, timeout time.Duration) (envelope, error) {
	client := httpclient.Token(project.ValuePlain()).AcceptJSON().Timeout(timeout).CheckRedirect(blockRedirects)
	if body != nil {
		client = client.JSON(body)
	}
	response, err := client.Send(ctx, method, strings.TrimRight(project.BaseURL, "/")+"/v1/saas"+path)
	if err != nil {
		if ctx.Err() != nil {
			return envelope{}, ctx.Err()
		}
		var connErr *httpclient.ConnectionError
		if errors.As(err, &connErr) && connErr.Timeout() {
			return envelope{}, &Error{Code: "oauth_source_unavailable", Message: "SaaS request timed out.", StatusCode: http.StatusGatewayTimeout, Reason: "timeout"}
		}
		return envelope{}, &Error{Code: "oauth_source_unavailable", Message: "SaaS request failed. Check connectivity, proxy settings and TLS certificates.", StatusCode: http.StatusBadGateway, Reason: "network"}
	}
	if len(response.Body) > 64*1024*1024 {
		return envelope{}, &Error{Code: "oauth_source_response_too_large", Message: "SaaS execution response exceeds the 64 MiB JSON limit.", StatusCode: http.StatusBadGateway}
	}
	parsed, decodeErr := decodeEnvelope(response.Body)
	if failure := executionFailure(response, parsed, decodeErr); failure != nil {
		return envelope{}, failure
	}
	if !response.Successful() {
		return envelope{}, statusError(response)
	}
	if decodeErr != nil || parsed.success == nil || !*parsed.success {
		return envelope{}, protocolError("SaaS returned an invalid response envelope.")
	}
	if parsed.data == nil {
		return envelope{}, protocolError("SaaS returned an invalid response envelope.")
	}

	return parsed, nil
}

func requestJSON(ctx context.Context, project *models.ManagedProject, method, path string, body any, timeout time.Duration, target any) error {
	client := httpclient.Token(project.ValuePlain()).AcceptJSON().Timeout(timeout).CheckRedirect(blockRedirects)
	if body != nil {
		client = client.JSON(body)
	}
	response, err := client.Send(ctx, method, strings.TrimRight(project.BaseURL, "/")+"/v1/saas"+path)
	if err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		var connErr *httpclient.ConnectionError
		if errors.As(err, &connErr) && connErr.Timeout() {
			return &Error{Code: "oauth_source_unavailable", Message: "SaaS request timed out.", StatusCode: http.StatusGatewayTimeout, Reason: "timeout"}
		}
		return &Error{Code: "oauth_source_unavailable", Message: "SaaS request failed. Check connectivity, proxy settings and TLS certificates.", StatusCode: http.StatusBadGateway, Reason: "network"}
	}
	if len(response.Body) > 4*1024*1024 {
		return &Error{Code: "oauth_source_unavailable", Message: "SaaS returned a response exceeding the 4 MiB limit for project and account requests.", StatusCode: http.StatusBadGateway, Reason: "too_large"}
	}
	parsed, decodeErr := decodeEnvelope(response.Body)
	if !response.Successful() {
		return statusError(response)
	}
	if decodeErr != nil || parsed.success == nil || !*parsed.success || parsed.data == nil {
		return protocolError("SaaS returned an invalid response envelope.")
	}
	encoded, err := json.Marshal(parsed.data)
	if err != nil {
		return protocolError("SaaS returned an invalid response envelope.")
	}
	if err := json.Unmarshal(encoded, target); err != nil {
		return protocolError("SaaS returned fields that do not match the expected API contract.")
	}

	return nil
}

type envelope struct {
	success      *bool
	data         map[string]any
	errorCode    string
	executionID  string
	meta         map[string]any
	parsedObject bool
}

func decodeEnvelope(body []byte) (envelope, error) {
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(body, &raw); err != nil {
		return envelope{}, err
	}
	result := envelope{parsedObject: true}
	if value, ok := raw["success"]; ok {
		var success bool
		if err := json.Unmarshal(value, &success); err == nil {
			result.success = &success
		}
	}
	if value, ok := raw["errorCode"]; ok {
		_ = json.Unmarshal(value, &result.errorCode)
	}
	if value, ok := raw["executionId"]; ok {
		_ = json.Unmarshal(value, &result.executionID)
	}
	if value, ok := raw["data"]; ok {
		var data map[string]any
		if err := decodeRawMap(value, &data); err == nil {
			result.data = data
		}
	}
	if value, ok := raw["meta"]; ok {
		var meta map[string]any
		if err := decodeRawMap(value, &meta); err == nil {
			result.meta = meta
		}
	}

	return result, nil
}

func executionFailure(response *httpclient.Response, parsed envelope, decodeErr error) *Error {
	if !parsed.parsedObject {
		return nil
	}
	if parsed.success != nil && *parsed.success {
		return nil
	}
	if !parsed.parsedObject || parsed.errorCode == "" {
		return nil
	}
	code := parsed.errorCode
	known, ok := executionErrors[code]
	if !ok {
		code = "oauth_source_unavailable"
		known = executionErrors["oauth_source_unavailable"]
	}
	remoteID := ""
	if value, ok := rawIdentifier(parsed.executionID); ok {
		remoteID = value
	} else if parsed.meta != nil {
		if value, ok := rawIdentifier(parsed.meta["executionId"]); ok {
			remoteID = value
		}
	}

	return &Error{
		Code:              code,
		Message:           known.message,
		StatusCode:        known.status,
		FailureKind:       failureKind(known.status),
		RetryAfterHeader:  retryAfterHeader(response.Header),
		RemoteExecutionID: remoteID,
	}
}

func protocolError(message string) *Error {
	return &Error{Code: "oauth_source_protocol_error", Message: message, StatusCode: http.StatusBadGateway}
}

func statusError(response *httpclient.Response) *Error {
	switch response.Status {
	case http.StatusUnauthorized, http.StatusForbidden:
		return &Error{Code: "oauth_source_unauthorized", Message: "SaaS project key was rejected. Update the project configuration.", StatusCode: http.StatusServiceUnavailable}
	case http.StatusNotFound:
		return &Error{Code: "oauth_source_not_found", Message: "SaaS resource was not found.", StatusCode: http.StatusNotFound}
	case http.StatusTooManyRequests:
		return &Error{Code: "oauth_source_rate_limited", Message: "SaaS request was rate limited.", StatusCode: http.StatusTooManyRequests, RetryAfterHeader: retryAfterHeader(response.Header), FailureKind: failureKind(http.StatusTooManyRequests)}
	default:
		if response.Status >= 300 && response.Status < 400 {
			return &Error{Code: "oauth_source_unavailable", Message: "SaaS returned an HTTP redirect. Redirects are blocked to protect the project key. Check the SaaS address.", StatusCode: http.StatusBadGateway, Reason: "redirect"}
		}
		return &Error{Code: "oauth_source_unavailable", Message: fmt.Sprintf("SaaS returned HTTP %d. Check the SaaS service logs.", response.Status), StatusCode: http.StatusBadGateway}
	}
}

var executionErrors = map[string]struct {
	message string
	status  int
}{
	"invalid_input":               {"SaaS rejected the action or proxy input. Check the remote schema.", http.StatusBadRequest},
	"scope_missing":               {"The SaaS account is missing required scopes.", http.StatusForbidden},
	"policy_denied":               {"SaaS execution policy denied this request.", http.StatusForbidden},
	"credential_expired":          {"The SaaS account requires reauthorization.", http.StatusConflict},
	"app_not_ready":               {"The SaaS account is not ready for execution.", http.StatusConflict},
	"connected_account_not_found": {"The selected SaaS account was not found.", http.StatusNotFound},
	"provider_config_not_found":   {"The selected SaaS provider configuration was not found.", http.StatusNotFound},
	"provider_not_found":          {"The requested SaaS provider was not found.", http.StatusNotFound},
	"provider_not_configured":     {"The SaaS provider is not configured.", http.StatusServiceUnavailable},
	"proxy_not_supported":         {"This SaaS connection does not support proxy execution.", http.StatusNotImplemented},
	"proxy_upstream_error":        {"The SaaS proxy upstream request failed.", http.StatusBadGateway},
	"proxy_upstream_timeout":      {"The SaaS proxy upstream request timed out.", http.StatusGatewayTimeout},
	"proxy_response_too_large":    {"The SaaS proxy response exceeded its size limit.", http.StatusBadGateway},
	"rate_limited":                {"SaaS execution was rate limited.", http.StatusTooManyRequests},
	"insufficient_credit":         {"SaaS execution has insufficient credit.", http.StatusPaymentRequired},
	"provider_error":              {"The SaaS provider request failed.", http.StatusBadGateway},
	"oauth_source_unavailable":    {"SaaS execution failed.", http.StatusBadGateway},
	"oauth_source_protocol_error": {"SaaS returned fields that do not match the expected API contract.", http.StatusBadGateway},
}

func failureKind(status int) string {
	switch status {
	case http.StatusBadRequest, http.StatusUnprocessableEntity:
		return "invalid_input"
	case http.StatusUnauthorized:
		return "unauthorized"
	case http.StatusPaymentRequired:
		return "payment_required"
	case http.StatusForbidden:
		return "forbidden"
	case http.StatusNotFound:
		return "not_found"
	case http.StatusConflict:
		return "conflict"
	case http.StatusRequestEntityTooLarge:
		return "too_large"
	case http.StatusTooManyRequests:
		return "rate_limited"
	case http.StatusInternalServerError:
		return "internal"
	case http.StatusNotImplemented:
		return "unsupported"
	case http.StatusBadGateway:
		return "upstream"
	case http.StatusServiceUnavailable:
		return "unavailable"
	case http.StatusGatewayTimeout:
		return "timeout"
	default:
		return "upstream"
	}
}

func blockRedirects(_ *http.Request, _ []*http.Request) error {
	return http.ErrUseLastResponse
}

func retryAfterHeader(header http.Header) string {
	value := strings.TrimSpace(header.Get("Retry-After"))
	if value == "" {
		return ""
	}
	if _, err := time.ParseDuration(value + "s"); err == nil && isDigits(value) {
		return value
	}
	if _, err := http.ParseTime(value); err == nil {
		return value
	}

	return ""
}

func isDigits(value string) bool {
	if value == "" {
		return false
	}
	for _, r := range value {
		if r < '0' || r > '9' {
			return false
		}
	}

	return true
}

var identifierPattern = regexp.MustCompile(`^[A-Za-z0-9_.:-]+$`)

func rawIdentifier(value any) (string, bool) {
	text, ok := value.(string)
	if !ok || len(text) == 0 || len(text) > 256 || !identifierPattern.MatchString(text) {
		return "", false
	}

	return text, true
}

func (e envelope) identifierField(name string) (string, bool) {
	return rawIdentifier(e.data[name])
}

func numberValue(value any) (int, bool) {
	switch typed := value.(type) {
	case int64:
		return int(typed), true
	case int:
		return typed, true
	case float64:
		if typed != float64(int(typed)) {
			return 0, false
		}
		return int(typed), true
	case json.Number:
		parsed, err := typed.Int64()
		if err != nil {
			return 0, false
		}
		return int(parsed), true
	default:
		return 0, false
	}
}

func decodeRaw(raw json.RawMessage) (any, error) {
	if len(raw) == 0 {
		return nil, nil
	}
	var value any
	decoder := json.NewDecoder(strings.NewReader(string(raw)))
	decoder.UseNumber()
	if err := decoder.Decode(&value); err != nil {
		return nil, err
	}
	normalized, err := normalizeNumbers(value)
	if err != nil {
		return nil, err
	}

	return normalized, nil
}

func decodeRawMap(raw json.RawMessage, target *map[string]any) error {
	value, err := decodeRaw(raw)
	if err != nil {
		return err
	}
	object, ok := value.(map[string]any)
	if !ok {
		return errors.New("not an object")
	}
	*target = object

	return nil
}

// normalizeNumbers converts json.Number values to float64/int so downstream
// JSON encoding keeps the original numeric shape.
func normalizeNumbers(value any) (any, error) {
	switch typed := value.(type) {
	case json.Number:
		if integer, err := typed.Int64(); err == nil {
			return integer, nil
		}
		number, err := typed.Float64()
		if err != nil {
			return nil, err
		}

		return number, nil
	case map[string]any:
		for key, item := range typed {
			normalized, err := normalizeNumbers(item)
			if err != nil {
				return nil, err
			}
			typed[key] = normalized
		}
	case []any:
		for index, item := range typed {
			normalized, err := normalizeNumbers(item)
			if err != nil {
				return nil, err
			}
			typed[index] = normalized
		}
	}

	return value, nil
}

func headerValue(headers map[string]string, name string) string {
	for key, value := range headers {
		if strings.EqualFold(key, name) {
			return value
		}
	}

	return ""
}

func supportsProxyContentType(value string) bool {
	parts := strings.Split(strings.ToLower(value), ";")
	mediaType := strings.TrimSpace(parts[0])
	if !(strings.HasPrefix(mediaType, "text/") || mediaType == "application/json" || strings.HasSuffix(mediaType, "+json")) {
		return false
	}
	for _, parameter := range parts[1:] {
		parameter = strings.TrimSpace(parameter)
		if !strings.HasPrefix(parameter, "charset") {
			continue
		}
		key, value, ok := strings.Cut(parameter, "=")
		if !ok || strings.TrimSpace(key) != "charset" {
			return false
		}
		charset := strings.Trim(strings.TrimSpace(value), `"`)
		if charset != "utf-8" && charset != "utf8" && charset != "us-ascii" {
			return false
		}
	}

	return true
}
