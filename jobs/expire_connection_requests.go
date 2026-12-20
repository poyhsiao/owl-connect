package jobs

import (
	"context"

	"go.laravel.com/date"

	"app/services"
)

// ExpireConnectionRequests settles abandoned pending Connection Requests:
// they are marked expired and their stored credential is cleared.
type ExpireConnectionRequests struct{}

func (ExpireConnectionRequests) Handle(ctx context.Context) error {
	_, err := services.NewConnectionService().ExpireRequests(ctx, date.Now(ctx))

	return err
}
