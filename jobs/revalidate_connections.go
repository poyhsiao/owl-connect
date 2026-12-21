package jobs

import (
	"context"

	"app/services"
)

// RevalidateConnections re-checks stored provider credentials and flags
// Connections whose credential the provider no longer accepts.
type RevalidateConnections struct{}

func (RevalidateConnections) Handle(ctx context.Context) error {
	_, err := services.NewConnectionService().RevalidateConnections(ctx)

	return err
}
