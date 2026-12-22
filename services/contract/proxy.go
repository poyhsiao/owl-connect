package contract

// DefaultProxyMaxResponseBytes is the shared proxy response cap (20 MiB).
const DefaultProxyMaxResponseBytes int64 = 20 << 20

var (
	ErrProxyNotSupported     = &RuntimeError{Code: "proxy_not_supported", Status: 502}
	ErrProxyResponseTooLarge = &RuntimeError{Code: "proxy_response_too_large", Status: 502}
	ErrProxyTargetBlocked    = &RuntimeError{Code: "proxy_target_blocked", Status: 403}
	ErrProviderRequest       = &RuntimeError{Code: "provider_error", Status: 502}
)
