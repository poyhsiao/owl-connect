package contract

import (
	"context"
	"time"

	"app/models"
)

// Trigger runtime error codes shared by the service and provider executors.
var (
	ErrTriggerNotFound              = &RuntimeError{Code: "trigger_not_found", Status: 404}
	ErrTriggerAbandoned             = &RuntimeError{Code: "trigger_abandoned", Status: 409}
	ErrTriggerConnectionError       = &RuntimeError{Code: "trigger_connection_error", Status: 409}
	ErrTriggerSubscriptionUncertain = &RuntimeError{Code: "trigger_subscription_uncertain", Status: 409}
	ErrTriggerQuotaExceeded         = &RuntimeError{Code: "trigger_quota_exceeded", Status: 409}
)

// TriggerSourceConfiguration is the persisted configuration of a shared
// event source: the provider account identity, subscribed event types, public
// config, secrets and opaque state.
type TriggerSourceConfiguration struct {
	Identity   string         `json:"identity"`
	EventTypes []string       `json:"eventTypes"`
	Config     map[string]any `json:"config"`
	// Secrets is accepted on input and never returned in API responses.
	Secrets map[string]any `json:"secrets,omitempty"`
	State   map[string]any `json:"state"`
}

// TriggerEventOrdering identifies a per-stream version so reprocessed events
// can be ordered and deduplicated.
type TriggerEventOrdering struct {
	Key     string `json:"key"`
	Version int64  `json:"version"`
}

// TriggerSourceEvent is one normalized event produced by a shared source.
type TriggerSourceEvent struct {
	ID       string                `json:"id"`
	Type     string                `json:"type"`
	Payload  map[string]any        `json:"payload"`
	Ordering *TriggerEventOrdering `json:"ordering,omitempty"`
}

// TriggerSourceResponse is the raw HTTP response a source asks the caller to
// return (for URL verification challenges, ignored deliveries, and so on).
type TriggerSourceResponse struct {
	Status  int               `json:"status"`
	Body    string            `json:"body"`
	Headers map[string]string `json:"headers,omitempty"`
}

// TriggerSourceReceiveResult is the outcome of a source receive: either an
// event, an HTTP response, or both state updates.
type TriggerSourceReceiveResult struct {
	Event    *TriggerSourceEvent    `json:"event,omitempty"`
	Response *TriggerSourceResponse `json:"response,omitempty"`
	State    map[string]any         `json:"state,omitempty"`
}

// TriggerResourceCall describes one remote resource subscription call.
type TriggerResourceCall struct {
	Method   string            `json:"method"`
	Endpoint string            `json:"endpoint"`
	Query    map[string]string `json:"query,omitempty"`
	Body     any               `json:"body,omitempty"`
}

// TriggerResourceSubscription is one managed remote resource subscription.
type TriggerResourceSubscription struct {
	Key         string               `json:"key"`
	Config      map[string]any       `json:"config,omitempty"`
	Subscribe   TriggerResourceCall  `json:"subscribe"`
	Unsubscribe TriggerResourceCall  `json:"unsubscribe"`
	Inspect     *TriggerResourceCall `json:"inspect,omitempty"`
}

// TriggerSourceIdentityFunc lets a source verify a provider account identity
// through the provider transport (for example a meeting access check).
type TriggerSourceIdentityFunc func(ctx context.Context, config map[string]any) (map[string]any, error)

// TriggerSourceReceiveFunc verifies a provider callback that also needs the
// provider transport (for example Jira OAuth bearer verification).
type TriggerSourceReceiveFunc func(ctx context.Context, config map[string]any, headers map[string]string, rawBody string) (map[string]any, error)

// TriggerSourceHooks carries provider-transport callbacks available to a
// source during identity verification and receive.
type TriggerSourceHooks struct {
	Identity TriggerSourceIdentityFunc
	Receive  TriggerSourceReceiveFunc
}

// TriggerSourceIdentityVerifier is optionally implemented by a source whose
// configuration must be verified against the provider account.
type TriggerSourceIdentityVerifier interface {
	VerifyIdentity(ctx context.Context, source TriggerSourceConfiguration, read TriggerSourceIdentityFunc) (TriggerSourceConfiguration, error)
}

// TriggerSourceResourceProvider is optionally implemented by a source that
// manages remote resource subscriptions for its consumers.
type TriggerSourceResourceProvider interface {
	Resources(source TriggerSourceConfiguration, config map[string]any, endpointURL string) ([]TriggerResourceSubscription, error)
}

// TriggerSource is the Go-native shared event source protocol implemented by
// every source; optional capabilities live on separate small interfaces.
type TriggerSource interface {
	Kind() string
	MaximumBodyBytes() int
	Managed() bool
	Initialize(input map[string]any, accountID string) (TriggerSourceConfiguration, error)
	Update(source TriggerSourceConfiguration, input map[string]any) (TriggerSourceConfiguration, error)
	View(source TriggerSourceConfiguration, now time.Time) map[string]any
	Ready(source TriggerSourceConfiguration, now time.Time) bool
	Receive(ctx context.Context, source TriggerSourceConfiguration, body []byte, headers map[string]string, now time.Time, hooks TriggerSourceHooks) (TriggerSourceReceiveResult, error)
	Matches(config map[string]any, event TriggerSourceEvent) bool
}

// TriggerResourceExecutor is optionally implemented by a trigger executor
// whose remote resource subscriptions can be shared across consumers.
type TriggerResourceExecutor interface {
	ResourceSubscriptions(config map[string]any) ([]TriggerResourceSubscription, error)
	ExecuteResourceCall(ctx context.Context, req TriggerExecuteRequest, call TriggerResourceCall) (map[string]any, error)
}

// TriggerOperationSupport reports whether an executor implements an operation.
type TriggerOperationSupport interface {
	SupportsTriggerOperation(op models.TriggerOperation) bool
}

// TriggerResourceReconciler marks a trigger executor whose resource
// subscriptions are reconciled through the managed webhook path.
type TriggerResourceReconciler interface {
	ReconcilesResources() bool
}

// TriggerSourceRejection is returned by a source receive when the request
// signature, timestamp, or envelope is invalid. The service maps it to a 401
// response without revealing details.
type TriggerSourceRejection struct {
	Reason string
}

func (e *TriggerSourceRejection) Error() string {
	if e.Reason == "" {
		return "invalid trigger source request"
	}

	return e.Reason
}

// TriggerSourceReject builds a rejection error for signature or envelope
// validation failures.
func TriggerSourceReject(reason string) error {
	return &TriggerSourceRejection{Reason: reason}
}
