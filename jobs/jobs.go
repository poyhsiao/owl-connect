package jobs

var All = []any{
	ExpireConnectionRequests{},
	MaintainTriggerSubscriptions{},
	PollTriggers{},
	PollSaasRequests{},
	SaasCleanup{},
	PruneRuns{},
	PruneTransitFiles{},
	RevalidateConnections{},
}
