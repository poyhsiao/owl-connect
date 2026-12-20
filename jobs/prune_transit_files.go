package jobs

import (
	"context"

	"go.laravel.com/date"

	"app/services"
)

// PruneTransitFiles deletes transit files past their retention period (issue #21).
type PruneTransitFiles struct{}

func (PruneTransitFiles) Handle(ctx context.Context) error {
	_, err := services.From(ctx).Files.CleanupExpiredTransit(ctx, date.Now(ctx))

	return err
}
