package models

import (
	"time"

	"go.laravel.com/model"
)

type WorkspaceMember struct {
	model.Model

	ID          int64      `json:"id"`
	WorkspaceID int64      `json:"workspace_id"`
	UserID      int64      `json:"user_id"`
	RoleID      int64      `json:"role_id"`
	JoinedAt    *time.Time `json:"joined_at,omitempty"`
	Workspace   *Workspace `json:"workspace,omitempty" model:"belongs_to"`
	User        *User      `json:"user,omitempty" model:"belongs_to"`
	Role        *Role      `json:"role,omitempty" model:"belongs_to"`
	CreatedAt   time.Time  `json:"created_at"`
	UpdatedAt   time.Time  `json:"updated_at"`
}

// WorkspaceMemberForWorkspace scopes members to a workspace.
func WorkspaceMemberForWorkspace(workspaceID int64) func(q *model.Builder[WorkspaceMember]) *model.Builder[WorkspaceMember] {
	return func(q *model.Builder[WorkspaceMember]) *model.Builder[WorkspaceMember] {
		return q.WhereEq("workspace_id", workspaceID)
	}
}
