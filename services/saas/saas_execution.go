package saas

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"app/models"
	"app/services/contract"
)

// ExecuteAction runs one action through the managed project without touching
// local credentials. The connection must be a hosted SaaS connection with a
// complete remote selector.
func (s *Service) ExecuteAction(ctx context.Context, connection *models.Connection, actionID string, input map[string]any) (any, string, error) {
	if err := ctx.Err(); err != nil {
		return nil, "", &contract.RuntimeError{Code: "execution_cancelled", Status: http.StatusBadRequest, Message: "Action execution was cancelled."}
	}
	project, selector, err := s.executionSelector(ctx, connection)
	if err != nil {
		return nil, "", runtimeError(err)
	}
	_, config, err := s.ResolveExecutionConfig(ctx, connection.Provider, selector.ProviderConfigID, project.ManagedProjectID)
	if err != nil {
		return nil, "", runtimeError(err)
	}
	if !containsString(config.ActionIDs, actionID) {
		return nil, "", contract.RemoteError("oauth_source_unsupported", "The selected SaaS connection does not support this action.", http.StatusBadRequest, "invalid_input", "", "")
	}
	result, err := s.client().ExecuteAction(ctx, project, selector, actionID, input)
	if err != nil {
		return nil, "", runtimeError(err)
	}

	return result.Output, result.ExecutionID, nil
}

// ExecuteProxy runs one proxy request through the managed project. Invalid
// proxy input is rejected before any remote discovery or execution.
func (s *Service) ExecuteProxy(ctx context.Context, connection *models.Connection, service, endpoint, method string, query map[string]string, headers map[string]string, body []byte, contentType string) (contract.RemoteProxyResult, error) {
	if err := ctx.Err(); err != nil {
		return contract.RemoteProxyResult{}, &contract.RuntimeError{Code: "execution_cancelled", Status: http.StatusBadRequest, Message: "Proxy execution was cancelled."}
	}
	request, err := prepareProxyRequest(endpoint, method, query, headers, body, contentType)
	if err != nil {
		return contract.RemoteProxyResult{}, runtimeError(err)
	}
	project, selector, err := s.executionSelector(ctx, connection)
	if err != nil {
		return contract.RemoteProxyResult{}, runtimeError(err)
	}
	configService := service
	if configService == "" {
		configService = connection.Provider
	}
	_, config, err := s.ResolveExecutionConfig(ctx, configService, selector.ProviderConfigID, project.ManagedProjectID)
	if err != nil {
		return contract.RemoteProxyResult{}, runtimeError(err)
	}
	if !config.ProxyAvailable {
		return contract.RemoteProxyResult{}, contract.RemoteError("proxy_not_supported", "This SaaS connection does not support proxy execution.", http.StatusNotImplemented, "unsupported", "", "")
	}
	result, err := s.client().ExecuteProxy(ctx, project, selector, configService, request)
	if err != nil {
		return contract.RemoteProxyResult{}, runtimeError(err)
	}
	contentTypeOut := headerValue(result.Headers, "content-type")
	payload, err := proxyResponseBody(result)
	if err != nil {
		return contract.RemoteProxyResult{}, contract.RemoteError("oauth_source_protocol_error", "SaaS returned an incompatible proxy result.", http.StatusBadGateway, "upstream", "", result.ExecutionID)
	}

	return contract.RemoteProxyResult{
		Status:            result.Status,
		ContentType:       contentTypeOut,
		Body:              payload,
		RemoteExecutionID: result.ExecutionID,
	}, nil
}

func (s *Service) executionSelector(ctx context.Context, connection *models.Connection) (*models.ManagedProject, AccountSelector, error) {
	if connection == nil || connection.Source != models.ConnectionSourceSaas || !connection.UsesHostedCredentials() ||
		connection.ProviderConfigID == nil || connection.ExternalUserID == nil || connection.RemoteAccountID == nil {
		return nil, AccountSelector{}, &Error{Code: "oauth_source_not_configured", Message: "SaaS execution requires a configured hosted connection.", StatusCode: http.StatusServiceUnavailable}
	}
	if connection.Status != models.ConnectionActive {
		if connection.Status == models.ConnectionReauthRequired && connection.AuthType == models.AuthOAuth2 {
			return nil, AccountSelector{}, contract.Errorf(contract.ErrOAuthReauthRequired, "OAuth authorization is no longer valid. Reconnect %s.", connection.Provider)
		}
		return nil, AccountSelector{}, contract.Errorf(contract.ErrConnectionInactive, "Connection %q is %s.", connection.Name, string(connection.Status))
	}
	project, err := s.requireProject(ctx, *connection.ManagedProjectID)
	if err != nil {
		return nil, AccountSelector{}, err
	}
	selector := AccountSelector{
		ProviderConfigID:   *connection.ProviderConfigID,
		ExternalUserID:     *connection.ExternalUserID,
		ConnectedAccountID: *connection.RemoteAccountID,
	}

	return project, selector, nil
}

