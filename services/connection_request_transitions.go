package services

import (
	"context"
	"time"

	"go.laravel.com/db"
	"go.laravel.com/model"

	"app/models"
)

// connectionRequestTransitions is the single writer for Connection Request
// rows. The local and hosted flows change status, phase and lease only through
// these methods, so the invariants of a request transition live in one place
// instead of being repeated at every call site.
type connectionRequestTransitions struct{}

var requestTransitions connectionRequestTransitions

func (connectionRequestTransitions) create(ctx context.Context, request *models.ConnectionRequest) error {
	return model.Create(ctx, request)
}

// hostedCreated moves a hosted request from creating to pending once the
// remote authorization link exists. It returns the creation lease.
func (connectionRequestTransitions) hostedCreated(ctx context.Context, request *models.ConnectionRequest, leaseID, remoteRequestID string, expiresAt, nextPollAt time.Time) (bool, error) {
	rows, err := model.Query[models.ConnectionRequest]().
		WhereEq("id", request.ID).
		WhereEq("lease_id", leaseID).
		WhereEq("status", models.ConnectionRequestInitiated).
		WhereEq("saas_phase", models.SaasPhaseCreating).
		Update(ctx, db.Values{
			"remote_request_id": remoteRequestID,
			"saas_phase":        models.SaasPhasePending,
			"expires_at":        expiresAt,
			"lease_id":          nil,
			"lease_until":       nil,
			"next_poll_at":      nextPollAt.UnixMilli(),
		})

	return rows == 1, err
}

// claimLease takes the poll lease when the request is still due and no other
// poller holds it.
func (connectionRequestTransitions) claimLease(ctx context.Context, request *models.ConnectionRequest, workspaceID int64, leaseID string, now time.Time) (bool, error) {
	rows, err := model.Query[models.ConnectionRequest]().
		WhereEq("id", request.ID).
		Scope(models.ConnectionRequestForWorkspace(workspaceID)).
		WhereEq("kind", models.ConnectionRequestSaas).
		WhereEq("status", models.ConnectionRequestInitiated).
		Where("expires_at", ">", now).
		Where("next_poll_at", "<=", now.UnixMilli()).
		WhereRaw("(lease_until is null or lease_until <= ?)", now.UnixMilli()).
		Update(ctx, db.Values{
			"lease_id":    leaseID,
			"lease_until": now.Add(45 * time.Second).UnixMilli(),
		})

	return rows == 1, err
}

// makeDue pulls a completion callback forward so the next poll runs now.
func (connectionRequestTransitions) makeDue(ctx context.Context, requestID int64, now time.Time) error {
	_, err := model.Query[models.ConnectionRequest]().
		WhereEq("id", requestID).
		WhereEq("status", models.ConnectionRequestInitiated).
		WhereRaw("(lease_until is null or lease_until <= ?)", now.UnixMilli()).
		Update(ctx, db.Values{"next_poll_at": now.UnixMilli()})

	return err
}

// markCandidate records the connected remote account and moves the request
// into the candidate phase.
func (connectionRequestTransitions) markCandidate(ctx context.Context, request *models.ConnectionRequest, leaseID, remoteAccountID string) (bool, error) {
	rows, err := model.Query[models.ConnectionRequest]().
		WhereEq("id", request.ID).
		WhereEq("lease_id", leaseID).
		WhereEq("status", models.ConnectionRequestInitiated).
		Update(ctx, db.Values{
			"remote_account_id": remoteAccountID,
			"saas_phase":        models.SaasPhaseCandidate,
		})
	if err != nil {
		return false, err
	}
	if rows == 1 {
		request.RemoteAccountID = &remoteAccountID
		request.SaasPhase = new(models.SaasPhaseCandidate)
	}

	return rows == 1, nil
}

// release hands the poll lease back and schedules the next poll. A failed
// attempt increments the backoff counter.
func (connectionRequestTransitions) release(ctx context.Context, request *models.ConnectionRequest, leaseID string, next time.Time, failed bool) (bool, error) {
	attempts := 0
	if failed {
		attempts = request.PollAttempts + 1
	}
	rows, err := model.Query[models.ConnectionRequest]().
		WhereEq("id", request.ID).
		WhereEq("lease_id", leaseID).
		WhereEq("status", models.ConnectionRequestInitiated).
		Update(ctx, db.Values{
			"lease_id":      nil,
			"lease_until":   nil,
			"next_poll_at":  next.UnixMilli(),
			"poll_attempts": attempts,
		})
	if err != nil {
		return false, err
	}
	if rows == 1 {
		request.LeaseID, request.LeaseUntil = nil, nil
		request.NextPollAt, request.PollAttempts = next.UnixMilli(), attempts
	}

	return rows == 1, nil
}

// extendLease keeps the request leased while its completion transaction runs.
func (connectionRequestTransitions) extendLease(ctx context.Context, request *models.ConnectionRequest, leaseID string, until time.Time) (bool, error) {
	rows, err := model.Query[models.ConnectionRequest]().
		WhereEq("id", request.ID).
		WhereEq("lease_id", leaseID).
		WhereEq("status", models.ConnectionRequestInitiated).
		Update(ctx, db.Values{"lease_until": until.UnixMilli()})

	return rows == 1, err
}

