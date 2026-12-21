package services

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"
	"go.laravel.com/db"
	"go.laravel.com/model"

	"app/models"
)

const (
	cleanupLease    = 45 * time.Second
	cleanupMaxBatch = 10
	// cleanupPause is how long a rejected project key stops cleanup. It is
	// bounded so a corrected key resumes without manual SQL.
	cleanupPause = 15 * time.Minute
)

// RunCleanup releases queued remote SaaS resources. Each row is leased, so
// concurrent runners never release the same account twice. Transient failures
// stay pending with backoff; unsafe failures become manual with a reason.
func (s *SaasService) RunCleanup(ctx context.Context) error {
	for range cleanupMaxBatch {
		project, err := s.Project(ctx)
		if errors.Is(err, ErrSaasNotConfigured) {
			return nil
		}
		if err != nil {
			return err
		}
		if project.CleanupPaused != 0 {
			if time.Now().Before(time.Unix(int64(project.CleanupPaused), 0)) {
				return nil
			}
			if err := s.resumeCleanup(ctx, project); err != nil {
				return err
			}
		}
		task, err := s.claimCleanup(ctx, project.ManagedProjectID)
		if err != nil {
			return err
		}
		if task == nil {
			return nil
		}
		paused, err := s.cleanupOne(ctx, project, task)
		if err != nil {
			return err
		}
		if paused {
			return nil
		}
	}

	return nil
}

func (s *SaasService) claimCleanup(ctx context.Context, managedProjectID string) (*models.SaasCleanup, error) {
	leaseID := uuid.NewString()
	now := time.Now().UnixMilli()
	var task models.SaasCleanup
	err := db.From(ctx).SelectOneInto(ctx, &task, `update saas_cleanup set lease_id = ?, lease_until = ?
		where id = (select id from saas_cleanup
			where status = 'pending' and next_attempt_at <= ? and managed_project_id = ?
			and (lease_until is null or lease_until <= ?)
			order by created_at, id limit 1)
		and (lease_until is null or lease_until <= ?)
		returning *`, leaseID, now+cleanupLease.Milliseconds(), now, managedProjectID, now, now)
	if err != nil {
		if db.IsNotFound(err) {
			return nil, nil
		}

		return nil, err
	}

	return &task, nil
}

// cleanupOne releases one remote resource and reports whether cleanup must
// pause (the project key was rejected).
func (s *SaasService) cleanupOne(ctx context.Context, project *models.ManagedProject, task *models.SaasCleanup) (bool, error) {
	accountID := ptrValue(task.RemoteAccountID)
	if accountID == "" {
		if task.RemoteRequestID == nil {
			return false, s.retryCleanup(ctx, task, time.Now(), "oauth_source_result_unknown", true)
		}
		remote, err := s.remote().GetRequest(ctx, project, *task.RemoteRequestID)
		if err != nil {
			return s.retryCleanupFailure(ctx, project, task, err)
		}
		if remote.ProviderConfigID != task.ProviderConfigID ||
			remote.ExternalUserID != task.ExternalUserID ||
			(task.Service != nil && remote.Service != *task.Service) ||
			remote.Alias == nil || *remote.Alias != "connect-"+requestState(task.ID) {
			return false, s.retryCleanup(ctx, task, time.Now(), "oauth_source_mismatch", true)
		}
		if remote.Status == "initiated" {
			expiresAt, err := time.Parse(time.RFC3339, remote.ExpiresAt)
			if err != nil {
				expiresAt = time.Now()
			}
			expired := time.Now().After(expiresAt.Add(24 * time.Hour))
			code := "authorization_pending"
			if expired {
				code = "oauth_source_result_unknown"
			}

			return false, s.retryCleanup(ctx, task, time.Now().Add(time.Minute), code, expired)
		}
		if remote.Status != "connected" {
			return false, s.finishCleanup(ctx, task)
		}
		if remote.ConnectedAccountID == nil {
			return false, s.retryCleanup(ctx, task, time.Now(), "oauth_source_protocol_error", true)
		}
		accountID = *remote.ConnectedAccountID
		if ok, err := s.saveCleanupAccount(ctx, task, accountID); err != nil || !ok {
			return false, err
		}
		task.RemoteAccountID = &accountID
	}

	err := s.remote().DeleteAccount(ctx, project, task.ProviderConfigID, task.ExternalUserID, accountID)
	if err != nil {
		return s.retryCleanupFailure(ctx, project, task, err)
	}

	return false, s.finishCleanup(ctx, task)
}

