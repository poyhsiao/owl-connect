package models

import (
	"time"

	"go.laravel.com/crypt"
	"go.laravel.com/model"
)

type ConnectionRequestKind string

const (
	ConnectionRequestLocal ConnectionRequestKind = "local"
	ConnectionRequestSaas  ConnectionRequestKind = "saas"
)

type ConnectionRequestStatus string

const (
	ConnectionRequestInitiated ConnectionRequestStatus = "initiated"
	ConnectionRequestConnected ConnectionRequestStatus = "connected"
	ConnectionRequestFailed    ConnectionRequestStatus = "failed"
	ConnectionRequestExpired   ConnectionRequestStatus = "expired"
)

// ConnectionRequestSaasPhase tracks a SaaS request through the remote OAuth
// exchange. Local requests leave it nil.
type ConnectionRequestSaasPhase string

const (
	SaasPhaseCreating  ConnectionRequestSaasPhase = "creating"
	SaasPhasePending   ConnectionRequestSaasPhase = "pending"
	SaasPhaseCandidate ConnectionRequestSaasPhase = "candidate"
)

// ConnectionRequest is a pending connection authorization owned by a
// Workspace (GLOSSARY: Connection Request). Local requests carry the
// credential; SaaS requests carry only the hosted reference, lease and poll
// counters. Credential values are never serialized.
type ConnectionRequest struct {
	ID               int64                       `json:"id"`
	WorkspaceID      int64                       `json:"workspace_id"`
	Provider         string                      `json:"provider"`
	Name             string                      `json:"name"`
	Kind             ConnectionRequestKind       `json:"kind" db:"kind,default"`
	State            string                      `json:"state"`
	Status           ConnectionRequestStatus     `json:"status" db:"status,default"`
	ConnectionID     *int64                      `json:"connection_id,omitempty"`
	Revision         *int64                      `json:"revision,omitempty"`
	Value            *crypt.Encrypted[string]    `json:"-" db:"value"`
	ManagedProjectID *string                     `json:"managed_project_id,omitempty"`
	ProviderConfigID *string                     `json:"provider_config_id,omitempty"`
	ExternalUserID   *string                     `json:"external_user_id,omitempty"`
	RemoteRequestID  *string                     `json:"remote_request_id,omitempty"`
	RemoteAccountID  *string                     `json:"remote_account_id,omitempty"`
	LeaseID          *string                     `json:"lease_id,omitempty"`
	LeaseUntil       *int64                      `json:"lease_until,omitempty"`
	NextPollAt       int64                       `json:"next_poll_at" db:"next_poll_at,default"`
	SaasPhase        *ConnectionRequestSaasPhase `json:"saas_phase,omitempty"`
	CandidateValue   *crypt.Encrypted[string]    `json:"-" db:"candidate_value"`
	ReturnURI        *string                     `json:"return_uri,omitempty"`
	PollAttempts     int                         `json:"poll_attempts" db:"poll_attempts,default"`
	ErrorCode        *string                     `json:"error_code,omitempty"`
	ErrorMessage     *string                     `json:"error_message,omitempty"`
	ExpiresAt        time.Time                   `json:"expires_at"`
	CreatedAt        time.Time                   `json:"created_at"`
	UpdatedAt        time.Time                   `json:"updated_at"`
}

// IsExpired reports whether the request's authorization window has passed.
func (r *ConnectionRequest) IsExpired() bool {
	return r != nil && !r.ExpiresAt.After(time.Now())
}

// ValuePlain returns the decrypted credential, or "" when unset.
func (r *ConnectionRequest) ValuePlain() string {
	if r == nil || r.Value == nil {
		return ""
	}

	return r.Value.Value
}

// SetValue encrypts the credential for storage.
func (r *ConnectionRequest) SetValue(plain string) {
	value := crypt.NewEncrypted(plain)
	r.Value = &value
}

// CandidateValuePlain returns the decrypted remote candidate credential, or
// "" when unset.
func (r *ConnectionRequest) CandidateValuePlain() string {
	if r == nil || r.CandidateValue == nil {
		return ""
	}

	return r.CandidateValue.Value
}

// SetCandidateValue encrypts the candidate credential the remote SaaS returns
// while it finishes the OAuth exchange.
func (r *ConnectionRequest) SetCandidateValue(plain string) {
	value := crypt.NewEncrypted(plain)
	r.CandidateValue = &value
}

// ConnectionRequestForWorkspace scopes requests to a workspace (ADR-0006).
func ConnectionRequestForWorkspace(workspaceID int64) func(q *model.Builder[ConnectionRequest]) *model.Builder[ConnectionRequest] {
	return func(q *model.Builder[ConnectionRequest]) *model.Builder[ConnectionRequest] {
		return q.WhereEq("workspace_id", workspaceID)
	}
}
