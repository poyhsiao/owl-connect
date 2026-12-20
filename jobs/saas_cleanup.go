package jobs

import (
	"context"

	"app/services"
)

// SaasCleanup releases remote SaaS resources whose local owner is gone. The
// scheduler runs it every minute; pending rows back off, manual rows wait for
// a human.
type SaasCleanup struct{}

func (SaasCleanup) Handle(ctx context.Context) error {
	return services.NewSaasService().RunCleanup(ctx)
}
