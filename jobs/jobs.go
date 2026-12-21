package jobs

var All = []any{
	ExpireConnectionRequests{},
	PollTriggers{},
	PollSaasRequests{},
	SaasCleanup{},
	PruneRuns{},
	PruneTransitFiles{},
	RevalidateConnections{},
}
