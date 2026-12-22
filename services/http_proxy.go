package services

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"

	"go.laravel.com/httpclient"
)

// DefaultProxyMaxResponseBytes is the shared proxy response cap (20 MiB).
const DefaultProxyMaxResponseBytes int64 = 20 << 20

var (
	ErrProxyNotSupported     = &RuntimeError{Code: "proxy_not_supported", Status: 502}
	ErrProxyResponseTooLarge = &RuntimeError{Code: "proxy_response_too_large", Status: 502}
	ErrProxyTargetBlocked    = &RuntimeError{Code: "proxy_target_blocked", Status: 403}
	ErrProviderRequest       = &RuntimeError{Code: "provider_error", Status: 502}
)

// errProxyTargetBlocked is returned by the address check and the redirect
// policy; Proxy maps it to ErrProxyTargetBlocked.
var errProxyTargetBlocked = errors.New("proxy: target address is not allowed")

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
	// Resolve resolves a target hostname for the private-address check. It is
	// nil in production (net.LookupIP) and overridden by tests.
	Resolve func(host string) ([]net.IP, error)
	// Authorize derives the credential header from the apiKey. It defaults to
	// "Authorization: Bearer <apiKey>"; providers with another scheme override it.
	Authorize func(apiKey string) (name, value string)
	// Headers adds credential-derived headers after Authorize. Providers that
	// need several header values use this instead of Authorize.
	Headers func(apiKey string) map[string]string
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
	if err := e.checkProxyTarget(base.Hostname()); err != nil {
		return nil, proxyTargetError(err)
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

	client := httpclient.Headers(proxyRequestHeaders(req.Headers)).CheckRedirect(e.redirectPolicy)
	if credential.APIKey != "" {
		switch {
		case e.Authorize != nil:
			name, value := e.Authorize(credential.APIKey)
			client = client.Header(name, value)
		case e.Headers == nil:
			client = client.Header("Authorization", "Bearer "+credential.APIKey)
		}
	}
	if e.Headers != nil {
		for name, value := range e.Headers(credential.APIKey) {
			client = client.Header(name, value)
		}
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
		if errors.Is(err, errProxyTargetBlocked) {
			return nil, proxyTargetError(err)
		}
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

// checkProxyTarget resolves host and rejects loopback, private, link-local,
// unspecified and multicast addresses. It fails closed: a host that cannot be
// resolved is not requested.
// checkPublicProviderTarget resolves host and rejects loopback, private, and
// link-local targets for provider base URLs.
func checkPublicProviderTarget(host string) error {
	return (&HTTPProxyExecutor{}).checkProxyTarget(host)
}

func (e *HTTPProxyExecutor) checkProxyTarget(host string) error {
	host = strings.TrimSpace(host)
	if host == "" {
		return errProxyTargetBlocked
	}
	if ip := net.ParseIP(host); ip != nil {
		if blockedProxyIP(ip) {
			return errProxyTargetBlocked
		}
		return nil
	}
	resolve := e.Resolve
	if resolve == nil {
		resolve = net.LookupIP
	}
	ips, err := resolve(host)
	if err != nil {
		return err
	}
	if len(ips) == 0 {
		return errProxyTargetBlocked
	}
	for _, ip := range ips {
		if blockedProxyIP(ip) {
			return errProxyTargetBlocked
		}
	}

	return nil
}

// redirectPolicy re-checks every redirect target, so a public URL cannot
// bounce the request into a private address.
func (e *HTTPProxyExecutor) redirectPolicy(req *http.Request, via []*http.Request) error {
	if len(via) >= 10 {
		return errors.New("proxy: stopped after 10 redirects")
	}

	return e.checkProxyTarget(req.URL.Hostname())
}

func blockedProxyIP(ip net.IP) bool {
	return ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() ||
		ip.IsLinkLocalMulticast() || ip.IsUnspecified() || ip.IsMulticast()
}

func proxyTargetError(err error) error {
	if errors.Is(err, errProxyTargetBlocked) {
		return runtimeErr(ErrProxyTargetBlocked, "The provider address is not allowed.")
	}

	return runtimeErr(ErrProviderRequest, "Provider host could not be resolved.")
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
