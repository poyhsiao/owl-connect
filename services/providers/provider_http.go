package providers

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"mime/multipart"
	"net/http"
	"net/textproto"
	"net/url"
	"os"
	"reflect"
	"strings"
	"time"

	"app/services/contract"
)

const (
	ProviderUserAgent        = "owl-connect/1.0"
	ProviderMaxResponseBytes = 10 << 20
	ProviderRequestTimeout   = 30 * time.Second
)

// MultipartPart is one part of a multipart/form-data request body.
type MultipartPart struct {
	Name        string
	FileName    string
	ContentType string
	Content     []byte
}

// MultipartBody is an ordered multipart/form-data body.
type MultipartBody struct {
	Parts []MultipartPart
}

func (m *MultipartBody) encode() ([]byte, string, error) {
	var buffer bytes.Buffer
	writer := multipart.NewWriter(&buffer)
	for _, part := range m.Parts {
		if part.FileName == "" {
			if err := writer.WriteField(part.Name, string(part.Content)); err != nil {
				return nil, "", contract.Errorf(contract.ErrInvalidInput, "The multipart body is invalid.")
			}
			continue
		}
		header := make(textproto.MIMEHeader)
		header.Set("Content-Disposition", fmt.Sprintf(`form-data; name=%q; filename=%q`, part.Name, part.FileName))
		if part.ContentType != "" {
			header.Set("Content-Type", part.ContentType)
		}
		section, err := writer.CreatePart(header)
		if err != nil {
			return nil, "", contract.Errorf(contract.ErrInvalidInput, "The multipart body is invalid.")
		}
		if _, err := section.Write(part.Content); err != nil {
			return nil, "", contract.Errorf(contract.ErrInvalidInput, "The multipart body is invalid.")
		}
	}
	if err := writer.Close(); err != nil {
		return nil, "", contract.Errorf(contract.ErrInvalidInput, "The multipart body is invalid.")
	}

	return buffer.Bytes(), writer.FormDataContentType(), nil
}

// providerCall is one bounded HTTP request made by a Go provider executor.
type ProviderCall struct {
	Method string
	URL    string
	Body   any
	// RawBody, when set, is sent verbatim and takes precedence over Body.
	RawBody string
	// Form, when set, is sent as an application/x-www-form-urlencoded body and
	// takes precedence over Body.
	Form url.Values
	// Multipart, when set, is sent as a multipart/form-data body. RawBody takes
	// precedence over it; it takes precedence over Body and Form.
	Multipart *MultipartBody
	Headers   map[string]string
	// Timeout overrides providerRequestTimeout for this call; zero keeps the
	// shared default.
	Timeout time.Duration
	// ResponseHeader, when set, receives the upstream response headers so a
	// provider executor can surface values such as Retry-After.
	ResponseHeader *http.Header
	// MaxResponseBytes overrides ProviderMaxResponseBytes for this call;
	// zero keeps the shared default. Binary artifacts use it when the
	// provider's own limit is larger than the JSON default.
	MaxResponseBytes int64
}

// providerBodyPresent reports whether body carries a value to send. An
// interface holding a nil map, slice or pointer is not nil itself, but
// marshaling it would send a bare JSON null.
func ProviderBodyPresent(body any) bool {
	if body == nil {
		return false
	}
	value := reflect.ValueOf(body)
	switch value.Kind() {
	case reflect.Map, reflect.Pointer, reflect.Slice:
		return !value.IsNil()
	}
	return true
}

