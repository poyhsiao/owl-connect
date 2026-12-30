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
	"time"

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
	policy := contract.EnvNetworkPolicy()
	policy.AllowPrivateNetwork = false

	return checkProviderTargetWithPolicy(host, policy)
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
	return contract.ClassifyIP(ip) != contract.IPPublic
}

// CheckProviderTarget enforces the shared egress policy on host. An optional
// resolver overrides DNS lookup for tests.
func CheckProviderTarget(host string, allowPrivateNetwork bool, resolve ...func(string) ([]net.IP, error)) error {
	policy := contract.EnvNetworkPolicy()
	policy.AllowPrivateNetwork = allowPrivateNetwork

	return checkProviderTargetWithPolicy(host, policy, resolve...)
}

func checkProviderTargetWithPolicy(host string, policy contract.NetworkPolicy, resolve ...func(string) ([]net.IP, error)) error {
	var resolver func(string) ([]net.IP, error)
	if len(resolve) > 0 {
		resolver = resolve[0]
	}
	if _, err := contract.ResolveEgressHost(host, policy, resolver); err != nil {
		if errors.Is(err, contract.ErrEgressBlocked) {
			return ErrProxyTargetBlocked
		}
		return err
	}

	return nil
}

// crossOriginSafeHeaders are the only headers kept when a redirect crosses
// origins. Every provider credential header is dropped because a redirect
// target is a different party from the one the credential was issued for.
var crossOriginSafeHeaders = map[string]bool{
	"accept": true, "accept-charset": true, "accept-encoding": true, "accept-language": true,
	"cache-control": true, "content-disposition": true, "content-encoding": true,
	"content-language": true, "content-length": true, "content-md5": true,
	"content-range": true, "content-type": true, "dnt": true, "idempotency-key": true,
	"if-match": true, "if-modified-since": true, "if-none-match": true,
	"if-unmodified-since": true, "range": true, "user-agent": true,
	"x-correlation-id": true, "x-request-id": true, "x-trace": true,
}

// providerPolicyTransport marks a client already carrying provider egress
// policy and optionally pins the dialed address for the default transport.
// Custom transports are caller-supplied (tests and provider auth wrappers);
// they keep their own dial path while still inheriting the redirect policy.
type providerPolicyTransport struct {
	base    http.RoundTripper
	guarded *http.Transport
}

func (t *providerPolicyTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	if t.guarded != nil {
		return t.guarded.RoundTrip(req)
	}

	return t.base.RoundTrip(req)
}

func newGuardedProviderTransport(policy contract.NetworkPolicy, resolve func(string) ([]net.IP, error)) *http.Transport {
	transport := http.DefaultTransport.(*http.Transport).Clone()
	// Environment proxies would bypass the validated target address.
	transport.Proxy = nil
	dialer := &net.Dialer{Timeout: 10 * time.Second, KeepAlive: 30 * time.Second}
	transport.DialContext = func(ctx context.Context, network, address string) (net.Conn, error) {
		host, port, err := net.SplitHostPort(address)
		if err != nil {
			return nil, err
		}
		ips, err := contract.ResolveEgressHost(host, policy, resolve)
		if err != nil {
			return nil, err
		}
		var lastErr error
		for _, ip := range ips {
			conn, dialErr := dialer.DialContext(ctx, network, net.JoinHostPort(ip.String(), port))
			if dialErr == nil {
				return conn, nil
			}
			lastErr = dialErr
		}
		if lastErr == nil {
			lastErr = contract.ErrEgressBlocked
		}

		return nil, lastErr
	}

	return transport
}

// ProviderPolicyClient copies client with the shared egress policy: every
// redirect destination is revalidated, cross-origin headers are reduced to
// crossOriginSafeHeaders, and the default transport resolves and pins target
// addresses so DNS rebinding cannot swap a public name for a private address.
func ProviderPolicyClient(client *http.Client, allowPrivateNetwork bool, resolve ...func(string) ([]net.IP, error)) *http.Client {
	policy := contract.EnvNetworkPolicy()
	policy.AllowPrivateNetwork = allowPrivateNetwork

	return providerPolicyClient(client, policy, true, resolve...)
}

// ProviderHTTPClient returns the policy-wrapped client for direct provider
// requests. When the runtime bound a network policy to ctx, the guard is
// applied to the first hop and every redirect; otherwise only the redirect and
// header policy applies.
func ProviderHTTPClient(ctx context.Context, client *http.Client) *http.Client {
	if client == nil {
		client = http.DefaultClient
	}
	if _, ok := client.Transport.(*providerPolicyTransport); ok {
		return client
	}
	if policy, ok := contract.NetworkPolicyFromContext(ctx); ok {
		return providerPolicyClient(client, policy, true)
	}

	return providerPolicyClient(client, contract.NetworkPolicy{}, false)
}

// ProviderPolicyClientForContext applies the context-bound runtime policy when
// present and otherwise keeps the provider's explicit opt-in and resolver.
func ProviderPolicyClientForContext(ctx context.Context, client *http.Client, allowPrivateNetwork bool, resolve ...func(string) ([]net.IP, error)) *http.Client {
	if policy, ok := contract.NetworkPolicyFromContext(ctx); ok {
		return providerPolicyClient(client, policy, true, resolve...)
	}

	return ProviderPolicyClient(client, allowPrivateNetwork, resolve...)
}

func providerPolicyClient(client *http.Client, policy contract.NetworkPolicy, guardTransport bool, resolve ...func(string) ([]net.IP, error)) *http.Client {
	if client == nil {
		client = http.DefaultClient
	}
	out := *client
	base := out.Transport
	if existing, ok := out.Transport.(*providerPolicyTransport); ok {
		base = existing.base
	}
	var resolver func(string) ([]net.IP, error)
	if len(resolve) > 0 {
		resolver = resolve[0]
	}

	previous := out.CheckRedirect
	out.CheckRedirect = func(req *http.Request, via []*http.Request) error {
		if len(via) >= 10 {
			return errors.New("stopped after 10 redirects")
		}
		if previous != nil {
			if err := previous(req, via); err != nil {
				return err
			}
		}
		if len(via) > 0 {
			prev := via[len(via)-1].URL
			if prev.Scheme == "https" && req.URL.Scheme == "http" {
				return errors.New("provider redirect downgraded HTTPS to HTTP")
			}
			// Go rebuilds each redirect request from the initial headers, so a
			// later same-origin hop after a cross-origin one would restore the
			// credentials unless the whole chain is screened.
			crossOrigin := !sameOrigin(via[0].URL, req.URL)
			for _, prior := range via[1:] {
				if !sameOrigin(via[0].URL, prior.URL) {
					crossOrigin = true
					break
				}
			}
			if crossOrigin {
				for name := range req.Header {
					if !crossOriginSafeHeaders[strings.ToLower(name)] {
						req.Header.Del(name)
					}
				}
			}
		}
		if req.URL.Scheme != "https" && !(policy.AllowPrivateNetwork && req.URL.Scheme == "http") {
			return errors.New("provider redirect must use HTTPS")
		}

		return checkProviderTargetWithPolicy(req.URL.Hostname(), policy, resolver)
	}

	switch {
	case base == nil || base == http.DefaultTransport:
		if guardTransport {
			out.Transport = &providerPolicyTransport{
				base:    http.DefaultTransport,
				guarded: newGuardedProviderTransport(policy, resolver),
			}
		}
	case base != nil:
		out.Transport = &providerPolicyTransport{base: base}
	}

	return &out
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
