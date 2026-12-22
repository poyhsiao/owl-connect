package contract

import (
	"net/url"
	"strings"
)

// NormalizeProxyEndpoint accepts only a relative path: no absolute URL, no
// backslashes, and no path traversal segments.
func NormalizeProxyEndpoint(endpoint string) (string, error) {
	if !strings.HasPrefix(endpoint, "/") || strings.HasPrefix(endpoint, "//") {
		return "", Errorf(ErrInvalidInput, "endpoint must be a relative path starting with /.")
	}
	if strings.Contains(endpoint, "\\") {
		return "", Errorf(ErrInvalidInput, "endpoint must not contain backslashes.")
	}
	path := endpoint
	if i := strings.IndexAny(path, "?#"); i >= 0 {
		path = path[:i]
	}
	for _, segment := range strings.Split(path, "/") {
		decoded, err := url.PathUnescape(segment)
		if err != nil || decoded == ".." {
			return "", Errorf(ErrInvalidInput, "endpoint must not contain path traversal segments.")
		}
	}

	return endpoint, nil
}

// DefaultProxyMaxResponseBytes is the shared proxy response cap (20 MiB).
const DefaultProxyMaxResponseBytes int64 = 20 << 20

var (
	ErrProxyNotSupported     = &RuntimeError{Code: "proxy_not_supported", Status: 502}
	ErrProxyResponseTooLarge = &RuntimeError{Code: "proxy_response_too_large", Status: 502}
	ErrProxyTargetBlocked    = &RuntimeError{Code: "proxy_target_blocked", Status: 403}
	ErrProviderRequest       = &RuntimeError{Code: "provider_error", Status: 502}
)
