package commands

import (
	"context"
	"fmt"

	"go.laravel.com/console"

	"app/services"
	"app/services/runs"
)

// RunsPrune deletes Runs past their retention period (issue #23).
type RunsPrune struct{}

func (*RunsPrune) Name() string { return "runs:prune" }

func (*RunsPrune) Description() string {
	return "Delete Runs past their retention period"
}

func (*RunsPrune) Run(ctx context.Context, c *console.Console) error {
	deleted, err := runs.PruneRuns(ctx, services.From(ctx).Runs)
	if err != nil {
		return err
	}
	c.Success(fmt.Sprintf("Pruned %d Run(s).", deleted))

	return nil
}
