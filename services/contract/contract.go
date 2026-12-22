// Package contract holds the Runtime vocabulary shared across service
// subpackages: wire errors, executor contracts, provider metadata and
// credential contracts. It is the leaf layer and may import only models.
package contract

import "fmt"

// RuntimeError carries a wire errorCode and HTTP status.
type RuntimeError struct {
	Code    string
	Status  int
	Message string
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
	ErrActionNotFound           = &RuntimeError{Code: "action_not_found", Status: 404}
	ErrTriggerOperationNotFound = &RuntimeError{Code: "trigger_operation_not_found", Status: 404}
	ErrServiceNotFound          = &RuntimeError{Code: "service_not_found", Status: 404}
	ErrConnectionNotFound       = &RuntimeError{Code: "connection_not_found", Status: 404}
	ErrConnectionInactive       = &RuntimeError{Code: "connection_inactive", Status: 403}
	ErrPolicyDenied             = &RuntimeError{Code: "policy_denied", Status: 403}
	ErrInvalidInput             = &RuntimeError{Code: "invalid_input", Status: 422}
	ErrCredentialInvalid        = &RuntimeError{Code: "connection_credential_invalid", Status: 422}
)
