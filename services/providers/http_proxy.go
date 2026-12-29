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

	endpoint, err := contract.NormalizeProxyEndpoint(req.Path)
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
		return nil, contract.Errorf(contract.ErrProviderRequest, "Provider request failed: %s", err)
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
		return nil, contract.Errorf(contract.ErrProxyResponseTooLarge, "Provider response exceeded the %d byte limit.", limit)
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

// CheckProviderTarget enforces always-blocked loopback, reserved and
// cloud-metadata targets regardless of the private-network opt-in. Private
// addresses are allowed only when allowPrivateNetwork is true. An optional
// resolver overrides DNS lookup for tests.
func CheckProviderTarget(host string, allowPrivateNetwork bool, resolve ...func(string) ([]net.IP, error)) error {
	clean := strings.ToLower(strings.TrimSuffix(strings.TrimSpace(host), "."))
	if clean == "" || clean == "localhost" || strings.HasSuffix(clean, ".localhost") ||
		clean == "metadata" || clean == "metadata.google.internal" || clean == "metadata.goog" {
		return ErrProxyTargetBlocked
	}
	var resolver func(string) ([]net.IP, error)
	if len(resolve) > 0 {
		resolver = resolve[0]
	}
	if resolver == nil {
		if ip := net.ParseIP(clean); ip != nil {
			if alwaysBlockedProviderIP(ip) || (!allowPrivateNetwork && BlockedProxyIP(ip)) {
				return ErrProxyTargetBlocked
			}
			return nil
		}
		resolver = net.LookupIP
	}
	ips, err := resolver(clean)
	if err != nil {
		return err
	}
	if len(ips) == 0 {
		return ErrProxyTargetBlocked
	}
	for _, ip := range ips {
		if alwaysBlockedProviderIP(ip) || (!allowPrivateNetwork && BlockedProxyIP(ip)) {
			return ErrProxyTargetBlocked
		}
	}

	return nil
}

func alwaysBlockedProviderIP(ip net.IP) bool {
	return ip.IsLoopback() || ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() ||
		ip.IsUnspecified() || ip.IsMulticast() || ip.String() == "fd00:ec2::254"
}

// ProviderPolicyClient copies client with a redirect policy that applies
// CheckProviderTarget to every redirect destination. Redirects must stay on
// the configured origin and must not downgrade HTTPS to HTTP, so credentials
// attached to the request cannot be forwarded to another host or sent in
// clear text.
func ProviderPolicyClient(client *http.Client, allowPrivateNetwork bool, resolve ...func(string) ([]net.IP, error)) *http.Client {
	if client == nil {
		client = http.DefaultClient
	}
	policy := *client
	previous := policy.CheckRedirect
	policy.CheckRedirect = func(req *http.Request, via []*http.Request) error {
		if len(via) >= 10 {
			return errors.New("stopped after 10 redirects")
		}
		if previous != nil {
			if err := previous(req, via); err != nil {
				return err
			}
		}
		if len(via) > 0 {
			if !sameOrigin(via[0].URL, req.URL) {
				return errors.New("provider redirect left the configured origin")
			}
			if via[len(via)-1].URL.Scheme == "https" && req.URL.Scheme == "http" {
				return errors.New("provider redirect downgraded HTTPS to HTTP")
			}
		}
		if req.URL.Scheme != "https" && !(allowPrivateNetwork && req.URL.Scheme == "http") {
			return errors.New("provider redirect must use HTTPS")
		}

		return CheckProviderTarget(req.URL.Hostname(), allowPrivateNetwork, resolve...)
	}

	return &policy
}

func sameOrigin(a, b *url.URL) bool {
	if !strings.EqualFold(a.Scheme, b.Scheme) || !strings.EqualFold(a.Hostname(), b.Hostname()) {
		return false
	}

	return originPort(a) == originPort(b)
}

func originPort(u *url.URL) string {
	if port := u.Port(); port != "" {
		return port
	}
	switch strings.ToLower(u.Scheme) {
	case "http":
		return "80"
	case "https":
		return "443"
	default:
		return ""
	}
}

func ProxyTargetError(err error) error {
	if errors.Is(err, ErrProxyTargetBlocked) {
		return contract.Errorf(contract.ErrProxyTargetBlocked, "The provider address is not allowed.")
	}

	return contract.Errorf(contract.ErrProviderRequest, "Provider host could not be resolved.")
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
