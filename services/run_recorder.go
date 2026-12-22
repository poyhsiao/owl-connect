package services

import (
	"context"
	"errors"
	"log/slog"

	"go.laravel.com/model"

	"app/models"
	"app/services/contract"
)

// RunOutcome is the normalized input to RunRecorder.Record: everything one
// execution contributes to its Run audit row, independent of which runtime
// path (action, proxy, trigger) produced it.
type RunOutcome struct {
	WorkspaceID    int64
	RuntimeTokenID *int64
	Caller         models.RunCaller
	Provider       string
	Kind           models.RunKind
	Action         string
	Connection     *models.Connection
	Input          any
	Output         any
	// Status is the execution's HTTP status before error mapping.
	Status     int
	Err        error
	DurationMs int
}

// HTTPStatus is the status the outcome is reported to the caller with.
func (o RunOutcome) HTTPStatus() int {
	if o.Err != nil {
		var re *contract.RuntimeError
		if errors.As(o.Err, &re) {
			if re.Status != 0 {
				return re.Status
			}

			return 200
		}

		return 502
	}
	if o.Status != 0 {
		return o.Status
	}

	return 200
}

// run shapes the audit row for the outcome. Defaults keep every execution
// path writing the same Run shape.
func (o RunOutcome) run() models.Run {
	caller := o.Caller
	if caller == "" {
		caller = models.CallerHTTP
	}
	kind := o.Kind
	if kind == "" {
		kind = models.RunKindAction
	}
	duration := o.DurationMs
	run := models.Run{
		WorkspaceID: o.WorkspaceID,
		Provider:    o.Provider,
		Service:     o.Provider,
		Action:      o.Action,
		Kind:        kind,
		Caller:      caller,
		DurationMs:  &duration,
	}
	if o.RuntimeTokenID != nil {
		tokenID := *o.RuntimeTokenID
		run.RuntimeTokenID = &tokenID
	}
	connection := o.Connection
	if connection != nil {
		connectionID := connection.ID
		run.ConnectionID = &connectionID
	}
	applyRunAudit(&run, o.Input, o.Output, o.Err)

	return run
}

// RunPruner applies Run retention. It is a collaborator of RunRecorder so
// tests can observe and fail pruning without touching a database.
type RunPruner interface {
	PruneIfDue(ctx context.Context) (bool, error)
}

// RetentionPruner adapts the configured RunRetention to RunPruner.
type RetentionPruner struct {
	Retention RunRetention
}

// PruneIfDue runs the retention policy at most once per prune interval.
func (p RetentionPruner) PruneIfDue(ctx context.Context) (bool, error) {
	return PruneRunsIfDue(ctx, p.Retention)
}

// RunWriter records execution outcomes. *RunRecorder is the production
// implementation; tests inject fakes to exercise write failures.
type RunWriter interface {
	Record(ctx context.Context, outcome RunOutcome) error
}

// RunRecorder persists execution outcomes as Runs: it shapes the audit row,
// applies Run retention, and pins the Connection revision that was used.
type RunRecorder struct {
	Retention RunPruner
}

// NewRunRecorder builds a recorder that prunes Runs with the given pruner.
func NewRunRecorder(retention RunPruner) *RunRecorder {
	return &RunRecorder{Retention: retention}
}

// Record writes one outcome as a Run, then prunes expired Runs and pins the
// Connection revision that was used.
//
// Persisting the Run and pinning its Connection revision are part of the
// audit: their failures are returned. Retention is opportunistic maintenance,
// so its failure is logged instead of being attributed to this execution.
func (r *RunRecorder) Record(ctx context.Context, outcome RunOutcome) error {
	run := outcome.run()
	if err := model.Create(ctx, &run); err != nil {
		return err
	}
	if r.Retention != nil {
		if _, err := r.Retention.PruneIfDue(ctx); err != nil {
			slog.ErrorContext(ctx, "run retention failed", "error", err)
		}
	}
	if connection := outcome.Connection; connection != nil {
		return From(ctx).Connections.ReferenceRunRevision(ctx, run.ID, connection.ID, connection.Revision)
	}

	return nil
}

// auditRecorder is the recorder shared by every execution path (action,
// proxy, trigger). Retention comes from the request's Services.
func auditRecorder(ctx context.Context) RunWriter {
	return NewRunRecorder(RetentionPruner{Retention: From(ctx).Runs})
}

// recordAudit writes one outcome and reports a failure through logger.
//
// Decision: auditing is best-effort. The execution already happened and its
// result is real, so an audit failure is logged and never replaces that
// result with an error (a client retry could repeat a non-idempotent provider
// call). It is never discarded silently either.
func recordAudit(ctx context.Context, logger *slog.Logger, rec RunWriter, outcome RunOutcome) {
	if err := rec.Record(ctx, outcome); err != nil {
		logger.ErrorContext(ctx, "run audit failed", "error", err, "kind", outcome.Kind, "action", outcome.Action, "workspace_id", outcome.WorkspaceID)
	}
}
