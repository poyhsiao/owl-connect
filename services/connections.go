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

// Connection lifecycle errors, mapped to HTTP statuses by handlers.
var (
	ErrConnectionRecordNotFound = errors.New("connection: not found")
	ErrConnectionRequestExpired = errors.New("connection: request expired")
	ErrConnectionRequestSettled = errors.New("connection: request already settled")
	ErrConnectionStaleRevision  = errors.New("connection: stale revision")
	ErrConnectionRetired        = errors.New("connection: retired")
)

// ConnectionService owns Connection identity/revision, Connection Requests
// and Connection Retirement. Every method works inside one Workspace
// (ADR-0006): the workspace id comes from the caller's access check, never
// from request input.
type ConnectionService struct{}

// NewConnectionService returns a ConnectionService.
func NewConnectionService() *ConnectionService {
	return &ConnectionService{}
}

// RequestInput starts a Connection Request for a provider/name pair.
type RequestInput struct {
	WorkspaceID      int64
	Provider         string
	Name             string
	Kind             models.ConnectionRequestKind
	Value            *string
	ManagedProjectID *string
	ProviderConfigID *string
	TTL              time.Duration
}

// StartRequest creates a pending Connection Request owned by the Workspace.
// The state is an opaque random value: it is the only handle a browser flow
// gets, so it must not be derivable from the owner or the connection name.
func (s *ConnectionService) StartRequest(ctx context.Context, in RequestInput) (*models.ConnectionRequest, error) {
	if in.Name == "" {
		in.Name = "default"
	}
	if in.Kind == "" {
		in.Kind = models.ConnectionRequestLocal
	}
	if in.TTL <= 0 {
		in.TTL = 15 * time.Minute
	}
	request := &models.ConnectionRequest{
		WorkspaceID:      in.WorkspaceID,
		Provider:         in.Provider,
		Name:             in.Name,
		Kind:             in.Kind,
		State:            uuid.NewString(),
		Status:           models.ConnectionRequestInitiated,
		ManagedProjectID: in.ManagedProjectID,
		ProviderConfigID: in.ProviderConfigID,
		ExpiresAt:        time.Now().Add(in.TTL),
	}
	if in.Value != nil {
		request.SetValue(*in.Value)
	}
	if err := model.Create(ctx, request); err != nil {
		return nil, err
	}

	return request, nil
}

// GetRequest reads a request by state inside the Workspace. A request of
// another Workspace is reported as not found, never as forbidden.
func (s *ConnectionService) GetRequest(ctx context.Context, workspaceID int64, state string) (*models.ConnectionRequest, error) {
	request, err := model.Query[models.ConnectionRequest]().
		Scope(models.ConnectionRequestForWorkspace(workspaceID)).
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

// CompleteRequest turns a pending local request into a Connection. It is
// idempotent per request: an expired request is marked expired and creates
// nothing; a settled request returns its outcome unchanged.
func (s *ConnectionService) CompleteRequest(ctx context.Context, workspaceID int64, state string) (*models.Connection, *models.ConnectionRequest, error) {
	request, err := s.GetRequest(ctx, workspaceID, state)
	if err != nil {
		return nil, nil, err
	}
	if request.Status != models.ConnectionRequestInitiated {
		return nil, request, ErrConnectionRequestSettled
	}
	if request.IsExpired() {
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
			return nil, nil, err
		}
		request.Status = models.ConnectionRequestExpired

		return nil, request, ErrConnectionRequestExpired
	}
	if request.Kind != models.ConnectionRequestLocal || request.Value == nil {
		return nil, request, ErrConnectionRequestSettled
	}
	credential := request.Value.Value

	var connection *models.Connection
	err = db.Transaction(ctx, func(ctx context.Context) error {
		existing, err := model.Query[models.Connection]().
			Scope(models.ConnectionForWorkspace(workspaceID)).
			WhereEq("provider", request.Provider).
			WhereEq("name", request.Name).
			First(ctx)
		switch {
		case err == nil:
			if existing.Status == models.ConnectionRetired {
				return ErrConnectionRetired
			}
			revision := existing.Revision + 1
			rows, err := model.Query[models.Connection]().
				WhereEq("id", existing.ID).
				WhereEq("revision", existing.Revision).
				Update(ctx, db.Values{"revision": revision, "credentials": credential})
			if err != nil {
				return err
			}
			if rows != 1 {
				return ErrConnectionStaleRevision
			}
			existing.Revision = revision
			connection = &existing
		case db.IsNotFound(err):
			created := &models.Connection{
				WorkspaceID: workspaceID,
				Provider:    request.Provider,
				Name:        request.Name,
				AuthType:    models.AuthAPIKey,
				Status:      models.ConnectionActive,
				Revision:    1,
			}
			created.SetCredentials(credential)
			if err := model.Create(ctx, created); err != nil {
				return err
			}
			connection = created
		default:
			return err
		}

		rows, err := model.Query[models.ConnectionRequest]().
			WhereEq("id", request.ID).
			WhereEq("status", models.ConnectionRequestInitiated).
			Update(ctx, db.Values{
				"status":        models.ConnectionRequestConnected,
				"connection_id": connection.ID,
				"revision":      connection.Revision,
				"value":         nil,
			})
		if err != nil {
			return err
		}
		if rows != 1 {
			return ErrConnectionRequestSettled
		}
		request.Status = models.ConnectionRequestConnected
		request.ConnectionID = &connection.ID
		request.Revision = &connection.Revision
		request.Value = nil

		return nil
	})
	if err != nil {
		return nil, nil, err
	}

	return connection, request, nil
}

