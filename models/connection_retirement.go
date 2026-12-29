package models

import (
	"time"

	"go.laravel.com/model"
)

// ConnectionRetirement is the durable fence for a retired connection name
// (GLOSSARY: Connection Retirement). The row is kept after retirement so a
// stale authorization holding an older generation cannot republish a
// credential, and so the audit trail survives the connection itself.
type ConnectionRetirement struct {
	ID                int64     `json:"id"`
	WorkspaceID       int64     `json:"workspace_id"`
	ConnectionID      *int64    `json:"connection_id,omitempty"`
	Provider          string    `json:"provider"`
	Name              string    `json:"name"`
	Generation        int64     `json:"generation" db:"generation,default"`
	Reason            *string   `json:"reason,omitempty"`
	RetiredBy         *int64    `json:"retired_by,omitempty"`
	RevocationOutcome *string   `json:"revocation_outcome,omitempty"`
	CreatedAt         time.Time `json:"created_at"`
	UpdatedAt         time.Time `json:"updated_at"`
}

// ConnectionRetirementForWorkspace scopes retirements to a workspace
// (ADR-0006).
func ConnectionRetirementForWorkspace(workspaceID int64) func(q *model.Builder[ConnectionRetirement]) *model.Builder[ConnectionRetirement] {
	return func(q *model.Builder[ConnectionRetirement]) *model.Builder[ConnectionRetirement] {
		return q.WhereEq("workspace_id", workspaceID)
	}
}