// failHosted settles a hosted request as failed and queues its remote
// resources for cleanup. An empty leaseID settles any pending row.
func (connectionRequestTransitions) failHosted(ctx context.Context, request *models.ConnectionRequest, leaseID, code, message string) (bool, error) {
	if err := queueRequestCleanup(ctx, request); err != nil {
		return false, err
	}
	query := model.Query[models.ConnectionRequest]().
		WhereEq("id", request.ID).
		WhereEq("status", models.ConnectionRequestInitiated)
	if leaseID != "" {
		query = query.WhereEq("lease_id", leaseID)
	}
	rows, err := query.Update(ctx, db.Values{
		"status":          models.ConnectionRequestFailed,
		"error_code":      code,
		"error_message":   message,
		"value":           nil,
		"candidate_value": nil,
		"lease_id":        nil,
		"lease_until":     nil,
	})
	if err != nil {
		return false, err
	}
	if rows == 1 {
		request.Status = models.ConnectionRequestFailed
		request.ErrorCode, request.ErrorMessage = &code, &message
		request.Value, request.CandidateValue = nil, nil
		request.LeaseID, request.LeaseUntil = nil, nil
	}

	return rows == 1, nil
}

// completeHosted settles a candidate request into the Connection it produced.
func (connectionRequestTransitions) completeHosted(ctx context.Context, request *models.ConnectionRequest, leaseID string, connectionID, revision int64) (bool, error) {
	rows, err := model.Query[models.ConnectionRequest]().
		WhereEq("id", request.ID).
		WhereEq("lease_id", leaseID).
		WhereEq("status", models.ConnectionRequestInitiated).
		Update(ctx, db.Values{
			"status":          models.ConnectionRequestConnected,
			"connection_id":   connectionID,
			"revision":        revision,
			"value":           nil,
			"candidate_value": nil,
			"lease_id":        nil,
			"lease_until":     nil,
		})
	if err != nil {
		return false, err
	}
	if rows == 1 {
		request.Status = models.ConnectionRequestConnected
		request.ConnectionID = &connectionID
		request.Revision = &revision
		request.Value, request.CandidateValue = nil, nil
		request.LeaseID, request.LeaseUntil = nil, nil
	}

	return rows == 1, nil
}

// expireOne marks a single pending local request expired.
func (connectionRequestTransitions) expireOne(ctx context.Context, request *models.ConnectionRequest) error {
	_, err := model.Query[models.ConnectionRequest]().
		WhereEq("id", request.ID).
		WhereEq("status", models.ConnectionRequestInitiated).
		Update(ctx, db.Values{
			"status":        models.ConnectionRequestExpired,
			"value":         nil,
			"error_code":    "connection_request_expired",
			"error_message": "the connection request expired before it was completed",
		})
	if err != nil {
		return err
	}
	request.Status = models.ConnectionRequestExpired

	return nil
}

// connectLocal settles a pending local request into the Connection it
// produced.
func (connectionRequestTransitions) connectLocal(ctx context.Context, request *models.ConnectionRequest, connectionID, revision int64) (bool, error) {
	rows, err := model.Query[models.ConnectionRequest]().
		WhereEq("id", request.ID).
		WhereEq("status", models.ConnectionRequestInitiated).
		Update(ctx, db.Values{
			"status":        models.ConnectionRequestConnected,
			"connection_id": connectionID,
			"revision":      revision,
			"value":         nil,
		})
	if err != nil {
		return false, err
	}
	if rows == 1 {
		request.Status = models.ConnectionRequestConnected
		request.ConnectionID = &connectionID
		request.Revision = &revision
		request.Value = nil
	}

	return rows == 1, nil
}

// expireDue settles every pending request past its expiry and clears the
// credential and lease it was holding.
func (connectionRequestTransitions) expireDue(ctx context.Context, now time.Time) ([]models.ConnectionRequest, error) {
	return db.Select[models.ConnectionRequest](ctx, `update connection_requests
		set status = ?, value = null, candidate_value = null, lease_id = null, lease_until = null,
			error_code = ?, error_message = ?
		where status = ? and expires_at <= ?
		returning *`,
		models.ConnectionRequestExpired,
		"connection_request_expired",
		"the connection request expired before it was completed",
		models.ConnectionRequestInitiated,
		now,
	)
}

// failPendingForConnection fails the pending requests of a retired
// Connection.
func (connectionRequestTransitions) failPendingForConnection(ctx context.Context, workspaceID int64, provider, name, code, message string) error {
	_, err := model.Query[models.ConnectionRequest]().
		Scope(models.ConnectionRequestForWorkspace(workspaceID)).
		WhereEq("provider", provider).
		WhereEq("name", name).
		WhereEq("status", models.ConnectionRequestInitiated).
		Update(ctx, db.Values{
			"status":        models.ConnectionRequestFailed,
			"value":         nil,
			"error_code":    code,
			"error_message": message,
		})

	return err
}