// retryCleanupFailure schedules a retry. A mismatch or protocol error is
// manual: retrying cannot make an unidentifiable resource safe to delete.
func (s *SaasService) retryCleanupFailure(ctx context.Context, project *models.ManagedProject, task *models.SaasCleanup, err error) (bool, error) {
	var saasErr *SaasError
	code := "saas_cleanup_failed"
	delay := time.Duration(1<<min(task.Attempts, 3)) * time.Minute
	if delay > 5*time.Minute {
		delay = 5 * time.Minute
	}
	manual := false
	paused := false
	if errors.As(err, &saasErr) {
		code = saasErr.Code
		if saasErr.RetryAfter > delay {
			delay = saasErr.RetryAfter
		}
		paused = code == "oauth_source_unauthorized"
		manual = code == "oauth_source_mismatch" || code == "oauth_source_protocol_error" ||
			(code == "oauth_source_not_found" && ptrValue(task.RemoteAccountID) == "")
	}

	if paused {
		if err := s.pauseCleanup(ctx, project, task); err != nil {
			return true, err
		}
	}

	return paused, s.retryCleanup(ctx, task, time.Now().Add(delay), code, manual)
}

func (s *SaasService) retryCleanup(ctx context.Context, task *models.SaasCleanup, next time.Time, code string, manual bool) error {
	status := models.SaasCleanupPending
	if manual {
		status = models.SaasCleanupManual
	}
	_, err := model.Query[models.SaasCleanup]().
		WhereEq("id", task.ID).
		WhereEq("lease_id", ptrValue(task.LeaseID)).
		Update(ctx, db.Values{
			"lease_id":        nil,
			"lease_until":     nil,
			"attempts":        task.Attempts + 1,
			"next_attempt_at": next.UnixMilli(),
			"error_code":      code,
			"status":          status,
		})

	return err
}

func (s *SaasService) finishCleanup(ctx context.Context, task *models.SaasCleanup) error {
	_, err := model.Query[models.SaasCleanup]().
		WhereEq("id", task.ID).
		WhereEq("lease_id", ptrValue(task.LeaseID)).
		Delete(ctx)

	return err
}

func (s *SaasService) saveCleanupAccount(ctx context.Context, task *models.SaasCleanup, accountID string) (bool, error) {
	rows, err := model.Query[models.SaasCleanup]().
		WhereEq("id", task.ID).
		WhereEq("lease_id", ptrValue(task.LeaseID)).
		Update(ctx, db.Values{"remote_account_id": accountID})

	return rows == 1, err
}

// pauseCleanup stops the cleanup loop for a bounded time after the project key
// was rejected, so every task does not repeat the same unauthorized call. It
// re-reads the key first: a key already fixed must not be paused, and the task
// must still be leased by this runner.
func (s *SaasService) pauseCleanup(ctx context.Context, project *models.ManagedProject, task *models.SaasCleanup) error {
	current, err := s.Project(ctx)
	if err != nil {
		return err
	}
	if current.ValuePlain() != project.ValuePlain() {
		return nil
	}
	_, err = db.Exec(ctx, `update managed_project set cleanup_paused = ?
		where id = ? and exists (
			select 1 from saas_cleanup where id = ? and lease_id = ? and lease_until > ?
		)`,
		time.Now().Add(cleanupPause).Unix(),
		project.ID,
		task.ID,
		ptrValue(task.LeaseID),
		time.Now().UnixMilli(),
	)

	return err
}

// resumeCleanup clears an elapsed pause so the next task runs.
func (s *SaasService) resumeCleanup(ctx context.Context, project *models.ManagedProject) error {
	_, err := model.Query[models.ManagedProject]().
		WhereEq("id", project.ID).
		Update(ctx, db.Values{"cleanup_paused": 0})

	return err
}

// requestState recovers the request state from a cleanup id of the form
// request:<state>; the remote alias was connect-<state>.
func requestState(id string) string {
	const prefix = "request:"
	if len(id) > len(prefix) && id[:len(prefix)] == prefix {
		return id[len(prefix):]
	}

	return id
}
