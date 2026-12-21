package services

import (
	"context"
	"errors"

	"go.laravel.com/model"

	"app/models"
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
		var re *RuntimeError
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

// RunRecorder persists execution outcomes as Runs: it shapes the audit row,
// applies Run retention, and pins the Connection revision that was used.
type RunRecorder struct {
	Retention RunRetention
}

// NewRunRecorder builds a recorder that prunes Runs with the given retention.
func NewRunRecorder(retention RunRetention) *RunRecorder {
	return &RunRecorder{Retention: retention}
}

// Record writes one outcome as a Run. A failure to prune or pin the
// Connection revision is reported after the Run itself is persisted.
func (r *RunRecorder) Record(ctx context.Context, outcome RunOutcome) error {
	run := outcome.run()
	if err := model.Create(ctx, &run); err != nil {
		return err
	}
	_, _ = PruneRunsIfDue(ctx, r.Retention)
	if connection := outcome.Connection; connection != nil {
		return NewConnectionService().ReferenceRunRevision(ctx, run.ID, connection.ID, connection.Revision)
	}

	return nil
}
