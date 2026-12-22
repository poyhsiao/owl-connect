package connections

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

// find reads one Connection Request by its state. State is an opaque random
// handle, so it identifies the request on its own; callers acting inside a
// Workspace check ownership with findForWorkspace instead.
func (connectionRequestTransitions) find(ctx context.Context, state string) (*models.ConnectionRequest, error) {
	request, err := model.Query[models.ConnectionRequest]().
		WhereEq("state", state).
		First(ctx)
	if err != nil {
		if db.IsNotFound(err) {
			return nil, ErrConnectionRecordNotFound
		}

		return nil, err
	}

	return &request, nil
}

// findForWorkspace reads one Connection Request by state inside a Workspace.
// A request of another Workspace is reported as not found, never as
// forbidden.
func (t connectionRequestTransitions) findForWorkspace(ctx context.Context, workspaceID int64, state string) (*models.ConnectionRequest, error) {
	request, err := t.find(ctx, state)
	if err != nil {
		return nil, err
	}
	if request.WorkspaceID != workspaceID {
		return nil, ErrConnectionRecordNotFound
	}

	return request, nil
}

// settle writes one terminal request outcome. Poll, expire, retire and
// completion all settle through here: it clears the lease, and unless the
// request produced a live Connection it queues the request's remote resources
// for cleanup in the same transaction.
func (t connectionRequestTransitions) settle(ctx context.Context, request *models.ConnectionRequest, leaseID string, status models.ConnectionRequestStatus, values db.Values, releaseRemote bool) (bool, error) {
	values["status"] = status
	values["lease_id"] = nil
	values["lease_until"] = nil
	settled := false
	err := db.Transaction(ctx, func(ctx context.Context) error {
		query := model.Query[models.ConnectionRequest]().
			WhereEq("id", request.ID).
			WhereEq("status", models.ConnectionRequestInitiated)
		if leaseID != "" {
			query = query.WhereEq("lease_id", leaseID)
		}
		rows, err := query.Update(ctx, values)
		if err != nil {
			return err
		}
		if rows != 1 {
			return nil
		}
		settled = true
		if releaseRemote {
			return t.queueRequestCleanup(ctx, request)
		}

		return nil
	})
	if err != nil || !settled {
		return false, err
	}
	request.Status = status
	request.LeaseID, request.LeaseUntil = nil, nil

	return true, nil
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
func (t connectionRequestTransitions) failHosted(ctx context.Context, request *models.ConnectionRequest, leaseID, code, message string) (bool, error) {
	settled, err := t.settle(ctx, request, leaseID, models.ConnectionRequestFailed, db.Values{
		"error_code":      code,
		"error_message":   message,
		"value":           nil,
		"candidate_value": nil,
	}, true)
	if err != nil || !settled {
		return settled, err
	}
	request.ErrorCode, request.ErrorMessage = &code, &message
	request.Value, request.CandidateValue = nil, nil

	return true, nil
}

// completeHosted settles a candidate request into the Connection it produced.
// replaced is the Connection whose remote account the completion overwrote;
// its own references, not the request's, name the account to clean up.
func (t connectionRequestTransitions) completeHosted(ctx context.Context, request *models.ConnectionRequest, leaseID string, connectionID, revision int64, replaced *models.Connection) (bool, error) {
	settled, err := t.settle(ctx, request, leaseID, models.ConnectionRequestConnected, db.Values{
		"connection_id":   connectionID,
		"revision":        revision,
		"value":           nil,
		"candidate_value": nil,
	}, false)
	if err != nil || !settled {
		return settled, err
	}
	request.ConnectionID = &connectionID
	request.Revision = &revision
	request.Value, request.CandidateValue = nil, nil
	if replaced != nil && replaced.RemoteAccountID != nil {
		return true, t.queueAccountCleanup(ctx, replaced.ManagedProjectID, replaced.ProviderConfigID, replaced.ExternalUserID, replaced.Provider, *replaced.RemoteAccountID)
	}

	return true, nil
}

// expireOne marks a single pending local request expired.
func (t connectionRequestTransitions) expireOne(ctx context.Context, request *models.ConnectionRequest) (bool, error) {
	settled, err := t.settle(ctx, request, "", models.ConnectionRequestExpired, db.Values{
		"value":           nil,
		"candidate_value": nil,
		"error_code":      "connection_request_expired",
		"error_message":   "the connection request expired before it was completed",
	}, true)
	if err != nil || !settled {
		return settled, err
	}
	request.ErrorCode = new("connection_request_expired")
	request.ErrorMessage = new("the connection request expired before it was completed")
	request.Value, request.CandidateValue = nil, nil

	return true, nil
}

// connectLocal settles a pending local request into the Connection it
// produced.
func (t connectionRequestTransitions) connectLocal(ctx context.Context, request *models.ConnectionRequest, connectionID, revision int64) (bool, error) {
	settled, err := t.settle(ctx, request, "", models.ConnectionRequestConnected, db.Values{
		"connection_id": connectionID,
		"revision":      revision,
		"value":         nil,
	}, true)
	if err != nil || !settled {
		return settled, err
	}
	request.ConnectionID = &connectionID
	request.Revision = &revision
	request.Value = nil

	return true, nil
}

// expireDue settles every pending request past its expiry and clears the
// credential and lease it was holding.
func (t connectionRequestTransitions) expireDue(ctx context.Context, now time.Time) ([]models.ConnectionRequest, error) {
	requests, err := model.Query[models.ConnectionRequest]().
		WhereEq("status", models.ConnectionRequestInitiated).
		Where("expires_at", "<=", now).
		OrderBy("id").
		Get(ctx)
	if err != nil {
		return nil, err
	}
	expired := make([]models.ConnectionRequest, 0, len(requests))
	for i := range requests {
		settled, err := t.expireOne(ctx, &requests[i])
		if err != nil {
			return nil, err
		}
		if settled {
			expired = append(expired, requests[i])
		}
	}

	return expired, nil
}

// failPendingForConnection fails the pending requests of a retired
// Connection.
func (t connectionRequestTransitions) failPendingForConnection(ctx context.Context, workspaceID int64, provider, name, code, message string) error {
	requests, err := model.Query[models.ConnectionRequest]().
		Scope(models.ConnectionRequestForWorkspace(workspaceID)).
		WhereEq("provider", provider).
		WhereEq("name", name).
		WhereEq("status", models.ConnectionRequestInitiated).
		OrderBy("id").
		Get(ctx)
	if err != nil {
		return err
	}
	for i := range requests {
		if _, err := t.failHosted(ctx, &requests[i], "", code, message); err != nil {
			return err
		}
	}

	return nil
}

// retireConnection marks a Connection retired and settles everything that
// still points at it: its remote account is queued for cleanup and its pending
// Connection Requests are failed, which queues their own remote resources.
func (t connectionRequestTransitions) retireConnection(ctx context.Context, connection *models.Connection, code, message string) error {
	if err := connectionStates.retire(ctx, connection); err != nil {
		return err
	}
	if connection.Source == models.ConnectionSourceSaas {
		if err := t.queueAccountCleanup(ctx, connection.ManagedProjectID, connection.ProviderConfigID, connection.ExternalUserID, connection.Provider, ptrValue(connection.RemoteAccountID)); err != nil {
			return err
		}
	}

	return t.failPendingForConnection(ctx, connection.WorkspaceID, connection.Provider, connection.Name, code, message)
}

// queueRequestCleanup records the remote resources of a settled request, so
// the cleanup job can release them. Only hosted requests own remote resources.
func (connectionRequestTransitions) queueRequestCleanup(ctx context.Context, request *models.ConnectionRequest) error {
	if request == nil || request.Kind == models.ConnectionRequestLocal {
		return nil
	}
	status := models.SaasCleanupManual
	if request.RemoteRequestID != nil || request.RemoteAccountID != nil {
		status = models.SaasCleanupPending
	}
	_, err := db.Exec(ctx, `insert into saas_cleanup
		(id, managed_project_id, provider_config_id, external_user_id, remote_request_id, remote_account_id, status, created_at, service, request_expires_at)
		values (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		on conflict (id) do nothing`,
		"request:"+request.State,
		ptrValue(request.ManagedProjectID),
		ptrValue(request.ProviderConfigID),
		ptrValue(request.ExternalUserID),
		request.RemoteRequestID,
		request.RemoteAccountID,
		status,
		time.Now().UnixMilli(),
		request.Provider,
		request.ExpiresAt.UTC().Format(time.RFC3339),
	)

	return err
}

// queueAccountCleanup records a remote account that no local Connection
// references any more. The cleanup job releases it; the id matches the
// reference's account:<managed project>:<remote account> key.
func (connectionRequestTransitions) queueAccountCleanup(ctx context.Context, managedProjectID, providerConfigID, externalUserID *string, service, accountID string) error {
	if managedProjectID == nil || accountID == "" {
		return nil
	}
	_, err := db.Exec(ctx, `insert into saas_cleanup
		(id, managed_project_id, provider_config_id, external_user_id, remote_account_id, created_at, service)
		values (?, ?, ?, ?, ?, ?, ?)
		on conflict (id) do nothing`,
		"account:"+*managedProjectID+":"+accountID,
		*managedProjectID,
		ptrValue(providerConfigID),
		ptrValue(externalUserID),
		accountID,
		time.Now().UnixMilli(),
		service,
	)

	return err
}

// HostedFlow is the Connections side of a hosted (SaaS OAuth) authorization.
// The saas package owns the remote protocol; HostedFlow owns every write to
// the local Connection Request and Connection rows, so request invariants
// stay in one place instead of being repeated by the caller.
type HostedFlow struct{}

// NewHostedFlow returns the Connections side of a hosted authorization.
func NewHostedFlow() HostedFlow {
	return HostedFlow{}
}

// Start inserts a new pending hosted request.
func (HostedFlow) Start(ctx context.Context, request *models.ConnectionRequest) error {
	return requestTransitions.create(ctx, request)
}

// Find reads a request by its state handle.
func (HostedFlow) Find(ctx context.Context, state string) (*models.ConnectionRequest, error) {
	return requestTransitions.find(ctx, state)
}

// FindInWorkspace reads a request by state inside a Workspace. A request of
// another Workspace is reported as not found, never as forbidden.
func (HostedFlow) FindInWorkspace(ctx context.Context, workspaceID int64, state string) (*models.ConnectionRequest, error) {
	return requestTransitions.findForWorkspace(ctx, workspaceID, state)
}

// MakeDue pulls the next poll of a request forward.
func (HostedFlow) MakeDue(ctx context.Context, requestID int64, now time.Time) error {
	return requestTransitions.makeDue(ctx, requestID, now)
}

// Claim takes the poll lease when the request is due and no other poller
// holds it.
func (HostedFlow) Claim(ctx context.Context, request *models.ConnectionRequest, workspaceID int64, leaseID string, now time.Time) (bool, error) {
	return requestTransitions.claimLease(ctx, request, workspaceID, leaseID, now)
}

// LinkCreated records the remote authorization link and moves the request
// from creating to pending.
func (HostedFlow) LinkCreated(ctx context.Context, request *models.ConnectionRequest, leaseID, remoteRequestID string, expiresAt, nextPollAt time.Time) (bool, error) {
	return requestTransitions.hostedCreated(ctx, request, leaseID, remoteRequestID, expiresAt, nextPollAt)
}

// MarkCandidate records the connected remote account and moves the request
// into the candidate phase.
func (HostedFlow) MarkCandidate(ctx context.Context, request *models.ConnectionRequest, leaseID, remoteAccountID string) (bool, error) {
	return requestTransitions.markCandidate(ctx, request, leaseID, remoteAccountID)
}

// Release hands the poll lease back and schedules the next poll.
func (HostedFlow) Release(ctx context.Context, request *models.ConnectionRequest, leaseID string, next time.Time, failed bool) (bool, error) {
	return requestTransitions.release(ctx, request, leaseID, next, failed)
}

// Fail settles a hosted request as failed and queues its remote resources
// for cleanup.
func (HostedFlow) Fail(ctx context.Context, request *models.ConnectionRequest, leaseID, code, message string) (bool, error) {
	return requestTransitions.failHosted(ctx, request, leaseID, code, message)
}

// Complete turns a candidate request into the hosted Connection it names. It
// extends the lease, writes the remote references on the Connection and
// settles the request in one transaction, so a connection is never written
// for a request whose lease was lost.
func (HostedFlow) Complete(ctx context.Context, request *models.ConnectionRequest, leaseID string, providerAccountID *string) (*models.Connection, error) {
	var connection *models.Connection
	err := db.Transaction(ctx, func(ctx context.Context) error {
		active, err := requestTransitions.extendLease(ctx, request, leaseID, time.Now().Add(45*time.Second))
		if err != nil {
			return err
		}
		if !active {
			return nil
		}

		written, replaced, err := connectionStates.hosted(ctx, request, providerAccountID)
		if err != nil {
			return err
		}
		connection = written

		completed, err := requestTransitions.completeHosted(ctx, request, leaseID, connection.ID, connection.Revision, replaced)
		if err != nil {
			return err
		}
		if !completed {
			return ErrConnectionRequestSettled
		}

		return nil
	})
	if err != nil {
		return nil, err
	}

	return connection, nil
}

func ptrValue[T any](value *T) T {
	if value == nil {
		var zero T

		return zero
	}

	return *value
}
