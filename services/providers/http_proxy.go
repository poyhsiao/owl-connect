package providers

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

	"app/services/contract"
)

// errProxyTargetBlocked is returned by the address check and the redirect
// policy; Proxy maps it to contract.ErrProxyTargetBlocked.
var ErrProxyTargetBlocked = errors.New("proxy: target address is not allowed")

// blockedProxyHeaders are hop-by-hop or credential-bearing request headers a
// caller may not set on a proxied call; the provider auth decides them.
var BlockedProxyHeaders = map[string]bool{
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
	return &HTTPProxyExecutor{MaxResponseBytes: contract.DefaultProxyMaxResponseBytes}
}

type HttpProxyCredential struct {
	BaseURL string `json:"baseUrl"`
	APIKey  string `json:"apiKey"`
}

func (e *HTTPProxyExecutor) Proxy(ctx context.Context, req contract.ProxyRequest) (*contract.ProxyResponse, error) {
	var credential HttpProxyCredential
	if err := json.Unmarshal([]byte(req.Credentials), &credential); err != nil {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The Connection credential must be JSON with baseUrl and apiKey.")
	}
	base, err := url.Parse(strings.TrimRight(credential.BaseURL, "/"))
	if err != nil || base.Scheme == "" || base.Host == "" {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The Connection credential needs a valid baseUrl.")
	}
	if err := e.checkProxyTarget(base.Hostname()); err != nil {
		return nil, ProxyTargetError(err)
	}

	endpoint, err := NormalizeProxyEndpoint(req.Path)
	if err != nil {
		return nil, err
	}
	target := base.String() + endpoint
	u, err := url.Parse(target)
	if err != nil {
		return nil, contract.Errorf(contract.ErrInvalidInput, "The proxy endpoint is invalid.")
	}
	query := u.Query()
	for name, values := range req.Query {
		for _, value := range values {
			query.Add(name, value)
		}
	}
	u.RawQuery = query.Encode()

	client := httpclient.Headers(ProxyRequestHeaders(req.Headers)).CheckRedirect(e.redirectPolicy)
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
		if errors.Is(err, ErrProxyTargetBlocked) {
			return nil, ProxyTargetError(err)
		}
		return nil, contract.Errorf(contract.ErrProviderRequest, "contract.Provider request failed: %s", err)
	}
	defer res.Body.Close()

	limit := e.MaxResponseBytes
	if limit <= 0 {
		limit = contract.DefaultProxyMaxResponseBytes
	}
	body, err = io.ReadAll(io.LimitReader(res.Body, limit+1))
	if err != nil {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Reading the provider response failed.")
	}
	if int64(len(body)) > limit {
		return nil, contract.Errorf(contract.ErrProxyResponseTooLarge, "contract.Provider response exceeded the %d byte limit.", limit)
	}
	// The credential is ours to send, never to return: redact it even if the
	// provider echoes it back.
	if req.Credentials != "" {
		body = bytes.ReplaceAll(body, []byte(req.Credentials), []byte("[redacted]"))
	}
	if credential.APIKey != "" {
		body = bytes.ReplaceAll(body, []byte(credential.APIKey), []byte("[redacted]"))
	}

	return &contract.ProxyResponse{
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
func CheckPublicProviderTarget(host string) error {
	return (&HTTPProxyExecutor{}).checkProxyTarget(host)
}

func (e *HTTPProxyExecutor) checkProxyTarget(host string) error {
	host = strings.TrimSpace(host)
	if host == "" {
		return ErrProxyTargetBlocked
	}
	if ip := net.ParseIP(host); ip != nil {
		if BlockedProxyIP(ip) {
			return ErrProxyTargetBlocked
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
		return ErrProxyTargetBlocked
	}
	for _, ip := range ips {
		if BlockedProxyIP(ip) {
			return ErrProxyTargetBlocked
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

func BlockedProxyIP(ip net.IP) bool {
	return ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() ||
		ip.IsLinkLocalMulticast() || ip.IsUnspecified() || ip.IsMulticast()
}

func ProxyTargetError(err error) error {
	if errors.Is(err, ErrProxyTargetBlocked) {
		return contract.Errorf(contract.ErrProxyTargetBlocked, "The provider address is not allowed.")
	}

	return contract.Errorf(contract.ErrProviderRequest, "contract.Provider host could not be resolved.")
}

// normalizeProxyEndpoint accepts only a relative path: no absolute URL, no
// backslashes, and no path traversal segments.
func NormalizeProxyEndpoint(endpoint string) (string, error) {
	if !strings.HasPrefix(endpoint, "/") || strings.HasPrefix(endpoint, "//") {
		return "", contract.Errorf(contract.ErrInvalidInput, "endpoint must be a relative path starting with /.")
	}
	if strings.Contains(endpoint, "\\") {
		return "", contract.Errorf(contract.ErrInvalidInput, "endpoint must not contain backslashes.")
	}
	path := endpoint
	if i := strings.IndexAny(path, "?#"); i >= 0 {
		path = path[:i]
	}
	for _, segment := range strings.Split(path, "/") {
		decoded, err := url.PathUnescape(segment)
		if err != nil || decoded == ".." {
			return "", contract.Errorf(contract.ErrInvalidInput, "endpoint must not contain path traversal segments.")
		}
	}

	return endpoint, nil
}

func ProxyRequestHeaders(headers map[string][]string) map[string]string {
	out := make(map[string]string, len(headers))
	for name, values := range headers {
		lower := strings.ToLower(strings.TrimSpace(name))
		if lower == "" || BlockedProxyHeaders[lower] {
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
