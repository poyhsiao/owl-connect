package runs

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"

	"go.laravel.com/model"

	"app/models"
	"app/services/contract"
)

// Outcome is the normalized input to Recorder.Record: everything one
// execution contributes to its Run audit row, independent of which runtime
// path (action, proxy, trigger) produced it.
type Outcome struct {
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
	Status            int
	Err               error
	DurationMs        int
	Policy            *contract.PolicyDecision
	RemoteExecutionID string
	FailureKind       string
}

// HTTPStatus is the status the outcome is reported to the caller with.
func (o Outcome) HTTPStatus() int {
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
func (o Outcome) run() models.Run {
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
	if o.RemoteExecutionID != "" {
		remoteID := o.RemoteExecutionID
		run.RemoteExecutionID = &remoteID
	}
	if o.FailureKind != "" {
		failureKind := o.FailureKind
		run.FailureKind = &failureKind
	}
	applyRunAudit(&run, o.Input, o.Output, o.Err)
	if o.Policy != nil {
		if encoded, err := json.Marshal(o.Policy); err == nil {
			text := string(encoded)
			run.Policy = &text
		}
	}

	return run
}

// Pruner applies Run retention. It is a collaborator of Recorder so
// tests can observe and fail pruning without touching a database.
type Pruner interface {
	PruneIfDue(ctx context.Context) (bool, error)
}

// Writer records execution outcomes. *Recorder is the production
// implementation; tests inject fakes to exercise write failures.
type Writer interface {
	Record(ctx context.Context, outcome Outcome) error
}

// RecordAudit writes one outcome and reports a failure through logger.
// Auditing is best-effort: the execution already happened, so a failed audit
// is logged and never replaces the real result with an error.
func RecordAudit(ctx context.Context, logger *slog.Logger, rec Writer, outcome Outcome) {
	if err := rec.Record(ctx, outcome); err != nil {
		logger.ErrorContext(ctx, "run audit failed", "error", err, "kind", outcome.Kind, "action", outcome.Action, "workspace_id", outcome.WorkspaceID)
	}
}

// ConnectionRevisionPinner pins the Connection revision a Run used.
// connections.Service satisfies it; the root assembles the two so
// runs never imports connections.
type ConnectionRevisionPinner interface {
	ReferenceRunRevision(ctx context.Context, runID, connectionID, revision int64) error
}

// Recorder persists execution outcomes as Runs: it shapes the audit row,
// applies Run retention, and pins the Connection revision that was used.
type Recorder struct {
	Retention   Pruner
	Connections ConnectionRevisionPinner
}

// NewRunRecorder builds a recorder that prunes Runs with the given pruner and
// pins Connection revisions through connections.
func NewRunRecorder(retention Pruner, connections ConnectionRevisionPinner) *Recorder {
	return &Recorder{Retention: retention, Connections: connections}
}

// Record writes one outcome as a Run, then prunes expired Runs and pins the
// Connection revision that was used.
//
// Persisting the Run and pinning its Connection revision are part of the
// audit: their failures are returned. Retention is opportunistic maintenance,
// so its failure is logged instead of being attributed to this execution.
func (r *Recorder) Record(ctx context.Context, outcome Outcome) error {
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
		return r.Connections.ReferenceRunRevision(ctx, run.ID, connection.ID, connection.Revision)
	}

	return nil
}
