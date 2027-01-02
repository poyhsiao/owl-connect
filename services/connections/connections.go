package connections

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"
	"go.laravel.com/db"
	"go.laravel.com/model"

	"app/models"
	"app/services/contract"
)

// Connection lifecycle errors, mapped to HTTP statuses by handlers.
var (
	ErrConnectionRecordNotFound = errors.New("connection: not found")
	ErrConnectionRequestExpired = errors.New("connection: request expired")
	ErrConnectionRequestSettled = errors.New("connection: request already settled")
	ErrConnectionStaleRevision  = errors.New("connection: stale revision")
	ErrConnectionRetired        = errors.New("connection: retired")
)

// Service owns Connection identity/revision, Connection Requests
// and Connection Retirement. Every method works inside one Workspace
// (ADR-0006): the workspace id comes from the caller's access check, never
// from request input.
type Service struct {
	// Validator verifies a credential before it is stored or rotated.
	Validator contract.CredentialValidator
	// Providers resolves provider metadata for local OAuth flows.
	Providers ProviderLookup
	// oauthEndpoint owns remote token-endpoint protocol behind an HTTP seam.
	oauthEndpoint *oauthTokenEndpoint
	// resolver owns OAuth2 credential resolution and refresh behind
	// runtime.CredentialResolver.
	resolver *credentialResolver
}

// NewConnectionService returns a Service using validator and, when supplied,
// the provider catalog for local OAuth flows.
func NewConnectionService(validator contract.CredentialValidator, providers ...ProviderLookup) *Service {
	endpoint := newOAuthTokenEndpoint(liveOAuthHTTPAdapter{})
	service := &Service{Validator: validator, oauthEndpoint: endpoint, resolver: newCredentialResolver(endpoint)}
	if len(providers) > 0 {
		service.Providers = providers[0]
	}

	return service
}

// validateCredential runs the configured validator. The error is returned
// unchanged so callers can tell a rejected credential from a transient
// provider failure.
func (s *Service) validateCredential(ctx context.Context, provider, credential string) (contract.CredentialIdentity, error) {
	return s.Validator.Validate(ctx, provider, credential)
}

// RequestInput starts a Connection Request for a provider/name pair.
type RequestInput struct {
	WorkspaceID      int64
	Provider         string
	Name             string
	Kind             models.ConnectionRequestKind
	AuthType         models.ConnectionAuthType
	State            string
	Value            *string
	ManagedProjectID *string
	ProviderConfigID *string
	ReturnURI        *string
	TTL              time.Duration
}

// StartRequest creates a pending Connection Request owned by the Workspace.
// The state is an opaque random value: it is the only handle a browser flow
// gets, so it must not be derivable from the owner or the connection name.
func (s *Service) StartRequest(ctx context.Context, in RequestInput) (*models.ConnectionRequest, error) {
	if in.Name == "" {
		in.Name = "default"
	}
	if in.Kind == "" {
		in.Kind = models.ConnectionRequestLocal
	}
	if in.AuthType == "" {
		in.AuthType = models.AuthAPIKey
	}
	if in.State == "" {
		in.State = uuid.NewString()
	}
	if in.TTL <= 0 {
		in.TTL = 15 * time.Minute
	}
	request := &models.ConnectionRequest{
		WorkspaceID:      in.WorkspaceID,
		Provider:         in.Provider,
		Name:             in.Name,
		Kind:             in.Kind,
		AuthType:         in.AuthType,
		State:            in.State,
		Status:           models.ConnectionRequestInitiated,
		ManagedProjectID: in.ManagedProjectID,
		ProviderConfigID: in.ProviderConfigID,
		ReturnURI:        in.ReturnURI,
		ExpiresAt:        time.Now().Add(in.TTL),
	}
	if in.Value != nil {
		request.SetValue(*in.Value)
	}
	if err := requestTransitions.create(ctx, request); err != nil {
		return nil, err
	}

	return request, nil
}

// GetRequest reads a request by state inside the Workspace. A request of
// another Workspace is reported as not found, never as forbidden.
func (s *Service) GetRequest(ctx context.Context, workspaceID int64, state string) (*models.ConnectionRequest, error) {
	return requestTransitions.findForWorkspace(ctx, workspaceID, state)
}

// CompleteRequest turns a pending local request into a Connection. It is
// idempotent per request: an expired request is marked expired and creates
// nothing; a settled request returns its outcome unchanged.
func (s *Service) CompleteRequest(ctx context.Context, workspaceID int64, state string) (*models.Connection, *models.ConnectionRequest, error) {
	request, err := s.GetRequest(ctx, workspaceID, state)
	if err != nil {
		return nil, nil, err
	}
	if request.Status != models.ConnectionRequestInitiated {
		return nil, request, ErrConnectionRequestSettled
	}
	if request.IsExpired() {
		settled, err := requestTransitions.expireOne(ctx, request)
		if err != nil {
			return nil, nil, err
		}
		if !settled {
			return nil, request, ErrConnectionRequestSettled
		}

		return nil, request, ErrConnectionRequestExpired
	}
	if request.Kind != models.ConnectionRequestLocal || request.Value == nil {
		return nil, request, ErrConnectionRequestSettled
	}
	credential := request.Value.Value
	identity, err := s.validateCredential(ctx, request.Provider, credential)
	if err != nil {
		return nil, nil, credentialError(err)
	}

	var connection *models.Connection
	err = db.Transaction(ctx, func(ctx context.Context) error {
		existing, err := model.Query[models.Connection]().
			Scope(models.ConnectionForWorkspace(workspaceID)).
			WhereEq("provider", request.Provider).
			WhereEq("name", request.Name).
			First(ctx)
		transition := connectionTransition{
			kind:        connectionWrite,
			workspaceID: workspaceID,
			provider:    request.Provider,
			name:        request.Name,
			authType:    request.AuthType,
			credential:  credential,
			identity:    &identity,
		}
		switch {
		case err == nil:
			transition.connection = &existing
			transition.expectedRevision = existing.Revision
		case db.IsNotFound(err):
		default:
			return err
		}
		outcome, err := connectionStates.apply(ctx, s, transition)
		if err != nil {
			return err
		}
		connection = outcome.connection

		connected, err := requestTransitions.connectLocal(ctx, request, connection.ID, connection.Revision)
		if err != nil {
			return err
		}
		if !connected {
			return ErrConnectionRequestSettled
		}

		return nil
	})
	if err != nil {
		return nil, nil, err
	}

	return connection, request, nil
}

