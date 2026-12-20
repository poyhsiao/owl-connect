package models

import (
	"time"

	"go.laravel.com/model"
)

type Workspace struct {
	model.Model

	ID        int64             `json:"id"`
	Name      string            `json:"name"`
	Slug      string            `json:"slug"`
	Timezone  string            `json:"timezone" db:"timezone,default"`
	Settings  *string           `json:"settings,omitempty"`
	Members   []WorkspaceMember `json:"members,omitempty" model:"has_many"`
	Roles     []Role            `json:"roles,omitempty" model:"has_many"`
	CreatedAt time.Time         `json:"created_at"`
	UpdatedAt time.Time         `json:"updated_at"`
}

// InWorkspace scopes a query to a single workspace (ADR-0006 isolation boundary).
func InWorkspace(workspaceID int64) func(q *model.Builder[Workspace]) *model.Builder[Workspace] {
	return func(q *model.Builder[Workspace]) *model.Builder[Workspace] {
		return q.WhereEq("id", workspaceID)
	}
}
