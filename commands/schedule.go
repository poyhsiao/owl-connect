package commands

import (
	"context"

	"go.laravel.com/schedule"

	"app/jobs"
)

func Schedule(ctx context.Context, s *schedule.Schedule) {
	s.Command("inspire").Hourly()
	s.Job(jobs.ExpireConnectionRequests{}).WithoutOverlapping().EveryFiveMinutes()
	s.Job(jobs.PollTriggers{}).WithoutOverlapping().EveryMinute()
	s.Job(jobs.MaintainTriggerSubscriptions{}).WithoutOverlapping().EveryMinute()
	s.Job(jobs.PollSaasRequests{}).WithoutOverlapping().EveryMinute()
	s.Job(jobs.SaasCleanup{}).WithoutOverlapping().EveryMinute()
	s.Job(jobs.PruneRuns{}).WithoutOverlapping().Hourly()
	s.Job(jobs.PruneTransitFiles{}).WithoutOverlapping().Hourly()
	s.Job(jobs.RevalidateConnections{}).WithoutOverlapping().Daily()
}
