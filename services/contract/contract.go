// Package contract holds the Runtime vocabulary shared across service
// subpackages: wire errors, executor contracts, provider metadata and
// credential contracts. It is the leaf layer and may import only models.
package contract

import "fmt"

// RuntimeError carries a wire errorCode and HTTP status. Failure metadata is
// optional and travels with remote execution failures so the HTTP edge and Run
// audit can expose classification without re-deriving it.
type RuntimeError struct {
	Code              string
	Status            int
	Message           string
	FailureKind       string
	RetryAfter        string
	RemoteExecutionID string
	Details           any
}

// StatusCode lets the web layer map the error to its HTTP status.
func (e *RuntimeError) StatusCode() int { return e.Status }

func (e *RuntimeError) Error() string {
	if e.Message != "" {
		return e.Message
	}

	return e.Code
}

// Errorf builds a RuntimeError from base's code and status with a formatted
// message.
func Errorf(base *RuntimeError, format string, args ...any) *RuntimeError {
	return &RuntimeError{Code: base.Code, Status: base.Status, Message: fmt.Sprintf(format, args...)}
}

// Runtime errors surfaced to the /v1 wire as errorCode values (ADR-0006).
var (
	ErrActionNotFound            = &RuntimeError{Code: "action_not_found", Status: 404}
	ErrTriggerOperationNotFound  = &RuntimeError{Code: "trigger_operation_not_found", Status: 404}
	ErrServiceNotFound           = &RuntimeError{Code: "service_not_found", Status: 404}
	ErrConnectionNotFound        = &RuntimeError{Code: "connection_not_found", Status: 404}
	ErrConnectionInactive        = &RuntimeError{Code: "connection_inactive", Status: 403}
	ErrPolicyDenied              = &RuntimeError{Code: "policy_denied", Status: 403}
	ErrInvalidInput              = &RuntimeError{Code: "invalid_input", Status: 422}
	ErrCredentialInvalid         = &RuntimeError{Code: "connection_credential_invalid", Status: 422}
	ErrInvalidConnectionName     = &RuntimeError{Code: "invalid_connection_name", Status: 422}
	ErrOAuthClientConfigRequired = &RuntimeError{Code: "oauth_client_config_required", Status: 422}
	ErrInvalidOAuthState         = &RuntimeError{Code: "invalid_oauth_state", Status: 400}
	ErrOAuthTokenExchangeFailed  = &RuntimeError{Code: "oauth_token_exchange_failed", Status: 502}
	ErrScopeMissing              = &RuntimeError{Code: "scope_missing", Status: 422}
	ErrOAuthReauthRequired       = &RuntimeError{Code: "oauth_reauth_required", Status: 409}
	ErrOAuthTokenExpired         = &RuntimeError{Code: "oauth_token_expired", Status: 409}
	ErrOAuthTokenRefreshFailed   = &RuntimeError{Code: "oauth_token_refresh_failed", Status: 409}
	ErrConnectionRetired         = &RuntimeError{Code: "connection_retired", Status: 409}
	ErrUnsupportedAuthType       = &RuntimeError{Code: "unsupported_auth_type", Status: 400}
	ErrOAuthSourceUnavailable    = &RuntimeError{Code: "oauth_source_unavailable", Status: 503}
	ErrOAuthSourceNotConfigured  = &RuntimeError{Code: "oauth_source_not_configured", Status: 503}
)

// RemoteProxyResult is the runtime-shaped upstream reply of a remote
// (SaaS) proxy execution. The content type and body are already normalized so
// the local proxy pipeline can forward them unchanged.
type RemoteProxyResult struct {
	Status            int
	ContentType       string
	Body              []byte
	RemoteExecutionID string
}

// RemoteError builds a RuntimeError with optional failure metadata.
func RemoteError(code, message string, status int, failureKind, retryAfter, remoteExecutionID string) *RuntimeError {
	return &RuntimeError{
		Code:              code,
		Status:            status,
		Message:           message,
		FailureKind:       failureKind,
		RetryAfter:        retryAfter,
		RemoteExecutionID: remoteExecutionID,
	}
}
