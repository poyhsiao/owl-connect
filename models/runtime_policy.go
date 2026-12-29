package models

import (
	"time"

	"go.laravel.com/db"
	"go.laravel.com/model"
)

// RuntimePolicy is the per-workspace allow/block policy (was a singleton upstream; now per Workspace, ADR-0003).
type RuntimePolicy struct {
	model.Model

	ID                 int64             `json:"id"`
	WorkspaceID        int64             `json:"workspace_id"`
	AllowedActions     db.JSON[[]string] `json:"allowed_actions,omitempty"`
	BlockedActions     db.JSON[[]string] `json:"blocked_actions,omitempty"`
	AllowedProxies     db.JSON[[]string] `json:"allowed_proxies,omitempty"`
	BlockedProxies     db.JSON[[]string] `json:"blocked_proxies,omitempty"`
	AllowedTriggers    db.JSON[[]string] `json:"allowed_triggers,omitempty"`
	BlockedTriggers    db.JSON[[]string] `json:"blocked_triggers,omitempty"`
	AllowedConnections db.JSON[[]string] `json:"allowed_connections,omitempty"`
	BlockedConnections db.JSON[[]string] `json:"blocked_connections,omitempty"`
	CreatedAt          time.Time         `json:"created_at"`
	UpdatedAt          time.Time         `json:"updated_at"`
}

// RuntimePolicyForWorkspace scopes policies to a workspace.
func RuntimePolicyForWorkspace(workspaceID int64) func(q *model.Builder[RuntimePolicy]) *model.Builder[RuntimePolicy] {
	return func(q *model.Builder[RuntimePolicy]) *model.Builder[RuntimePolicy] {
		return q.WhereEq("workspace_id", workspaceID)
	}
}
