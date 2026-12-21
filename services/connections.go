package services

import (
	"context"
	"errors"
	"net/http"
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
type ConnectionService struct {
	// Validator verifies a credential before it is stored or rotated. A nil
	// validator validates against the default catalog.
	Validator CredentialValidator
}

// NewConnectionService returns a ConnectionService.
func NewConnectionService() *ConnectionService {
	return &ConnectionService{Validator: NewCatalogCredentialValidator(DefaultCatalog())}
}

// validateCredential runs the configured validator. The error is returned
// unchanged so callers can tell a rejected credential from a transient
// provider failure.
func (s *ConnectionService) validateCredential(ctx context.Context, provider, credential string) (CredentialIdentity, error) {
	validator := s.Validator
	if validator == nil {
		validator = NewCatalogCredentialValidator(DefaultCatalog())
	}

	return validator.Validate(ctx, provider, credential)
}

// credentialError keeps a provider's own error classification: a rejected
// credential stays ErrCredentialInvalid, and a transient failure stays a
// provider error instead of being reported as a bad credential.
func credentialError(err error) error {
	var runtimeError *RuntimeError
	if errors.As(err, &runtimeError) {
		return runtimeError
	}

	return &RuntimeError{Code: "provider_error", Status: http.StatusBadGateway, Message: err.Error()}
}

// providerAccountID turns a validated identity into the stored column value:
// providers without an identity query keep it NULL.
func providerAccountID(identity CredentialIdentity) *string {
	if identity.AccountID == "" {
		return nil
	}
	accountID := identity.AccountID

	return &accountID
}

// identityOutcome is the Provider Account identity resolved for a credential,
// folded into a Connection's state.
type identityOutcome struct {
	// accountID is the resolved Provider Account, nil when the provider has
	// no identity query.
	accountID *string
	// queried reports whether the provider actually resolved an identity.
	queried bool
	// converged reports that accountID replaced a different stored account.
	converged bool
	// restored reports that reauth_required was cleared.
	restored bool
	// rejected reports that the provider rejected the credential.
	rejected bool
	// values are the Connection columns the outcome changes.
	values db.Values
}

func (o *identityOutcome) set(column string, value any) {
	if o.values == nil {
		o.values = db.Values{}
	}
	o.values[column] = value
}

// applyIdentity is the one validate -> identity -> state step shared by
// Connection create, rotation and revalidation. It validates the credential
// when validate is set (rotation of hosted credentials has no local
// credential to check), records the resolved Provider Account, and clears
// reauth_required. A rejected credential is reported on the outcome with its
// error; a transient failure is returned unchanged.
func (s *ConnectionService) applyIdentity(ctx context.Context, connection *models.Connection, credential string, validate bool) (identityOutcome, error) {
	var outcome identityOutcome
	if validate {
		identity, err := s.validateCredential(ctx, connection.Provider, credential)
		if err != nil {
			outcome.rejected = credentialRejected(err)

			return outcome, err
		}
		outcome.queried = identity.Queried
		if accountID := providerAccountID(identity); accountID != nil {
			outcome.accountID = accountID
			outcome.converged = connection.ProviderAccountID == nil || *connection.ProviderAccountID != *accountID
			connection.ProviderAccountID = accountID
			outcome.set("provider_account_id", accountID)
		}
	}
	if connection.Status == models.ConnectionReauthRequired {
		connection.Status = models.ConnectionActive
		outcome.restored = true
		outcome.set("status", models.ConnectionActive)
	}

	return outcome, nil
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
	var identityErr error
	err = db.Transaction(ctx, func(ctx context.Context) error {
		existing, err := model.Query[models.Connection]().
			Scope(models.ConnectionForWorkspace(workspaceID)).
			WhereEq("provider", request.Provider).
			WhereEq("name", request.Name).
			First(ctx)
		switch {
		case err == nil:
			outcome, err := s.applyIdentity(ctx, &existing, credential, true)
			if err != nil {
				identityErr = err
				return err
			}
			if existing.Status == models.ConnectionRetired {
				return ErrConnectionRetired
			}
			revision := existing.Revision + 1
			values := db.Values{"revision": revision, "credentials": credential}
			for column, value := range outcome.values {
				values[column] = value
			}
			rows, err := model.Query[models.Connection]().
				WhereEq("id", existing.ID).
				WhereEq("revision", existing.Revision).
				Update(ctx, values)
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
			if _, err := s.applyIdentity(ctx, created, credential, true); err != nil {
				identityErr = err
				return err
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
		if identityErr != nil {
			return nil, request, credentialError(identityErr)
		}
		return nil, nil, err
	}

	return connection, request, nil
}

// ExpireRequests marks pending requests past their expiry as expired and
// clears their credential, so an abandoned request cannot keep it forever.
// A hosted request queues its remote resources for cleanup first: once the
// request is settled, nothing else remembers them.
func (s *ConnectionService) ExpireRequests(ctx context.Context, now time.Time) (int64, error) {
	var expired []models.ConnectionRequest
	err := db.Transaction(ctx, func(ctx context.Context) error {
		rows, err := db.Select[models.ConnectionRequest](ctx, `update connection_requests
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
		if err != nil {
			return err
		}
		expired = rows
		for i := range rows {
			if rows[i].Kind != models.ConnectionRequestSaas {
				continue
			}
			if err := queueRequestCleanup(ctx, &rows[i]); err != nil {
				return err
			}
		}

		return nil
	})
	if err != nil {
		return 0, err
	}

	return int64(len(expired)), nil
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
	outcome, err := s.applyIdentity(ctx, &connection, credentials, !connection.UsesHostedCredentials())
	if err != nil {
		return nil, credentialError(err)
	}
	values := db.Values{"revision": connection.Revision + 1, "credentials": credentials}
	for column, value := range outcome.values {
		values[column] = value
	}
	rows, err := model.Query[models.Connection]().
		WhereEq("id", connection.ID).
		WhereEq("revision", expectedRevision).
		Update(ctx, values)
	if err != nil {
		return nil, err
	}
	if rows != 1 {
		return nil, ErrConnectionStaleRevision
	}
	connection.Revision++

	return &connection, nil
}

// RevalidationResult counts one background revalidation pass.
type RevalidationResult struct {
	// Checked counts Connections whose credential the provider verified.
	Checked int
	// Restored counts Connections cleared from reauth_required to active.
	Restored int
	// Converged counts Connections whose stored provider_account_id was
	// replaced by the account the provider now resolves.
	Converged int
	// Rejected counts Connections marked reauth_required.
	Rejected int
	// Transient counts failures left for the next pass.
	Transient int
}

// RevalidateConnections re-checks the stored credential of every local
// Connection. A rejected credential marks the Connection reauth_required
// without deleting its audit data; a transient failure leaves the status for
// the next pass; a successful check clears reauth_required back to active and
// converges a stale provider_account_id to the resolved account.
// Providers without an identity query are skipped: there is nothing to check.
func (s *ConnectionService) RevalidateConnections(ctx context.Context) (RevalidationResult, error) {
	var result RevalidationResult
	connections, err := model.Query[models.Connection]().
		WhereIn("status", []string{string(models.ConnectionActive), string(models.ConnectionReauthRequired)}).
		OrderBy("id").
		Get(ctx)
	if err != nil {
		return result, err
	}
	for i := range connections {
		connection := &connections[i]
		if connection.UsesHostedCredentials() {
			continue
		}
		status, revision := connection.Status, connection.Revision
		outcome, err := s.applyIdentity(ctx, connection, connection.CredentialJSON(), true)
		switch {
		case err == nil && !outcome.queried:
			continue
		case err == nil:
			result.Checked++
			if len(outcome.values) == 0 {
				continue
			}
			rows, err := model.Query[models.Connection]().
				WhereEq("id", connection.ID).
				WhereEq("status", status).
				WhereEq("revision", revision).
				Update(ctx, outcome.values)
			if err != nil {
				return result, err
			}
			if rows == 1 {
				if outcome.converged {
					result.Converged++
				}
				if outcome.restored {
					result.Restored++
				}
			}
		case outcome.rejected:
			result.Checked++
			if status == models.ConnectionReauthRequired {
				continue
			}
			rows, err := model.Query[models.Connection]().
				WhereEq("id", connection.ID).
				WhereEq("status", status).
				WhereEq("revision", revision).
				Update(ctx, db.Values{"status": models.ConnectionReauthRequired})
			if err != nil {
				return result, err
			}
			if rows == 1 {
				result.Rejected++
			}
		default:
			result.Checked++
			result.Transient++
		}
	}

	return result, nil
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
		if err := queueAccountCleanup(ctx, &connection); err != nil {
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
