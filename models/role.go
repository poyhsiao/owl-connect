package models

import (
	"time"

	"go.laravel.com/model"
)

type Role struct {
	model.Model

	ID          int64             `json:"id"`
	WorkspaceID int64             `json:"workspace_id"`
	Name        string            `json:"name"`
	Description *string           `json:"description,omitempty"`
	IsTemplate  bool              `json:"is_template" db:"is_template,default"`
	Permissions []Permission      `json:"permissions,omitempty" model:"belongs_to_many,table=role_permission,parent_column=role_id,related_column=permission_id"`
	Members     []WorkspaceMember `json:"members,omitempty" model:"has_many"`
	CreatedAt   time.Time         `json:"created_at"`
	UpdatedAt   time.Time         `json:"updated_at"`
}

// ForWorkspace scopes roles to a workspace.
func ForWorkspace(workspaceID int64) func(q *model.Builder[Role]) *model.Builder[Role] {
	return func(q *model.Builder[Role]) *model.Builder[Role] {
		return q.WhereEq("workspace_id", workspaceID)
	}
}

// HasPermission reports whether the role grants the named permission key.
func (r *Role) HasPermission(key string) bool {
	if r == nil {
		return false
	}
	for _, p := range r.Permissions {
		if p.Key == key {
			return true
		}
	}
	return false
}
