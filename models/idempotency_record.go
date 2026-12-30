package models

import (
	"time"

	"go.laravel.com/model"
)

type IdempotencyRecord struct {
	model.Model

	ID                int64     `json:"id"`
	WorkspaceID       int64     `json:"workspace_id"`
	Scope             string    `json:"scope"`
	Key               string    `json:"key"`
	RequestHash       *string   `json:"request_hash,omitempty"`
	ResponseBody      *string   `json:"response_body,omitempty"`
	ResponseStatus    *int      `json:"response_status,omitempty"`
	RemoteExecutionID *string   `json:"remote_execution_id,omitempty"`
	ExpiresAt         time.Time `json:"expires_at"`
	CreatedAt         time.Time `json:"created_at"`
	UpdatedAt         time.Time `json:"updated_at"`
}

// IdempotencyRecordForWorkspace scopes records to a workspace.
func IdempotencyRecordForWorkspace(workspaceID int64) func(q *model.Builder[IdempotencyRecord]) *model.Builder[IdempotencyRecord] {
	return func(q *model.Builder[IdempotencyRecord]) *model.Builder[IdempotencyRecord] {
		return q.WhereEq("workspace_id", workspaceID)
	}
}
