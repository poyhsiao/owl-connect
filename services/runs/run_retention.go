package runs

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
	r := RunRetention{Days: models.DefaultRunRetentionDays}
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
		n, err := db.Table("runs").WhereLt("created_at", cutoff).Delete(ctx)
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

// RetentionPruner applies RunRetention at most once per prune interval. Its
// throttle state belongs to the instance, not the package, so constructing a
// new pruner never inherits another's last run.
type RetentionPruner struct {
	Retention RunRetention

	mu         sync.Mutex
	lastPruned time.Time
}

// NewRetentionPruner builds a pruner for the given retention policy.
func NewRetentionPruner(retention RunRetention) *RetentionPruner {
	return &RetentionPruner{Retention: retention}
}

// PruneIfDue runs PruneRuns when the last run is older than pruneInterval and
// reports whether it ran.
func (p *RetentionPruner) PruneIfDue(ctx context.Context) (bool, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	now := date.Now(ctx)
	if !p.lastPruned.IsZero() && now.Sub(p.lastPruned) < pruneInterval {
		return false, nil
	}
	p.lastPruned = now
	_, err := PruneRuns(ctx, p.Retention)

	return true, err
}
