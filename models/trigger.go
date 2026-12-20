package models

import (
	"time"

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
)

type TriggerStatus string

const (
	TriggerActive   TriggerStatus = "active"
	TriggerDisabled TriggerStatus = "disabled"
)

type Trigger struct {
	model.Model

	ID           int64                   `json:"id"`
	WorkspaceID  int64                   `json:"workspace_id"`
	TokenID      *int64                  `json:"token_id,omitempty"`
	ConnectionID *int64                  `json:"connection_id,omitempty"`
	Provider     string                  `json:"provider"`
	TriggerID    string                  `json:"trigger_id"`
	Operation    TriggerOperation        `json:"operation"`
	Config       db.JSON[map[string]any] `json:"config,omitempty"`
	Checkpoint   *string                 `json:"checkpoint,omitempty"`
	Status       TriggerStatus           `json:"status" db:"status,default"`
	CreatedAt    time.Time               `json:"created_at"`
	UpdatedAt    time.Time               `json:"updated_at"`
}

// ForWorkspace scopes triggers to a workspace.
func TriggerForWorkspace(workspaceID int64) func(q *model.Builder[Trigger]) *model.Builder[Trigger] {
	return func(q *model.Builder[Trigger]) *model.Builder[Trigger] {
		return q.WhereEq("workspace_id", workspaceID)
	}
}
