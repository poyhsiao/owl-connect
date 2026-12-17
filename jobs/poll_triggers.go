package jobs

import (
	"context"

	"go.laravel.com/model"

	"app/models"
	"app/services"
)

// PollTriggers advances the checkpoint of every active trigger, or of one
// trigger when TriggerID is set. The scheduler calls it every minute.
type PollTriggers struct {
	TriggerID int64 `json:"trigger_id"`
}

func (j PollTriggers) Handle(ctx context.Context) error {
	svc := services.DefaultTriggerService()
	if j.TriggerID != 0 {
		return svc.Poll(ctx, j.TriggerID)
	}
	triggers, err := model.Query[models.Trigger]().
		WhereEq("status", models.TriggerActive).
		Get(ctx)
	if err != nil {
		return err
	}
	for i := range triggers {
		if err := svc.Poll(ctx, triggers[i].ID); err != nil {
			return err
		}
	}
	return nil
}