// doProviderCall performs one request with a timeout and a response size cap.
// It returns the raw body and status even for non-2xx responses so the caller
// can map the provider's error payload.
func DoProviderCall(ctx context.Context, client *http.Client, call ProviderCall) ([]byte, int, error) {
	if client == nil {
		client = http.DefaultClient
	}
	timeout := ProviderRequestTimeout
	if call.Timeout > 0 {
		timeout = call.Timeout
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	var body io.Reader
	contentType := ""
	switch {
	case call.RawBody != "":
		body = strings.NewReader(call.RawBody)
		contentType = "application/json"
	case call.Multipart != nil:
		encoded, boundaryContentType, err := call.Multipart.encode()
		if err != nil {
			return nil, 0, err
		}
		body = bytes.NewReader(encoded)
		contentType = boundaryContentType
	case call.Form != nil:
		body = strings.NewReader(call.Form.Encode())
		contentType = "application/x-www-form-urlencoded"
	case ProviderBodyPresent(call.Body):
		raw, err := json.Marshal(call.Body)
		if err != nil {
			return nil, 0, contract.Errorf(contract.ErrInvalidInput, "The request body is not JSON serializable.")
		}
		body = bytes.NewReader(raw)
		contentType = "application/json"
	}

	request, err := http.NewRequestWithContext(ctx, call.Method, call.URL, body)
	if err != nil {
		return nil, 0, contract.Errorf(contract.ErrInvalidInput, "The provider request URL is invalid.")
	}
	request.Header.Set("accept", "application/json")
	request.Header.Set("user-agent", ProviderUserAgent)
	if contentType != "" {
		request.Header.Set("content-type", contentType)
	}
	for name, value := range call.Headers {
		request.Header.Set(name, value)
	}

	response, err := client.Do(request)
	if err != nil {
		return nil, 0, contract.Errorf(contract.ErrProviderRequest, "Provider request failed: %s.", err)
	}
	defer response.Body.Close()
	if call.ResponseHeader != nil {
		*call.ResponseHeader = response.Header.Clone()
	}

	limit := int64(ProviderMaxResponseBytes)
	if call.MaxResponseBytes > 0 {
		limit = call.MaxResponseBytes
	}
	raw, err := io.ReadAll(io.LimitReader(response.Body, limit+1))
	if err != nil {
		return nil, response.StatusCode, contract.Errorf(contract.ErrProviderRequest, "Reading the provider response failed: %s.", err)
	}
	if int64(len(raw)) > limit {
		return nil, response.StatusCode, contract.Errorf(contract.ErrProviderRequest, "The provider response exceeded %d bytes.", limit)
	}

	return raw, response.StatusCode, nil
}

// allowPrivateNetwork reports whether the deployment opts into private-network
// provider endpoints (OOMOL_CONNECT_ALLOW_PRIVATE_NETWORK).
func AllowPrivateNetwork() bool {
	switch strings.ToLower(strings.TrimSpace(os.Getenv("OOMOL_CONNECT_ALLOW_PRIVATE_NETWORK"))) {
	case "1", "true", "yes":
		return true
	default:
		return false
	}
}

// ProviderStatusError maps an upstream HTTP status onto the /v1 error codes.
func ProviderStatusError(status int, message string) error {
	// An upstream error payload can arrive with a success status; never echo a
	// 2xx/3xx back as the failure status.
	if status < http.StatusBadRequest {
		status = http.StatusBadGateway
	}
	if strings.TrimSpace(message) == "" {
		message = fmt.Sprintf("Provider request failed with HTTP %d.", status)
	}
	if status == http.StatusTooManyRequests {
		return &contract.RuntimeError{Code: "rate_limited", Status: http.StatusTooManyRequests, Message: message}
	}
	// Upstream 401/403 mean the provider rejected the request itself (a bad or
	// missing provider key, a blocked pool), never the caller's credentials, so
	// they surface like 5xx as provider_error/502 (issue #45). A provider that
	// genuinely needs the raw status must opt out explicitly before calling this.
	if status == 0 || status >= 500 || status == http.StatusUnauthorized || status == http.StatusForbidden {
		status = http.StatusBadGateway
	}

	return &contract.RuntimeError{Code: "provider_error", Status: status, Message: message}
}

// ProviderExtractErrorMessage pulls a human-readable message out of common
// upstream JSON error envelopes, returning "" when none is present.
func ProviderExtractErrorMessage(raw []byte) string {
	if len(bytes.TrimSpace(raw)) == 0 {
		return ""
	}
	var value any
	if err := json.Unmarshal(raw, &value); err != nil {
		return ""
	}
	if text, ok := value.(string); ok && strings.TrimSpace(text) != "" {
		return strings.TrimSpace(text)
	}
	object, ok := value.(map[string]any)
	if !ok {
		return ""
	}
	for _, key := range []string{"detail", "message", "error", "title", "error_description"} {
		if text, ok := object[key].(string); ok && strings.TrimSpace(text) != "" {
			return strings.TrimSpace(text)
		}
	}
	for _, key := range []string{"errors", "error"} {
		items, ok := object[key].([]any)
		if !ok {
			continue
		}
		for _, item := range items {
			if entry, ok := item.(map[string]any); ok {
				if text, ok := entry["message"].(string); ok && strings.TrimSpace(text) != "" {
					return strings.TrimSpace(text)
				}
			}
		}
	}
	return ""
}

// ProviderUpstreamError maps an upstream status and JSON error body onto the
// /v1 error contract and scrubs secret from the resulting message.
func ProviderUpstreamError(raw []byte, status int, secret, label string) error {
	message := ProviderExtractErrorMessage(raw)
	if message == "" {
		message = fmt.Sprintf("%s request failed with HTTP %d.", label, status)
	}

	return ProviderRedactError(ProviderStatusError(status, message), secret)
}

// providerAPIKey parses an optional {"apiKey":"..."} connection credential.
// An empty credential means no key. label names the provider in error
// messages; required rejects a present-but-blank key.
func ProviderAPIKey(credentials, label string, required bool) (string, error) {
	if strings.TrimSpace(credentials) == "" {
		return "", nil
	}

	var credential struct {
		APIKey string `json:"apiKey"`
	}
	if err := json.Unmarshal([]byte(credentials), &credential); err != nil {
		return "", contract.Errorf(contract.ErrCredentialInvalid, "The %s Connection credential must be JSON with an apiKey.", label)
	}
	apiKey := strings.TrimSpace(credential.APIKey)
	if required && apiKey == "" {
		return "", contract.Errorf(contract.ErrCredentialInvalid, "The %s Connection credential needs an apiKey.", label)
	}

	return apiKey, nil
}

// ProviderRedactKey removes secrets, raw or URL-escaped, from a message.
func ProviderRedactKey(message string, secrets ...string) string {
	for _, secret := range secrets {
		if secret == "" {
			continue
		}
		for _, candidate := range []string{url.PathEscape(secret), url.QueryEscape(secret), secret} {
			if candidate != "" {
				message = strings.ReplaceAll(message, candidate, "[REDACTED]")
			}
		}
	}

	return message
}

// ProviderExtractErrorMessage pulls a human-readable message out of common
// upstream JSON error envelopes, returning "" when none is present.
func ProviderExtractErrorMessage(raw []byte) string {
	if len(bytes.TrimSpace(raw)) == 0 {
		return ""
	}
	var value any
	if err := json.Unmarshal(raw, &value); err != nil {
		return ""
	}
	if text, ok := value.(string); ok && strings.TrimSpace(text) != "" {
		return strings.TrimSpace(text)
	}
	object, ok := value.(map[string]any)
	if !ok {
		return ""
	}
	for _, key := range []string{"detail", "message", "error", "title", "error_description"} {
		if text, ok := object[key].(string); ok && strings.TrimSpace(text) != "" {
			return strings.TrimSpace(text)
		}
	}
	for _, key := range []string{"errors", "error"} {
		items, ok := object[key].([]any)
		if !ok {
			continue
		}
		for _, item := range items {
			if entry, ok := item.(map[string]any); ok {
				if text, ok := entry["message"].(string); ok && strings.TrimSpace(text) != "" {
					return strings.TrimSpace(text)
				}
			}
		}
	}
	return ""
}

// ProviderUpstreamError maps an upstream status and JSON error body onto the
// /v1 error contract and scrubs secret from the resulting message.
func ProviderUpstreamError(raw []byte, status int, secret, label string) error {
	message := ProviderExtractErrorMessage(raw)
	if message == "" {
		message = fmt.Sprintf("%s request failed with HTTP %d.", label, status)
	}

	return ProviderRedactError(ProviderStatusError(status, message), secret)
}

// ProviderRedactError scrubs a secret from a contract.RuntimeError message (copying it,
// never mutating the shared sentinel) or from an arbitrary error's text.
func ProviderRedactError(err error, secret string) error {
	return ProviderRedactAll(err, secret)
}

// ProviderRedactAll scrubs multiple secrets from a runtime or arbitrary error.
func ProviderRedactAll(err error, secrets ...string) error {
	if len(secrets) == 0 {
		return err
	}

	var runtimeError *contract.RuntimeError
	if errors.As(err, &runtimeError) && runtimeError != nil {
		redacted := *runtimeError
		redacted.Message = ProviderRedactKey(redacted.Message, secrets...)

		return &redacted
	}

	return contract.Errorf(contract.ErrProviderRequest, "%s", ProviderRedactKey(err.Error(), secrets...))
}

func ProviderInputString(input map[string]any, name string) (string, error) {
	value, ok := input[name].(string)
	if !ok || strings.TrimSpace(value) == "" {
		return "", contract.Errorf(contract.ErrInvalidInput, "%s must be a non-empty string.", name)
	}

	return value, nil
}

func ProviderOptionalString(input map[string]any, name string) string {
	value, _ := input[name].(string)

	return value
}

func ProviderOptionalNumber(input map[string]any, name string) (float64, bool, error) {
	switch value := input[name].(type) {
	case nil:
		return 0, false, nil
	case int:
		return float64(value), true, nil
	case float64:
		if math.IsNaN(value) || math.IsInf(value, 0) {
			return 0, false, contract.Errorf(contract.ErrInvalidInput, "%s must be a finite number.", name)
		}

		return value, true, nil
	default:
		return 0, false, contract.Errorf(contract.ErrInvalidInput, "%s must be a number.", name)
	}
}

func ProviderOptionalInt(input map[string]any, name string) (int, bool, error) {
	switch value := input[name].(type) {
	case nil:
		return 0, false, nil
	case int:
		return value, true, nil
	case float64:
		if value != math.Trunc(value) {
			return 0, false, contract.Errorf(contract.ErrInvalidInput, "%s must be an integer.", name)
		}

		return int(value), true, nil
	default:
		return 0, false, contract.Errorf(contract.ErrInvalidInput, "%s must be an integer.", name)
	}
}

// providerJSONValue decodes a JSON document; an empty body decodes to nil.
func ProviderJSONValue(raw []byte) (any, error) {
	if len(bytes.TrimSpace(raw)) == 0 {
		return nil, nil
	}

	var value any
	if err := json.Unmarshal(raw, &value); err != nil {
		return nil, contract.Errorf(contract.ErrProviderRequest, "The provider returned invalid JSON.")
	}

	return value, nil
}

// providerJSONValueExact is providerJSONValue preserving numeric precision:
// identity queries use it so a large numeric account id is not rounded to a
// float64.
func ProviderJSONValueExact(raw []byte) (any, error) {
	if len(bytes.TrimSpace(raw)) == 0 {
		return nil, nil
	}

	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	var value any
	if err := decoder.Decode(&value); err != nil {
		return nil, contract.Errorf(contract.ErrProviderRequest, "The provider returned invalid JSON.")
	}

	return value, nil
}

func ProviderJSONObjectExact(raw []byte, label string) (map[string]any, error) {
	value, err := ProviderJSONValueExact(raw)
	if err != nil {
		return nil, err
	}
	if value == nil {
		return map[string]any{}, nil
	}
	object, ok := value.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "%s returned a non-object JSON response.", label)
	}

	return object, nil
}

func ProviderJSONObject(raw []byte, label string) (map[string]any, error) {
	value, err := ProviderJSONValue(raw)
	if err != nil {
		return nil, err
	}
	if value == nil {
		return map[string]any{}, nil
	}
	object, ok := value.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "%s returned a non-object JSON response.", label)
	}

	return object, nil
}
