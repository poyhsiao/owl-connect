package jobs

var All = []any{
	ExpireConnectionRequests{},
	PollTriggers{},
	PruneRuns{},
	PruneTransitFiles{},
}
