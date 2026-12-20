package models

// SaasCleanupStatus is the state of a queued remote-resource cleanup.
type SaasCleanupStatus string

const (
	// SaasCleanupPending is retried by the cleanup job.
	SaasCleanupPending SaasCleanupStatus = "pending"
	// SaasCleanupManual needs a human: automatic cleanup gave up and kept the
	// reason in ErrorCode.
	SaasCleanupManual SaasCleanupStatus = "manual"
)

// SaasCleanup is a queued release of a remote SaaS resource (account or
// request) after its local owner is deleted. It is deployment-level queue
// data used by the cleanup job, not a Workspace-facing record.
type SaasCleanup struct {
	ID               string            `json:"id"`
	ManagedProjectID string            `json:"managed_project_id"`
	ProviderConfigID string            `json:"provider_config_id"`
	ExternalUserID   string            `json:"external_user_id"`
	RemoteRequestID  *string           `json:"remote_request_id,omitempty"`
	RemoteAccountID  *string           `json:"remote_account_id,omitempty"`
	Status           SaasCleanupStatus `json:"status" db:"status,default"`
	Attempts         int               `json:"attempts" db:"attempts,default"`
	NextAttemptAt    int64             `json:"next_attempt_at" db:"next_attempt_at,default"`
	LeaseID          *string           `json:"lease_id,omitempty"`
	LeaseUntil       *int64            `json:"lease_until,omitempty"`
	CreatedAt        int64             `json:"created_at"`
	ErrorCode        *string           `json:"error_code,omitempty"`
	Service          *string           `json:"service,omitempty"`
	RequestExpiresAt *string           `json:"request_expires_at,omitempty"`
}

func (SaasCleanup) TableName() string { return "saas_cleanup" }
