package connections

import (
	"context"
	"errors"
	"net/http"

	"go.laravel.com/db"
	"go.laravel.com/model"

	"app/models"
	"app/services/contract"
	"app/services/credentials"
)

// connectionTransitionKind selects what a Connection transition may write.
type connectionTransitionKind int

const (
	// connectionWrite creates or rotates a Connection and stores the credential.
	connectionWrite connectionTransitionKind = iota
	// connectionRecheck revalidates a stored credential. It never creates a
	// Connection, stores a credential or bumps the revision.
	connectionRecheck
)

// connectionTransition is one credential-driven change to a Connection.
type connectionTransition struct {
	// kind selects a writing transition or a background recheck.
	kind connectionTransitionKind
	// connection is the loaded row; nil creates a Connection.
	connection *models.Connection
	// workspaceID, provider and name identify a created Connection.
	workspaceID int64
	provider    string
	name        string
	// credential is validated and, for a write, stored.
	credential string
	// authType sets the Connection auth type on create or rotate; empty keeps
	// the existing type on rotate and defaults to api_key on create.
	authType models.ConnectionAuthType
	// identity is the credential's already-resolved provider identity. When
	// set, apply writes it without querying the provider again, so a caller
	// can validate before opening a transaction.
	identity *contract.CredentialIdentity
	// validate runs the provider identity query. A hosted credential has no
	// local value to check.
	validate bool
	// expectedRevision makes a rotation compare-and-set.
	expectedRevision int64
}

// connectionTransitionOutcome reports what one transition observed and wrote.
type connectionTransitionOutcome struct {
	// connection is the row after a write.
	connection *models.Connection
	// checked reports that the provider answered for the credential.
	checked bool
	// restored reports that reauth_required was cleared.
	restored bool
	// converged reports that provider_account_id was replaced.
	converged bool
	// rejected reports that the Connection was marked reauth_required.
	rejected bool
	// transient reports a provider failure left for the next pass.
	transient bool
}

// connectionChange is the identity and status columns one check changes.
type connectionChange struct {
	converged bool
	restored  bool
	values    db.Values
}

func (c *connectionChange) set(column string, value any) {
	if c.values == nil {
		c.values = db.Values{}
	}
	c.values[column] = value
}

// connectionTransitions is the single writer for Connection rows. Request
// completion, credential rotation and background revalidation all enter
// through apply, so the retired/rejected/restored/converged decisions live in
// one place instead of being repeated at every call site.
type connectionTransitions struct{}

var connectionStates connectionTransitions

// apply runs the state machine for t. The validator on s is the only source
// of provider identity.
func (connectionTransitions) apply(ctx context.Context, s *Service, t connectionTransition) (connectionTransitionOutcome, error) {
	var out connectionTransitionOutcome
	connection := t.connection

	if t.kind == connectionWrite && connection != nil && connection.Status == models.ConnectionRetired {
		return out, ErrConnectionRetired
	}

	var identity contract.CredentialIdentity
	if t.identity != nil {
		identity = *t.identity
	} else if t.validate {
		provider := t.provider
		if connection != nil {
			provider = connection.Provider
		}
		resolved, err := s.validateCredential(ctx, provider, t.credential)
		if err != nil {
			if t.kind == connectionWrite {
				return out, credentialError(err)
			}
			out.checked = true
			if !credentials.CredentialRejected(err) {
				out.transient = true

				return out, nil
			}
			applied, err := connectionStates.reject(ctx, connection)
			out.rejected = applied

			return out, err
		}
		identity = resolved
	}

	if t.kind == connectionRecheck {
		out.checked = identity.Queried
		if !identity.Queried {
			return out, nil
		}
		restored, converged, err := connectionStates.recheck(ctx, connection, identity)
		out.restored, out.converged = restored, converged

		return out, err
	}

	if connection == nil {
		created, change, err := connectionStates.create(ctx, t, identity)
		out.connection = created
		out.restored, out.converged = change.restored, change.converged

		return out, err
	}
	rotated, change, err := connectionStates.rotate(ctx, t, identity)
	out.connection = rotated
	out.restored, out.converged = change.restored, change.converged

	return out, err
}

// retire marks a Connection retired. The row is kept as the audit record.
func (connectionTransitions) retire(ctx context.Context, connection *models.Connection) error {
	if _, err := model.Query[models.Connection]().
		WhereEq("id", connection.ID).
		Update(ctx, db.Values{"status": models.ConnectionRetired}); err != nil {
		return err
	}
	connection.Status = models.ConnectionRetired

	return nil
}

