package services

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/url"
	"strings"

	"go.laravel.com/httpclient"
)

// DefaultProxyMaxResponseBytes is the shared proxy response cap (20 MiB).
const DefaultProxyMaxResponseBytes int64 = 20 << 20

var (
	ErrProxyNotSupported     = &RuntimeError{Code: "proxy_not_supported", Status: 502}
	ErrProxyResponseTooLarge = &RuntimeError{Code: "proxy_response_too_large", Status: 502}
	ErrProviderRequest       = &RuntimeError{Code: "provider_error", Status: 502}
)

// blockedProxyHeaders are hop-by-hop or credential-bearing request headers a
// caller may not set on a proxied call; the provider auth decides them.
var blockedProxyHeaders = map[string]bool{
	"authorization":       true,
	"connection":          true,
	"content-length":      true,
	"cookie":              true,
	"host":                true,
	"proxy-authorization": true,
	"transfer-encoding":   true,
}

// HTTPProxyExecutor forwards a request to a provider API with an api_key
// Connection. The credential is JSON: {"baseUrl": "...", "apiKey": "..."}.
type HTTPProxyExecutor struct {
	// MaxResponseBytes bounds how much of the upstream body is buffered. The
	// body is read through io.LimitReader, so an oversized response never
	// grows past this cap.
	MaxResponseBytes int64
}

// NewHTTPProxyExecutor returns the default bounded executor.
func NewHTTPProxyExecutor() *HTTPProxyExecutor {
	return &HTTPProxyExecutor{MaxResponseBytes: DefaultProxyMaxResponseBytes}
}

type httpProxyCredential struct {
	BaseURL string `json:"baseUrl"`
	APIKey  string `json:"apiKey"`
}

func (e *HTTPProxyExecutor) Proxy(ctx context.Context, req ProxyRequest) (*ProxyResponse, error) {
	var credential httpProxyCredential
	if err := json.Unmarshal([]byte(req.Credentials), &credential); err != nil {
		return nil, runtimeErr(ErrCredentialInvalid, "The Connection credential must be JSON with baseUrl and apiKey.")
	}
	base, err := url.Parse(strings.TrimRight(credential.BaseURL, "/"))
	if err != nil || base.Scheme == "" || base.Host == "" {
		return nil, runtimeErr(ErrCredentialInvalid, "The Connection credential needs a valid baseUrl.")
	}

	endpoint, err := normalizeProxyEndpoint(req.Path)
	if err != nil {
		return nil, err
	}
	target := base.String() + endpoint
	u, err := url.Parse(target)
	if err != nil {
		return nil, runtimeErr(ErrInvalidInput, "The proxy endpoint is invalid.")
	}
	query := u.Query()
	for name, values := range req.Query {
		for _, value := range values {
			query.Add(name, value)
		}
	}
	u.RawQuery = query.Encode()

	client := httpclient.Headers(proxyRequestHeaders(req.Headers))
	if credential.APIKey != "" {
		client = client.Header("Authorization", "Bearer "+credential.APIKey)
	}
	body := req.Body
	contentType := req.ContentType
	if len(body) == 0 && req.File != nil {
		body = req.File.Body
		contentType = req.File.MimeType
	}
	if len(body) > 0 {
		if contentType == "" {
			contentType = "application/json"
		}
		client = client.Body(body, contentType)
	}

	res, err := client.Stream(ctx, req.Method, u.String())
	if err != nil {
		return nil, runtimeErr(ErrProviderRequest, "Provider request failed: %s", err)
	}
	defer res.Body.Close()

	limit := e.MaxResponseBytes
	if limit <= 0 {
		limit = DefaultProxyMaxResponseBytes
	}
	body, err = io.ReadAll(io.LimitReader(res.Body, limit+1))
	if err != nil {
		return nil, runtimeErr(ErrProviderRequest, "Reading the provider response failed.")
	}
	if int64(len(body)) > limit {
		return nil, runtimeErr(ErrProxyResponseTooLarge, "Provider response exceeded the %d byte limit.", limit)
	}
	// The credential is ours to send, never to return: redact it even if the
	// provider echoes it back.
	if req.Credentials != "" {
		body = bytes.ReplaceAll(body, []byte(req.Credentials), []byte("[redacted]"))
	}
	if credential.APIKey != "" {
		body = bytes.ReplaceAll(body, []byte(credential.APIKey), []byte("[redacted]"))
	}

	return &ProxyResponse{
		Status:      res.StatusCode,
		ContentType: res.Header.Get("Content-Type"),
		Body:        body,
	}, nil
}

// normalizeProxyEndpoint accepts only a relative path: no absolute URL, no
// backslashes, and no path traversal segments.
func normalizeProxyEndpoint(endpoint string) (string, error) {
	if !strings.HasPrefix(endpoint, "/") || strings.HasPrefix(endpoint, "//") {
		return "", runtimeErr(ErrInvalidInput, "endpoint must be a relative path starting with /.")
	}
	if strings.Contains(endpoint, "\\") {
		return "", runtimeErr(ErrInvalidInput, "endpoint must not contain backslashes.")
	}
	path := endpoint
	if i := strings.IndexAny(path, "?#"); i >= 0 {
		path = path[:i]
	}
	for _, segment := range strings.Split(path, "/") {
		decoded, err := url.PathUnescape(segment)
		if err != nil || decoded == ".." {
			return "", runtimeErr(ErrInvalidInput, "endpoint must not contain path traversal segments.")
		}
	}

	return endpoint, nil
}

func proxyRequestHeaders(headers map[string][]string) map[string]string {
	out := make(map[string]string, len(headers))
	for name, values := range headers {
		lower := strings.ToLower(strings.TrimSpace(name))
		if lower == "" || blockedProxyHeaders[lower] {
			continue
		}
		value := strings.Join(values, ", ")
		if strings.TrimSpace(value) == "" {
			continue
		}
		out[lower] = value
	}

	return out
}
