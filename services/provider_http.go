package services

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"net/http"
	"strings"
	"time"
)

const (
	providerUserAgent        = "owl-connect/1.0"
	providerMaxResponseBytes = 10 << 20
	providerRequestTimeout   = 30 * time.Second
)

// providerCall is one bounded HTTP request made by a Go provider executor.
type providerCall struct {
	Method  string
	URL     string
	Body    any
	Headers map[string]string
	// ResponseHeader, when set, receives the upstream response headers so a
	// provider executor can surface values such as Retry-After.
	ResponseHeader *http.Header
}

// doProviderCall performs one request with a timeout and a response size cap.
// It returns the raw body and status even for non-2xx responses so the caller
// can map the provider's error payload.
func doProviderCall(ctx context.Context, client *http.Client, call providerCall) ([]byte, int, error) {
	if client == nil {
		client = http.DefaultClient
	}
	ctx, cancel := context.WithTimeout(ctx, providerRequestTimeout)
	defer cancel()

	var body io.Reader
	if call.Body != nil {
		raw, err := json.Marshal(call.Body)
		if err != nil {
			return nil, 0, runtimeErr(ErrInvalidInput, "The request body is not JSON serializable.")
		}
		body = bytes.NewReader(raw)
	}

	request, err := http.NewRequestWithContext(ctx, call.Method, call.URL, body)
	if err != nil {
		return nil, 0, runtimeErr(ErrInvalidInput, "The provider request URL is invalid.")
	}
	request.Header.Set("accept", "application/json")
	request.Header.Set("user-agent", providerUserAgent)
	if call.Body != nil {
		request.Header.Set("content-type", "application/json")
	}
	for name, value := range call.Headers {
		request.Header.Set(name, value)
	}

	response, err := client.Do(request)
	if err != nil {
		return nil, 0, runtimeErr(ErrProviderRequest, "Provider request failed: %s.", err)
	}
	defer response.Body.Close()
	if call.ResponseHeader != nil {
		*call.ResponseHeader = response.Header.Clone()
	}

	raw, err := io.ReadAll(io.LimitReader(response.Body, providerMaxResponseBytes+1))
	if err != nil {
		return nil, response.StatusCode, runtimeErr(ErrProviderRequest, "Reading the provider response failed: %s.", err)
	}
	if int64(len(raw)) > providerMaxResponseBytes {
		return nil, response.StatusCode, runtimeErr(ErrProviderRequest, "The provider response exceeded %d bytes.", providerMaxResponseBytes)
	}

	return raw, response.StatusCode, nil
}

// providerStatusError maps an upstream HTTP status onto the /v1 error codes.
func providerStatusError(status int, message string) error {
	if strings.TrimSpace(message) == "" {
		message = fmt.Sprintf("Provider request failed with HTTP %d.", status)
	}
	if status == http.StatusTooManyRequests {
		return &RuntimeError{Code: "rate_limited", Status: http.StatusTooManyRequests, Message: message}
	}
	if status == 0 || status >= 500 {
		status = http.StatusBadGateway
	}

	return &RuntimeError{Code: "provider_error", Status: status, Message: message}
}

func providerInputString(input map[string]any, name string) (string, error) {
	value, ok := input[name].(string)
	if !ok || strings.TrimSpace(value) == "" {
		return "", runtimeErr(ErrInvalidInput, "%s must be a non-empty string.", name)
	}

	return value, nil
}

func providerOptionalString(input map[string]any, name string) string {
	value, _ := input[name].(string)

	return value
}

func providerOptionalNumber(input map[string]any, name string) (float64, bool, error) {
	switch value := input[name].(type) {
	case nil:
		return 0, false, nil
	case int:
		return float64(value), true, nil
	case float64:
		if math.IsNaN(value) || math.IsInf(value, 0) {
			return 0, false, runtimeErr(ErrInvalidInput, "%s must be a finite number.", name)
		}

		return value, true, nil
	default:
		return 0, false, runtimeErr(ErrInvalidInput, "%s must be a number.", name)
	}
}

func providerOptionalInt(input map[string]any, name string) (int, bool, error) {
	switch value := input[name].(type) {
	case nil:
		return 0, false, nil
	case int:
		return value, true, nil
	case float64:
		if value != math.Trunc(value) {
			return 0, false, runtimeErr(ErrInvalidInput, "%s must be an integer.", name)
		}

		return int(value), true, nil
	default:
		return 0, false, runtimeErr(ErrInvalidInput, "%s must be an integer.", name)
	}
}

// providerJSONValue decodes a JSON document; an empty body decodes to nil.
func providerJSONValue(raw []byte) (any, error) {
	if len(bytes.TrimSpace(raw)) == 0 {
		return nil, nil
	}

	var value any
	if err := json.Unmarshal(raw, &value); err != nil {
		return nil, runtimeErr(ErrProviderRequest, "The provider returned invalid JSON.")
	}

	return value, nil
}

func providerJSONObject(raw []byte, label string) (map[string]any, error) {
	value, err := providerJSONValue(raw)
	if err != nil {
		return nil, err
	}
	if value == nil {
		return map[string]any{}, nil
	}
	object, ok := value.(map[string]any)
	if !ok {
		return nil, runtimeErr(ErrProviderRequest, "%s returned a non-object JSON response.", label)
	}

	return object, nil
}
