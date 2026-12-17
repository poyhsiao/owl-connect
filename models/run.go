package models

import (
	"time"

	"go.laravel.com/model"
)

type RunCaller string

const (
	CallerHTTP RunCaller = "http"
	CallerMCP  RunCaller = "mcp"
	CallerWeb  RunCaller = "web"
)

type RunStatus string

const (
	RunSuccess RunStatus = "success"
	RunFailed  RunStatus = "failed"
)

type RunKind string

const (
	RunKindAction  RunKind = "action"
	RunKindProxy   RunKind = "proxy"
	RunKindTrigger RunKind = "trigger"
)

type Run struct {
	ID             int64      `json:"id"`
	WorkspaceID    int64      `json:"workspace_id"`
	Provider       string     `json:"provider"`
	Action         string     `json:"action"`
	Kind           RunKind    `json:"kind" db:"kind,default"`
	Caller         RunCaller  `json:"caller"`
	Status         RunStatus  `json:"status"`
	InputSummary   *string    `json:"input_summary,omitempty"`
	OutputSummary  *string    `json:"output_summary,omitempty"`
	ErrorMessage   *string    `json:"error_message,omitempty"`
	DurationMs     *int       `json:"duration_ms,omitempty"`
	RuntimeTokenID *int64     `json:"runtime_token_id,omitempty"`
	ConnectionID   *int64     `json:"connection_id,omitempty"`
	CreatedAt      time.Time  `json:"created_at"`
	UpdatedAt      time.Time  `json:"updated_at"`
}

// ForWorkspace scopes runs to a workspace.
func RunForWorkspace(workspaceID int64) func(q *model.Builder[Run]) *model.Builder[Run] {
	return func(q *model.Builder[Run]) *model.Builder[Run] {
		return q.WhereEq("workspace_id", workspaceID)
	}
}
