package models

import (
	"time"

	"go.laravel.com/db"
	"go.laravel.com/model"
)

// RuntimeToken is a workspace-owned machine credential (ADR-0005). Only the hash is stored.
type RuntimeToken struct {
	model.Model

	ID                 int64             `json:"id"`
	WorkspaceID        int64             `json:"workspace_id"`
	Name               string            `json:"name"`
	TokenHash          string            `json:"-"`
	TokenPrefix        string            `json:"token_prefix"`
	AllowedActions     db.JSON[[]string] `json:"allowed_actions,omitempty"`
	BlockedActions     db.JSON[[]string] `json:"blocked_actions,omitempty"`
	AllowedProxies     db.JSON[[]string] `json:"allowed_proxies,omitempty"`
	AllowedTriggers    db.JSON[[]string] `json:"allowed_triggers,omitempty"`
	AllowedConnections db.JSON[[]string] `json:"allowed_connections,omitempty"`
	LastUsedAt         *time.Time        `json:"last_used_at,omitempty"`
	RevokedAt          *time.Time        `json:"revoked_at,omitempty"`
	ExpiresAt          *time.Time        `json:"expires_at,omitempty"`
	CreatedAt          time.Time         `json:"created_at"`
	UpdatedAt          time.Time         `json:"updated_at"`
}

// ForWorkspace scopes tokens to a workspace.
func TokenForWorkspace(workspaceID int64) func(q *model.Builder[RuntimeToken]) *model.Builder[RuntimeToken] {
	return func(q *model.Builder[RuntimeToken]) *model.Builder[RuntimeToken] {
		return q.WhereEq("workspace_id", workspaceID)
	}
}

// IsRevoked reports whether the token has been revoked.
func (t *RuntimeToken) IsRevoked() bool { return t != nil && t.RevokedAt != nil }

// IsExpired reports whether the token has passed its expiry.
func (t *RuntimeToken) IsExpired() bool {
	return t != nil && t.ExpiresAt != nil && time.Now().After(*t.ExpiresAt)
}
