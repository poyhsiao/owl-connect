package jobs

import (
	"context"
	"time"

	"app/services"
)

// MaintainTriggerSubscriptions reconciles due trigger subscriptions and retries
// pending remote cleanup. The scheduler calls it every minute.
type MaintainTriggerSubscriptions struct {
	SubscriptionID int64 `json:"subscription_id"`
}

func (j MaintainTriggerSubscriptions) Handle(ctx context.Context) error {
	return services.From(ctx).Triggers.MaintainSubscriptions(ctx, time.Now(), 10, j.SubscriptionID)
}
