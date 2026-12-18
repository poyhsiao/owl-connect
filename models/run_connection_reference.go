package models

import (
	"time"

	"go.laravel.com/model"
)

// RunConnectionReference pins a Run to the exact Connection revision it
// used (GLOSSARY: Run). Updating a Connection bumps its revision and the old
// revision stays readable here, so the audit trail still explains what ran
// after the credential was rotated.
type RunConnectionReference struct {
	ID           int64     `json:"id"`
	RunID        int64     `json:"run_id"`
	ConnectionID int64     `json:"connection_id"`
	Revision     int64     `json:"revision"`
	CreatedAt    time.Time `json:"created_at"`
}

// RunConnectionReferenceForWorkspace scopes references through their Run,
// which owns the workspace boundary (ADR-0006).
func RunConnectionReferenceForWorkspace(workspaceID int64) func(q *model.Builder[RunConnectionReference]) *model.Builder[RunConnectionReference] {
	return func(q *model.Builder[RunConnectionReference]) *model.Builder[RunConnectionReference] {
		return q.WhereIn("run_id", model.Query[Run]().WhereEq("workspace_id", workspaceID).Select("id"))
	}
}
