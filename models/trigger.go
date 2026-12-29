package models

import (
	"time"

	"go.laravel.com/crypt"
	"go.laravel.com/db"
	"go.laravel.com/model"
)

type TriggerOperation string

const (
	TriggerOptions   TriggerOperation = "options"
	TriggerRead      TriggerOperation = "read"
	TriggerReconcile TriggerOperation = "reconcile"
	TriggerReceive   TriggerOperation = "receive"
	TriggerResource  TriggerOperation = "resource"
	TriggerSource    TriggerOperation = "source"
)

// TriggerMode distinguishes user subscriptions from shared resource sets.
type TriggerMode string

const (
	TriggerModeWebhook     TriggerMode = "webhook"
	TriggerModeResource    TriggerMode = "resource"
	TriggerModeResourceSet TriggerMode = "resource-set"
)

type TriggerStatus string

const (
	TriggerActive    TriggerStatus = "active"
	TriggerDisabled  TriggerStatus = "disabled"
	TriggerDeleting  TriggerStatus = "deleting"
	TriggerDeleted   TriggerStatus = "deleted"
	TriggerAbandoned TriggerStatus = "abandoned"
)

type Trigger struct {
	model.Model

	ID                 int64                    `json:"id"`
	WorkspaceID        int64                    `json:"workspace_id"`
	TokenID            *int64                   `json:"token_id,omitempty"`
	ConnectionID       *int64                   `json:"connection_id,omitempty"`
	Provider           string                   `json:"provider"`
	TriggerID          string                   `json:"trigger_id"`
	Operation          TriggerOperation         `json:"operation"`
	Mode               TriggerMode              `json:"mode,omitempty"`
	RequestKey         *string                  `json:"request_key,omitempty"`
	EndpointURL        *string                  `json:"endpoint_url,omitempty"`
	CallbackNonce      *string                  `json:"-"`
	CallbackSecret     *crypt.Encrypted[string] `json:"-" db:"callback_secret"`
	Config             db.JSON[map[string]any]  `json:"config,omitempty"`
	Subscription       db.JSON[map[string]any]  `json:"subscription,omitempty"`
	Checkpoint         *string                  `json:"checkpoint,omitempty"`
	ReconcileAt        *time.Time               `json:"reconcile_at,omitempty"`
	MaintenanceAt      *time.Time               `json:"maintenance_at,omitempty"`
	LeaseOwner         *string                  `json:"-"`
	LeaseUntil         *time.Time               `json:"-"`
	ProviderAccountID  *string                  `json:"provider_account_id,omitempty"`
	ConnectionRevision int64                    `json:"connection_revision,omitempty"`
	Status             TriggerStatus            `json:"status" db:"status,default"`
	CreatedAt          time.Time                `json:"created_at"`
	UpdatedAt          time.Time                `json:"updated_at"`
}

// SetCallbackSecret encrypts the per-subscription callback secret for storage.
func (t *Trigger) SetCallbackSecret(plain string) {
	enc := crypt.NewEncrypted(plain)
	t.CallbackSecret = &enc
}

// DecryptedCallbackSecret returns the decrypted callback secret, or "" when unset.
func (t *Trigger) DecryptedCallbackSecret() string {
	if t == nil || t.CallbackSecret == nil {
		return ""
	}
	return t.CallbackSecret.Value
}

// ForWorkspace scopes triggers to a workspace.
func TriggerForWorkspace(workspaceID int64) func(q *model.Builder[Trigger]) *model.Builder[Trigger] {
	return func(q *model.Builder[Trigger]) *model.Builder[Trigger] {
		return q.WhereEq("workspace_id", workspaceID)
	}
}
