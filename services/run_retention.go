package services

import (
	"context"
	"sync"
	"time"

	"go.laravel.com/config"
	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/model"

	"app/models"
)

// RunRetention decides which Runs are pruned (issue #23): a run is kept while
// it is younger than Days and inside the newest Limit runs of its workspace.
// Limit 0 disables the count cap.
type RunRetention struct {
	Days  int
	Limit int
}

// RunRetentionFromEnv reads OWL_RUN_RETENTION_DAYS and OWL_RUN_RETENTION_LIMIT,
// falling back to the defaults when unset or invalid.
func RunRetentionFromEnv(env *config.Env) RunRetention {
	r := RunRetention{Days: models.RunRetentionDays}
	if env == nil {
		return r
	}
	r.Days = env.Int("OWL_RUN_RETENTION_DAYS", r.Days)
	r.Limit = env.Int("OWL_RUN_RETENTION_LIMIT", 0)

	return r
}

// PruneRuns deletes expired Runs of every workspace, then applies the count
// cap per workspace, returning how many rows were deleted.
func PruneRuns(ctx context.Context, retention RunRetention) (int64, error) {
	var deleted int64
	if retention.Days > 0 {
		cutoff := date.Now(ctx).AddDate(0, 0, -retention.Days)
		n, err := model.Query[models.Run]().WhereLt("created_at", cutoff).Delete(ctx)
		deleted += n
		if err != nil {
			return deleted, err
		}
	}
	if retention.Limit <= 0 {
		return deleted, nil
	}
	workspaces, err := db.Table("workspaces").Select("id").Pluck[int64](ctx, "id")
	if err != nil {
		return deleted, err
	}
	for _, workspaceID := range workspaces {
		ids, err := model.Query[models.Run]().
			Scope(models.RunForWorkspace(workspaceID)).
			OrderByDesc("id").Offset(retention.Limit).
			Pluck[int64](ctx, "id")
		if err != nil {
			return deleted, err
		}
		if len(ids) == 0 {
			continue
		}
		n, err := db.Table("runs").WhereIn("id", ids).Delete(ctx)
		deleted += n
		if err != nil {
			return deleted, err
		}
	}

	return deleted, nil
}

// pruneInterval throttles retention triggered by executions so a busy
// workspace does not rescan the runs table on every call.
const pruneInterval = 10 * time.Minute

var (
	pruneMu    sync.Mutex
	lastPruned time.Time
)

// PruneRunsIfDue runs PruneRuns when the last run is older than pruneInterval
// and reports whether it ran.
func PruneRunsIfDue(ctx context.Context, retention RunRetention) (bool, error) {
	pruneMu.Lock()
	defer pruneMu.Unlock()
	now := date.Now(ctx)
	if !lastPruned.IsZero() && now.Sub(lastPruned) < pruneInterval {
		return false, nil
	}
	lastPruned = now
	_, err := PruneRuns(ctx, retention)

	return true, err
}