// hosted applies the remote references of a completed hosted request to the
// Connection it names: it replaces the existing row or creates one, storing no
// local credential, and returns the Connection whose remote account it
// replaced so the caller can queue that account for cleanup.
func (connectionTransitions) hosted(ctx context.Context, request *models.ConnectionRequest, providerAccountID *string) (*models.Connection, *models.Connection, error) {
	existing, err := model.Query[models.Connection]().
		Scope(models.ConnectionForWorkspace(request.WorkspaceID)).
		WhereEq("provider", request.Provider).
		WhereEq("name", request.Name).
		First(ctx)
	switch {
	case err == nil:
		if existing.Status == models.ConnectionRetired {
			return nil, nil, ErrConnectionRetired
		}
		var replaced *models.Connection
		if existing.RemoteAccountID != nil &&
			(request.RemoteAccountID == nil || *existing.RemoteAccountID != *request.RemoteAccountID) {
			previous := existing
			replaced = &previous
		}
		providerID := providerAccountID
		if providerID == nil {
			providerID = existing.ProviderAccountID
		}
		revision := existing.Revision + 1
		rows, err := model.Query[models.Connection]().
			WhereEq("id", existing.ID).
			WhereEq("revision", existing.Revision).
			Update(ctx, db.Values{
				"revision":            revision,
				"credentials":         nil,
				"source":              models.ConnectionSourceSaas,
				"managed_project_id":  request.ManagedProjectID,
				"provider_config_id":  request.ProviderConfigID,
				"external_user_id":    request.ExternalUserID,
				"remote_account_id":   request.RemoteAccountID,
				"local_request_id":    request.State,
				"provider_account_id": providerID,
			})
		if err != nil {
			return nil, nil, err
		}
		if rows != 1 {
			return nil, nil, ErrConnectionStaleRevision
		}
		refreshed, err := model.Query[models.Connection]().WhereEq("id", existing.ID).First(ctx)
		if err != nil {
			return nil, nil, err
		}

		return &refreshed, replaced, nil
	case db.IsNotFound(err):
		created := &models.Connection{
			WorkspaceID:       request.WorkspaceID,
			Provider:          request.Provider,
			Name:              request.Name,
			AuthType:          models.AuthOAuth2,
			Status:            models.ConnectionActive,
			Revision:          1,
			Source:            models.ConnectionSourceSaas,
			ManagedProjectID:  request.ManagedProjectID,
			ProviderConfigID:  request.ProviderConfigID,
			ExternalUserID:    request.ExternalUserID,
			RemoteAccountID:   request.RemoteAccountID,
			LocalRequestID:    &request.State,
			ProviderAccountID: providerAccountID,
		}
		if err := model.Create(ctx, created); err != nil {
			return nil, nil, err
		}

		return created, nil, nil
	default:
		return nil, nil, err
	}
}

// create inserts the Connection a completed request asked for.
func (connectionTransitions) create(ctx context.Context, t connectionTransition, identity contract.CredentialIdentity) (*models.Connection, connectionChange, error) {
	authType := t.authType
	if authType == "" {
		authType = models.AuthAPIKey
	}
	created := &models.Connection{
		WorkspaceID: t.workspaceID,
		Provider:    t.provider,
		Name:        t.name,
		AuthType:    authType,
		Status:      models.ConnectionActive,
		Revision:    1,
	}
	change := resolveConnectionIdentity(created, identity)
	created.SetCredentials(t.credential)
	if err := model.Create(ctx, created); err != nil {
		return nil, change, err
	}

	return created, change, nil
}

