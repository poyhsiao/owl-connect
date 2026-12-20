package jobs

import (
	"context"

	"app/services"
)

// PollSaasRequests advances hosted Connection Requests whose poll schedule is
// due. Each request is polled inside its own Workspace.
type PollSaasRequests struct{}

func (PollSaasRequests) Handle(ctx context.Context) error {
	return services.NewSaasService().PollDue(ctx)
}
