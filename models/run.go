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

// Run is one audited execution (GLOSSARY.md: Run). Service names the provider
// service that ran and Caller the entry point that asked for it.
type Run struct {
	model.Model

	ID             int64     `json:"id"`
	WorkspaceID    int64     `json:"workspace_id"`
	Provider       string    `json:"provider"`
	Service        string    `json:"service" db:"service,default"`
	Action         string    `json:"action"`
	Kind           RunKind   `json:"kind" db:"kind,default"`
	Caller         RunCaller `json:"caller" db:"caller,default"`
	Status         RunStatus `json:"status"`
	InputSummary   *string   `json:"input_summary,omitempty"`
	OutputSummary  *string   `json:"output_summary,omitempty"`
	ErrorMessage   *string   `json:"error_message,omitempty"`
	Policy         *string   `json:"policy,omitempty"`
	DurationMs     *int      `json:"duration_ms,omitempty"`
	RuntimeTokenID *int64    `json:"runtime_token_id,omitempty"`
	ConnectionID   *int64    `json:"connection_id,omitempty"`
	// RemoteExecutionID correlates a SaaS or Marketplace execution with its
	// remote counterpart; FailureKind classifies remote execution failures
	// independently of the HTTP status.
	RemoteExecutionID *string   `json:"remote_execution_id,omitempty"`
	FailureKind       *string   `json:"failure_kind,omitempty"`
	CreatedAt         time.Time `json:"created_at"`
	UpdatedAt         time.Time `json:"updated_at"`
}

// RunForWorkspace scopes runs to a workspace.
func RunForWorkspace(workspaceID int64) func(q *model.Builder[Run]) *model.Builder[Run] {
	return func(q *model.Builder[Run]) *model.Builder[Run] {
		return q.WhereEq("workspace_id", workspaceID)
	}
}

// DefaultRunRetentionDays keeps runs this long by default;
// OWL_RUN_RETENTION_DAYS overrides it and OWL_RUN_RETENTION_LIMIT caps how many
// runs stay per workspace.
const DefaultRunRetentionDays = 30