func prepareProxyRequest(endpoint, method string, query map[string]string, headers map[string]string, body []byte, contentType string) (ProxyRequestInput, error) {
	normalizedMethod := strings.ToUpper(strings.TrimSpace(method))
	// The SaaS proxy contract accepts only GET/POST/PUT/PATCH/DELETE; HEAD stays local-only.
	switch normalizedMethod {
	case http.MethodDelete, http.MethodGet, http.MethodPatch, http.MethodPost, http.MethodPut:
	default:
		return ProxyRequestInput{}, &Error{Code: "invalid_input", Message: "SaaS proxy supports only GET/POST/PUT/PATCH/DELETE, primitive query values, non-authentication string headers and UTF-8 JSON or text bodies; unknown fields are not allowed.", StatusCode: http.StatusBadRequest}
	}
	if strings.TrimSpace(endpoint) == "" {
		return ProxyRequestInput{}, &Error{Code: "invalid_input", Message: "SaaS proxy requires a non-empty endpoint.", StatusCode: http.StatusBadRequest}
	}
	normalizedHeaders := make(map[string]string, len(headers)+1)
	for key, value := range headers {
		if isAuthenticationHeader(key) {
			return ProxyRequestInput{}, &Error{Code: "invalid_input", Message: "Authentication headers are not supported.", StatusCode: http.StatusBadRequest}
		}
		if strings.EqualFold(key, "content-type") && !supportsProxyContentType(value) {
			return ProxyRequestInput{}, &Error{Code: "invalid_input", Message: "Only JSON and text bodies are supported.", StatusCode: http.StatusBadRequest}
		}
		normalizedHeaders[key] = value
	}
	if contentType != "" {
		if !supportsProxyContentType(contentType) {
			return ProxyRequestInput{}, &Error{Code: "invalid_input", Message: "Only JSON and text bodies are supported.", StatusCode: http.StatusBadRequest}
		}
		if headerValue(normalizedHeaders, "content-type") == "" {
			normalizedHeaders["content-type"] = contentType
		}
	}
	request := ProxyRequestInput{Endpoint: endpoint, Method: normalizedMethod}
	if len(normalizedHeaders) > 0 {
		request.Headers = normalizedHeaders
	}
	if len(query) > 0 {
		values := make(map[string]any, len(query))
		for key, value := range query {
			values[key] = value
		}
		request.Query = values
	}
	if len(body) > 0 {
		if contentType == "" {
			contentType = headerValue(normalizedHeaders, "content-type")
		}
		if contentType == "" {
			contentType = "application/json"
		}
		if strings.HasPrefix(strings.ToLower(contentType), "text/") {
			request.Body = string(body)
		} else {
			value, err := decodeRaw(body)
			if err != nil {
				return ProxyRequestInput{}, &Error{Code: "invalid_input", Message: "Only JSON and text bodies are supported.", StatusCode: http.StatusBadRequest}
			}
			request.Body = value
		}
	}

	return request, nil
}

func proxyResponseBody(result *ProxyResult) ([]byte, error) {
	if result.Status == http.StatusNoContent || result.Status == http.StatusResetContent || result.Data == nil {
		return nil, nil
	}
	contentType := headerValue(result.Headers, "content-type")
	if strings.HasPrefix(strings.ToLower(contentType), "text/") {
		if text, ok := result.Data.(string); ok {
			return []byte(text), nil
		}
	}
	return json.Marshal(result.Data)
}

func isAuthenticationHeader(name string) bool {
	switch strings.ToLower(name) {
	case "authorization", "proxy-authorization", "cookie", "set-cookie", "host", "x-api-key":
		return true
	default:
		return false
	}
}

func containsString(values []string, target string) bool {
	for _, value := range values {
		if value == target {
			return true
		}
	}

	return false
}

func runtimeError(err error) error {
	if err == nil {
		return nil
	}
	var runtimeErr *contract.RuntimeError
	if errors.As(err, &runtimeErr) {
		return runtimeErr
	}
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return &contract.RuntimeError{Code: "execution_cancelled", Status: http.StatusBadRequest, Message: "Execution was cancelled."}
	}
	var saasErr *Error
	if errors.As(err, &saasErr) {
		status := saasErr.StatusCode
		if status == 0 {
			status = http.StatusBadRequest
		}
		kind := saasErr.FailureKind
		if kind == "" {
			kind = failureKind(status)
		}
		retryAfter := saasErr.RetryAfterHeader
		if retryAfter == "" && saasErr.RetryAfter > 0 {
			retryAfter = strconv.Itoa(int(saasErr.RetryAfter / time.Second))
		}
		return contract.RemoteError(saasErr.Code, saasErr.Message, status, kind, retryAfter, saasErr.RemoteExecutionID)
	}

	return err
}

// RuntimeError maps one SaaS boundary error to the Runtime wire shape. It is
// exported for handler overlays that call ResolveConfig directly.
func RuntimeError(err error) error { return runtimeError(err) }