// ExpireRequests marks pending requests past their expiry as expired and
// clears their credential, so an abandoned request cannot keep it forever.
// Settling a hosted request also queues its remote resources for cleanup.
func (s *Service) ExpireRequests(ctx context.Context, now time.Time) (int64, error) {
	var expired []models.ConnectionRequest
	err := db.Transaction(ctx, func(ctx context.Context) error {
		rows, err := requestTransitions.expireDue(ctx, now)
		if err != nil {
			return err
		}
		expired = rows
		// System-wide cleanup: expired states belong to every Workspace.
		if _, err := model.Query[models.OAuthState]().Where("expires_at", "<=", now).Delete(ctx); err != nil {
			return err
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
// updates cannot both win. An optional authType persists a method change with
// the new credential.
func (s *Service) UpdateConnection(ctx context.Context, workspaceID, connectionID, expectedRevision int64, credentials string, authType ...models.ConnectionAuthType) (*models.Connection, error) {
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
	var requestedAuthType models.ConnectionAuthType
	if len(authType) > 0 {
		requestedAuthType = authType[0]
	}
	outcome, err := connectionStates.apply(ctx, s, connectionTransition{
		kind:             connectionWrite,
		connection:       &connection,
		credential:       credentials,
		authType:         requestedAuthType,
		validate:         !connection.UsesHostedCredentials(),
		expectedRevision: expectedRevision,
	})
	if err != nil {
		return nil, err
	}

	return outcome.connection, nil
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
func (s *Service) RevalidateConnections(ctx context.Context) (RevalidationResult, error) {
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
		outcome, err := connectionStates.apply(ctx, s, connectionTransition{
			kind:       connectionRecheck,
			connection: connection,
			credential: connection.CredentialJSON(),
			validate:   true,
		})
		if err != nil {
			return result, err
		}
		if !outcome.checked {
			continue
		}
		result.Checked++
		switch {
		case outcome.transient:
			result.Transient++
		case outcome.rejected:
			result.Rejected++
		default:
			if outcome.restored {
				result.Restored++
			}
			if outcome.converged {
				result.Converged++
			}
		}
	}

	return result, nil
}

// RetireConnection marks a Connection retired and advances the retirement
// generation for its name. The retirement row is kept afterwards: it fences
// stale requests and is the audit record of who retired the connection.
func (s *Service) RetireConnection(ctx context.Context, workspaceID, connectionID, actorID int64, reason string) (*models.ConnectionRetirement, error) {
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
		if err := requestTransitions.retireConnection(ctx, &connection, "connection_retired", "the connection was retired"); err != nil {
			return err
		}

		row, err := model.Query[models.ConnectionRetirement]().
			Scope(models.ConnectionRetirementForWorkspace(workspaceID)).
			WhereEq("provider", connection.Provider).
			WhereEq("name", connection.Name).
			First(ctx)
		switch {
		case err == nil:
			if _, err := model.Query[models.ConnectionRetirement]().
				Scope(models.ConnectionRetirementForWorkspace(workspaceID)).
				WhereEq("id", row.ID).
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

		refreshed, err := model.Find[models.Connection](ctx, connection.ID)
		if err != nil {
			return err
		}
		connection = refreshed

		return nil
	})
	if err != nil {
		return nil, err
	}

	if outcome := s.oauthRevocationOutcome(ctx, &connection); outcome != "" {
		if _, err := model.Query[models.ConnectionRetirement]().
			Scope(models.ConnectionRetirementForWorkspace(workspaceID)).
			WhereEq("id", retirement.ID).
			Update(ctx, db.Values{"revocation_outcome": outcome}); err == nil {
			retirement.RevocationOutcome = &outcome
		}
	}

	return retirement, nil
}

// ListRetirements returns the retirement records of a Workspace.
func (s *Service) ListRetirements(ctx context.Context, workspaceID int64) ([]models.ConnectionRetirement, error) {
	return model.Query[models.ConnectionRetirement]().
		Scope(models.ConnectionRetirementForWorkspace(workspaceID)).
		OrderBy("id").
		Get(ctx)
}

// ReferenceRunRevision pins a Run to the Connection revision it used. The
// revision is copied, not looked up later, so rotating the credential never
// rewrites the audit trail.
func (s *Service) ReferenceRunRevision(ctx context.Context, runID, connectionID, revision int64) error {
	reference := &models.RunConnectionReference{RunID: runID, ConnectionID: connectionID, Revision: revision}

	return model.Create(ctx, reference)
}