// rotate stores a new credential and bumps the revision.
func (connectionTransitions) rotate(ctx context.Context, t connectionTransition, identity contract.CredentialIdentity) (*models.Connection, connectionChange, error) {
	connection := t.connection
	expected := t.expectedRevision
	revision := connection.Revision + 1
	values := db.Values{"revision": revision, "credentials": t.credential}
	var cleanupManagedProjectID, cleanupProviderConfigID, cleanupExternalUserID *string
	var cleanupRemoteAccountID string
	if t.authType != "" && t.authType != connection.AuthType {
		values["auth_type"] = t.authType
		connection.AuthType = t.authType
		if connection.Source == models.ConnectionSourceSaas {
			// A local credential replaces the hosted one: queue its remote
			// account for cleanup and drop every stale SaaS reference.
			cleanupManagedProjectID, cleanupProviderConfigID = connection.ManagedProjectID, connection.ProviderConfigID
			cleanupExternalUserID, cleanupRemoteAccountID = connection.ExternalUserID, ptrValue(connection.RemoteAccountID)
			values["source"] = models.ConnectionSourceSelfHosted
			values["managed_project_id"] = nil
			values["provider_config_id"] = nil
			values["external_user_id"] = nil
			values["remote_account_id"] = nil
			values["local_request_id"] = nil
			values["provider_account_id"] = nil
			connection.Source = models.ConnectionSourceSelfHosted
			connection.ManagedProjectID = nil
			connection.ProviderConfigID = nil
			connection.ExternalUserID = nil
			connection.RemoteAccountID = nil
			connection.LocalRequestID = nil
			connection.ProviderAccountID = nil
		}
	}
	change := resolveConnectionIdentity(connection, identity)
	for column, value := range change.values {
		values[column] = value
	}
	rows, err := model.Query[models.Connection]().
		WhereEq("id", connection.ID).
		WhereEq("revision", expected).
		Update(ctx, values)
	if err != nil {
		return nil, change, err
	}
	if rows != 1 {
		return nil, change, ErrConnectionStaleRevision
	}
	connection.Revision = revision
	if cleanupManagedProjectID != nil {
		if err := (connectionRequestTransitions{}).queueAccountCleanup(ctx, cleanupManagedProjectID, cleanupProviderConfigID, cleanupExternalUserID, connection.Provider, cleanupRemoteAccountID); err != nil {
			return nil, change, err
		}
	}

	return connection, change, nil
}

// recheck writes the identity and status a provider check resolved without
// bumping the revision: a check is not a credential write. An unchanged
// identity writes nothing.
func (connectionTransitions) recheck(ctx context.Context, connection *models.Connection, identity contract.CredentialIdentity) (bool, bool, error) {
	status, revision := connection.Status, connection.Revision
	change := resolveConnectionIdentity(connection, identity)
	if !change.converged && !change.restored {
		return false, false, nil
	}
	rows, err := model.Query[models.Connection]().
		WhereEq("id", connection.ID).
		WhereEq("status", status).
		WhereEq("revision", revision).
		Update(ctx, change.values)
	if err != nil || rows != 1 {
		return false, false, err
	}

	return change.restored, change.converged, nil
}

// reject marks a Connection reauth_required, keeping its credential and audit
// data. An already rejected Connection is left untouched.
func (connectionTransitions) reject(ctx context.Context, connection *models.Connection) (bool, error) {
	if connection.Status == models.ConnectionReauthRequired {
		return false, nil
	}
	status := connection.Status
	rows, err := model.Query[models.Connection]().
		WhereEq("id", connection.ID).
		WhereEq("status", status).
		WhereEq("revision", connection.Revision).
		Update(ctx, db.Values{"status": models.ConnectionReauthRequired})
	if err != nil {
		return false, err
	}
	if rows != 1 {
		return false, nil
	}
	connection.Status = models.ConnectionReauthRequired

	return true, nil
}

// resolveConnectionIdentity folds a validated identity into connection: it
// records the provider account and clears reauth_required.
func resolveConnectionIdentity(connection *models.Connection, identity contract.CredentialIdentity) connectionChange {
	var change connectionChange
	if accountID := providerAccountID(identity); accountID != nil {
		change.converged = connection.ProviderAccountID == nil || *connection.ProviderAccountID != *accountID
		connection.ProviderAccountID = accountID
		change.set("provider_account_id", accountID)
	}
	if connection.Status == models.ConnectionReauthRequired {
		connection.Status = models.ConnectionActive
		change.restored = true
		change.set("status", models.ConnectionActive)
	}

	return change
}

// credentialError keeps a provider's own error classification: a rejected
// credential stays contract.ErrCredentialInvalid, and a transient failure stays a
// provider error instead of being reported as a bad credential.
func credentialError(err error) error {
	var runtimeError *contract.RuntimeError
	if errors.As(err, &runtimeError) {
		return runtimeError
	}

	return &contract.RuntimeError{Code: "provider_error", Status: http.StatusBadGateway, Message: err.Error()}
}

// providerAccountID turns a validated identity into the stored column value:
// providers without an identity query keep it NULL.
func providerAccountID(identity contract.CredentialIdentity) *string {
	if identity.AccountID == "" {
		return nil
	}
	accountID := identity.AccountID

	return &accountID
}
