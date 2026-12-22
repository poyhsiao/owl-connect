package services

import (
	"context"
	"log/slog"

	"app/services/runs"
)

// auditRecorder is the recorder shared by every execution path (action,
// proxy, trigger). Its collaborators come from the request's Services.
func auditRecorder(ctx context.Context) runs.RunWriter {
	svc := From(ctx)

	return runs.NewRunRecorder(runs.RetentionPruner{Retention: svc.Runs}, svc.Connections)
}

// recordAudit writes one outcome and reports a failure through logger.
//
// Decision: auditing is best-effort. The execution already happened and its
// result is real, so an audit failure is logged and never replaces that
// result with an error (a client retry could repeat a non-idempotent provider
// call). It is never discarded silently either.
func recordAudit(ctx context.Context, logger *slog.Logger, rec runs.RunWriter, outcome runs.RunOutcome) {
	if err := rec.Record(ctx, outcome); err != nil {
		logger.ErrorContext(ctx, "run audit failed", "error", err, "kind", outcome.Kind, "action", outcome.Action, "workspace_id", outcome.WorkspaceID)
	}
}