// ExpireRequests marks pending requests past their expiry as expired and
// clears their credential, so an abandoned request cannot keep it forever.
// A hosted request queues its remote resources for cleanup first: once the
// request is settled, nothing else remembers them.
func (s *ConnectionService) ExpireRequests(ctx context.Context, now time.Time) (int64, error) {
	if _, err := db.Exec(ctx, `insert into saas_cleanup
		(id, managed_project_id, provider_config_id, external_user_id, remote_request_id, remote_account_id, status, created_at, service, request_expires_at)
		select 'request:' || state, managed_project_id, coalesce(provider_config_id, ''), coalesce(external_user_id, ''),
			remote_request_id, remote_account_id,
			case when remote_request_id is null and remote_account_id is null then 'manual' else 'pending' end,
			?, provider, ?
		from connection_requests
		where kind = 'saas' and status = 'initiated' and expires_at <= ?
		on conflict (id) do nothing`, now.UnixMilli(), now.UTC().Format(time.RFC3339), now); err != nil {
		return 0, err
	}

	return model.Query[models.ConnectionRequest]().
		WhereEq("status", models.ConnectionRequestInitiated).
		Where("expires_at", "<=", now).
		Update(ctx, db.Values{
			"status":        models.ConnectionRequestExpired,
			"value":         nil,
			"error_code":    "connection_request_expired",
			"error_message": "the connection request expired before it was completed",
		})
}

// UpdateConnection replaces a Connection credential and bumps the revision.
// expectedRevision makes the write compare-and-set, so two concurrent
// updates cannot both win.
func (s *ConnectionService) UpdateConnection(ctx context.Context, workspaceID, connectionID, expectedRevision int64, credentials string) (*models.Connection, error) {
	connection, err := model.Query[models.Connection]().
		Scope(models.ConnectionForWorkspace(workspaceID)).
		WhereEq("id", connectionID).
		First(ctx)
	if err != nil {
		if db.IsNotFound(err) {
			return nil, ErrConnectionRecordNotFound
		}
		return nil, err
	}
	if connection.Status == models.ConnectionRetired {
		return nil, ErrConnectionRetired
	}
	revision := connection.Revision + 1
	rows, err := model.Query[models.Connection]().
		WhereEq("id", connection.ID).
		WhereEq("revision", expectedRevision).
		Update(ctx, db.Values{"revision": revision, "credentials": credentials})
	if err != nil {
		return nil, err
	}
	if rows != 1 {
		return nil, ErrConnectionStaleRevision
	}
	connection.Revision = revision

	return &connection, nil
}

// RetireConnection marks a Connection retired and advances the retirement
// generation for its name. The retirement row is kept afterwards: it fences
// stale requests and is the audit record of who retired the connection.
func (s *ConnectionService) RetireConnection(ctx context.Context, workspaceID, connectionID, actorID int64, reason string) (*models.ConnectionRetirement, error) {
	connection, err := model.Query[models.Connection]().
		Scope(models.ConnectionForWorkspace(workspaceID)).
		WhereEq("id", connectionID).
		First(ctx)
	if err != nil {
		if db.IsNotFound(err) {
			return nil, ErrConnectionRecordNotFound
		}
		return nil, err
	}

	var retirement *models.ConnectionRetirement
	err = db.Transaction(ctx, func(ctx context.Context) error {
		if _, err := model.Query[models.Connection]().WhereEq("id", connection.ID).
			Update(ctx, db.Values{"status": models.ConnectionRetired}); err != nil {
			return err
		}

		row, err := model.Query[models.ConnectionRetirement]().
			Scope(models.ConnectionRetirementForWorkspace(workspaceID)).
			WhereEq("provider", connection.Provider).
			WhereEq("name", connection.Name).
			First(ctx)
		switch {
		case err == nil:
			if _, err := model.Query[models.ConnectionRetirement]().WhereEq("id", row.ID).
				Update(ctx, db.Values{
					"generation":    row.Generation + 1,
					"connection_id": connection.ID,
					"retired_by":    actorID,
					"reason":        reason,
				}); err != nil {
				return err
			}
			row.Generation++
			retirement = &row
		case db.IsNotFound(err):
			created := &models.ConnectionRetirement{
				WorkspaceID:  workspaceID,
				ConnectionID: &connection.ID,
				Provider:     connection.Provider,
				Name:         connection.Name,
				Generation:   1,
				Reason:       &reason,
				RetiredBy:    &actorID,
			}
			if err := model.Create(ctx, created); err != nil {
				return err
			}
			retirement = created
		default:
			return err
		}

		_, err = model.Query[models.ConnectionRequest]().
			Scope(models.ConnectionRequestForWorkspace(workspaceID)).
			WhereEq("provider", connection.Provider).
			WhereEq("name", connection.Name).
			WhereEq("status", models.ConnectionRequestInitiated).
			Update(ctx, db.Values{
				"status":        models.ConnectionRequestFailed,
				"value":         nil,
				"error_code":    "connection_retired",
				"error_message": "the connection was retired",
			})

		return err
	})
	if err != nil {
		return nil, err
	}

	return retirement, nil
}

// ListRetirements returns the retirement records of a Workspace.
func (s *ConnectionService) ListRetirements(ctx context.Context, workspaceID int64) ([]models.ConnectionRetirement, error) {
	return model.Query[models.ConnectionRetirement]().
		Scope(models.ConnectionRetirementForWorkspace(workspaceID)).
		OrderBy("id").
		Get(ctx)
}

// ReferenceRunRevision pins a Run to the Connection revision it used. The
// revision is copied, not looked up later, so rotating the credential never
// rewrites the audit trail.
func (s *ConnectionService) ReferenceRunRevision(ctx context.Context, runID, connectionID, revision int64) error {
	reference := &models.RunConnectionReference{RunID: runID, ConnectionID: connectionID, Revision: revision}

	return model.Create(ctx, reference)
}
