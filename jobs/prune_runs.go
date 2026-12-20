package jobs

import (
	"context"

	"app/services"
)

// PruneRuns deletes Runs past their retention period (issue #23).
type PruneRuns struct{}

func (PruneRuns) Handle(ctx context.Context) error {
	_, err := services.PruneRuns(ctx, services.From(ctx).Runs)

	return err
}
