package jobs

import (
	"context"

	"app/services"
	"app/services/runs"
)

// PruneRuns deletes Runs past their retention period (issue #23).
type PruneRuns struct{}

func (PruneRuns) Handle(ctx context.Context) error {
	_, err := runs.PruneRuns(ctx, services.From(ctx).Runs)

	return err
}
