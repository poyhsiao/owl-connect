package connections

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"time"

	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/model"

	"app/models"
	"app/services/contract"
)

// credentialStore is the workspace-scoped persistence seam of the
// OAuth credential resolver. Only credentialResolver reads and writes it.
type credentialStore interface {
	OAuthApp(ctx context.Context, workspaceID int64, provider string) (*models.OAuthApp, error)
	Connection(ctx context.Context, workspaceID, connectionID int64) (*models.Connection, error)
	Reject(ctx context.Context, connection *models.Connection) (bool, error)
	UpdateCredential(ctx context.Context, connection *models.Connection, credentials string) (bool, error)
}

type dbCredentialStore struct{}

func (dbCredentialStore) OAuthApp(ctx context.Context, workspaceID int64, provider string) (*models.OAuthApp, error) {
	return oauthAppForWorkspace(ctx, workspaceID, oauthAppSelector{Provider: provider})
}

func (dbCredentialStore) Connection(ctx context.Context, workspaceID, connectionID int64) (*models.Connection, error) {
	connection, err := model.Query[models.Connection]().
		Scope(models.ConnectionForWorkspace(workspaceID)).
		WhereEq("id", connectionID).
		First(ctx)
	if err != nil {
		return nil, err
	}

	return &connection, nil
}

func (dbCredentialStore) Reject(ctx context.Context, connection *models.Connection) (bool, error) {
	return connectionStates.reject(ctx, connection)
}

func (dbCredentialStore) UpdateCredential(ctx context.Context, current *models.Connection, credentials string) (bool, error) {
	rows, err := model.Query[models.Connection]().
		Scope(models.ConnectionForWorkspace(current.WorkspaceID)).
		WhereEq("id", current.ID).
		WhereEq("revision", current.Revision).
		WhereEq("auth_type", models.AuthOAuth2).
		WhereIn("status", []string{string(models.ConnectionActive), string(models.ConnectionReauthRequired)}).
		Update(ctx, db.Values{
			"credentials": credentials,
			"revision":    current.Revision + 1,
			"status":      models.ConnectionActive,
		})
	if err != nil {
		return false, err
	}

	return rows == 1, nil
}

type oauthRefreshKey struct {
	ConnectionID    int64
	RefreshToken    string
	AuthorizationID string
}

type oauthRefreshCall struct {
	done        chan struct{}
	connection  *models.Connection
	credentials string
	err         error
}

// credentialResolver is the single module behind runtime.CredentialResolver.
// It owns workspace-scoped Connection lookup, revision-safe CAS persistence,
// single-flight refresh, OAuth App enrichment and reauth_required
// classification, returning the post-refresh Connection identity to callers.
type credentialResolver struct {
	store    credentialStore
	endpoint *oauthTokenEndpoint
	now      func(context.Context) time.Time

	mu      sync.Mutex
	flights map[oauthRefreshKey]*oauthRefreshCall
}

func newCredentialResolver(endpoint *oauthTokenEndpoint) *credentialResolver {
	return &credentialResolver{store: dbCredentialStore{}, endpoint: endpoint, now: date.Now}
}

// ResolveCredential resolves the credential handed to a provider executor.
// api_key/custom credentials pass through unchanged; an OAuth2 credential is
// enriched with its OAuth App client fields and refreshed when it is within
// 60 seconds of expiry.
func (s *Service) ResolveCredential(ctx context.Context, connection *models.Connection, provider *contract.Provider) (*models.Connection, string, error) {
	return s.resolver.resolve(ctx, connection, provider)
}

func (r *credentialResolver) resolve(ctx context.Context, connection *models.Connection, provider *contract.Provider) (*models.Connection, string, error) {
	if connection == nil {
		return nil, "", nil
	}
	if connection.Source == models.ConnectionSourceSaas {
		return connection, "", contract.Errorf(contract.ErrOAuthSourceUnavailable, "SaaS credentials are not available locally.")
	}
	if connection.Status != models.ConnectionActive {
		return connection, "", contract.ConnectionStatusError(connection)
	}
	if connection.AuthType != models.AuthOAuth2 {
		return connection, connection.CredentialJSON(), nil
	}

	raw := connection.CredentialJSON()
	var credential OAuth2Credential
	if err := json.Unmarshal([]byte(raw), &credential); err != nil {
		return connection, raw, nil
	}
	app, err := r.store.OAuthApp(ctx, connection.WorkspaceID, connection.Provider)
	if db.IsNotFound(err) {
		app = nil
	} else if err != nil {
		return connection, "", err
	}
	var auth *contract.OAuth2AuthDefinition
	if provider != nil {
		auth = provider.OAuth2
	}
	if !oauthCredentialExpired(&credential, r.now(ctx)) {
		if app == nil || auth == nil {
			return connection, raw, nil
		}
		enriched, _ := enrichOAuthCredential(raw, app, auth)

		return connection, enriched, nil
	}
	if credential.RefreshToken == "" {
		return connection, "", contract.Errorf(contract.ErrOAuthTokenExpired, "%s OAuth access token expired and no refresh token is available. Reconnect %s.", connection.Provider, connection.Provider)
	}
	if app == nil || auth == nil {
		return connection, "", contract.Errorf(contract.ErrOAuthClientConfigRequired, "Configure an OAuth App for %s before refreshing its token.", connection.Provider)
	}

	return r.singleFlight(ctx, connection, provider, app, &credential)
}

func oauthCredentialExpired(credential *OAuth2Credential, now time.Time) bool {
	if credential.ExpiresAt == "" {
		return false
	}
	expiresAt, err := time.Parse(time.RFC3339, credential.ExpiresAt)
	if err != nil {
		expiresAt, err = time.Parse(time.RFC3339Nano, credential.ExpiresAt)
		if err != nil {
			return false
		}
	}

	return !expiresAt.After(now.Add(60 * time.Second))
}

func (r *credentialResolver) singleFlight(ctx context.Context, connection *models.Connection, provider *contract.Provider, app *models.OAuthApp, spent *OAuth2Credential) (*models.Connection, string, error) {
	key := oauthRefreshKey{
		ConnectionID:    connection.ID,
		RefreshToken:    spent.RefreshToken,
		AuthorizationID: spent.OAuthAuthorizationID,
	}
	r.mu.Lock()
	if r.flights == nil {
		r.flights = make(map[oauthRefreshKey]*oauthRefreshCall)
	}
	if call, ok := r.flights[key]; ok {
		r.mu.Unlock()
		select {
		case <-call.done:
			return call.connection, call.credentials, call.err
		case <-ctx.Done():
			return connection, "", contract.Errorf(contract.ErrOAuthTokenRefreshFailed, "OAuth token refresh was cancelled.")
		}
	}
	call := &oauthRefreshCall{done: make(chan struct{})}
	r.flights[key] = call
	r.mu.Unlock()

	refreshedConnection, credentials, err := r.refresh(ctx, connection, provider, app, spent)

	r.mu.Lock()
	call.connection, call.credentials, call.err = refreshedConnection, credentials, err
	delete(r.flights, key)
	close(call.done)
	r.mu.Unlock()

	return refreshedConnection, credentials, err
}

func (r *credentialResolver) refresh(ctx context.Context, connection *models.Connection, provider *contract.Provider, app *models.OAuthApp, spent *OAuth2Credential) (*models.Connection, string, error) {
	current, err := r.store.Connection(ctx, connection.WorkspaceID, connection.ID)
	if err != nil {
		if db.IsNotFound(err) {
			return connection, "", contract.Errorf(contract.ErrConnectionNotFound, "Connection %q no longer exists.", connection.Name)
		}
		return connection, "", err
	}
	if current.Status != models.ConnectionActive {
		return current, "", contract.ConnectionStatusError(current)
	}
	if current.AuthType != models.AuthOAuth2 {
		return current, current.CredentialJSON(), nil
	}
	var currentCredential OAuth2Credential
	if err := json.Unmarshal([]byte(current.CredentialJSON()), &currentCredential); err != nil {
		return current, "", contract.Errorf(contract.ErrOAuthTokenRefreshFailed, "The stored OAuth credential is invalid.")
	}
	if !oauthCredentialExpired(&currentCredential, r.now(ctx)) {
		enriched, _ := enrichOAuthCredential(current.CredentialJSON(), app, provider.OAuth2)

		return current, enriched, nil
	}
	if currentCredential.RefreshToken == "" {
		return current, "", contract.Errorf(contract.ErrOAuthTokenExpired, "%s OAuth access token expired and no refresh token is available. Reconnect %s.", current.Provider, current.Provider)
	}
	if currentCredential.RefreshToken != spent.RefreshToken ||
		currentCredential.OAuthAuthorizationID != spent.OAuthAuthorizationID {
		return current, "", contract.Errorf(contract.ErrOAuthTokenRefreshFailed, "The Connection changed while its OAuth credential was refreshing. Retry the action.")
	}
	connection = current
	spent = &currentCredential

	auth := provider.OAuth2
	refreshURL := auth.RefreshTokenURL
	if refreshURL == "" {
		refreshURL = auth.TokenURL
	}
	tokenURL, err := resolveOAuthEndpointURL(refreshURL, app)
	if err != nil {
		var runtimeError *contract.RuntimeError
		if errors.As(err, &runtimeError) && runtimeError.Code == contract.ErrOAuthClientConfigRequired.Code {
			return connection, "", runtimeError
		}
		return connection, "", contract.Errorf(contract.ErrOAuthTokenRefreshFailed, "OAuth token refresh endpoint is invalid.")
	}

	result, err := r.endpoint.Refresh(ctx, auth, app, tokenURL, spent.RefreshToken, spent.AccessToken, spent.RefreshParameters, oauthTokenRequestTimeout)
	if err != nil {
		var tokenError *OAuthTokenError
		if errors.As(err, &tokenError) && tokenError.ProviderCode == "invalid_grant" && (tokenError.Status == 400 || tokenError.Status == 401) {
			applied, rejectErr := r.store.Reject(ctx, connection)
			if rejectErr != nil {
				return connection, "", rejectErr
			}
			if !applied {
				if fresh, reloadErr := r.store.Connection(ctx, connection.WorkspaceID, connection.ID); reloadErr == nil &&
					fresh.Status == models.ConnectionActive {
					var freshCredential OAuth2Credential
					if json.Unmarshal([]byte(fresh.CredentialJSON()), &freshCredential) == nil &&
						!oauthCredentialExpired(&freshCredential, r.now(ctx)) {
						enriched, _ := enrichOAuthCredential(fresh.CredentialJSON(), app, auth)

						return fresh, enriched, nil
					}
				}
				return connection, "", contract.Errorf(contract.ErrOAuthTokenRefreshFailed, "The Connection changed while its OAuth credential was refreshing. Retry the action.")
			}
			return connection, "", contract.Errorf(contract.ErrOAuthReauthRequired, "OAuth authorization is no longer valid. Reconnect %s.", connection.Provider)
		}
		message := "OAuth token refresh failed."
		if errors.As(err, &tokenError) && tokenError.Message != "" {
			message = tokenError.Message
		}
		return connection, "", contract.Errorf(contract.ErrOAuthTokenRefreshFailed, "%s", message)
	}

	return r.persist(ctx, connection, app, auth, spent, result)
}

func (r *credentialResolver) persist(ctx context.Context, connection *models.Connection, app *models.OAuthApp, auth *contract.OAuth2AuthDefinition, spent *OAuth2Credential, result *OAuthTokenResult) (*models.Connection, string, error) {
	current := connection
	now := r.now(ctx)
	for range 3 {
		var currentCredential OAuth2Credential
		if err := json.Unmarshal([]byte(current.CredentialJSON()), &currentCredential); err != nil {
			return current, "", contract.Errorf(contract.ErrOAuthTokenRefreshFailed, "The stored OAuth credential is invalid.")
		}
		if current.AuthType != models.AuthOAuth2 ||
			currentCredential.RefreshToken != spent.RefreshToken ||
			currentCredential.OAuthAuthorizationID != spent.OAuthAuthorizationID {
			return current, "", contract.Errorf(contract.ErrOAuthTokenRefreshFailed, "The Connection changed while its OAuth credential was refreshing. Retry the action.")
		}

		merged := mergeRefreshedOAuthCredential(currentCredential, result, now)
		mergedJSON, err := json.Marshal(merged)
		if err != nil {
			return current, "", err
		}
		applied, err := r.store.UpdateCredential(ctx, current, string(mergedJSON))
		if err != nil {
			return current, "", err
		}
		if applied {
			fresh, err := r.store.Connection(ctx, current.WorkspaceID, current.ID)
			if err != nil {
				return current, "", err
			}
			enriched, _ := enrichOAuthCredential(fresh.CredentialJSON(), app, auth)

			return fresh, enriched, nil
		}

		reloaded, err := r.store.Connection(ctx, current.WorkspaceID, current.ID)
		if err != nil {
			if db.IsNotFound(err) {
				return current, "", contract.Errorf(contract.ErrConnectionNotFound, "Connection %q no longer exists.", current.Name)
			}
			return current, "", err
		}
		if reloaded.Status == models.ConnectionRetired || reloaded.Status == models.ConnectionDisabled {
			return reloaded, "", contract.Errorf(contract.ErrConnectionInactive, "Connection %q is %s.", reloaded.Name, string(reloaded.Status))
		}
		current = reloaded
	}

	return current, "", contract.Errorf(contract.ErrOAuthTokenRefreshFailed, "The Connection changed while its OAuth credential was refreshing. Retry the action.")
}

func mergeRefreshedOAuthCredential(current OAuth2Credential, result *OAuthTokenResult, now time.Time) OAuth2Credential {
	merged := current
	if merged.AuthType == "" {
		merged.AuthType = "oauth2"
	}
	merged.AccessToken = result.AccessToken
	if result.TokenType != "" {
		merged.TokenType = result.TokenType
	}
	if result.RefreshToken != "" {
		merged.RefreshToken = result.RefreshToken
	}
	switch {
	case result.ExpiresAt != nil:
		merged.ExpiresAt = result.ExpiresAt.UTC().Format(time.RFC3339)
		merged.ExpiresIn = result.ExpiresIn
	case merged.ExpiresIn > 0:
		merged.ExpiresAt = now.Add(time.Duration(merged.ExpiresIn) * time.Second).UTC().Format(time.RFC3339)
	default:
		merged.ExpiresAt = ""
	}

	return merged
}

func enrichOAuthCredential(raw string, app *models.OAuthApp, auth *contract.OAuth2AuthDefinition) (string, error) {
	var payload map[string]any
	if err := json.Unmarshal([]byte(raw), &payload); err != nil || payload == nil {
		return raw, nil
	}
	payload["clientId"] = app.ClientID
	payload["clientSecret"] = app.SecretValue()
	for _, field := range auth.ClientConfigFields {
		if field.Secret || strings.TrimSpace(field.Key) == "" {
			continue
		}
		value := strings.TrimSpace(app.ExtraFields.V[field.Key])
		if value == "" {
			value = strings.TrimSpace(field.DefaultValue)
		}
		if value != "" {
			payload[field.Key] = value
		}
	}
	if tokenURL, err := resolveOAuthEndpointURL(auth.TokenURL, app); err == nil {
		payload["tokenUrl"] = tokenURL
	}
	encoded, err := json.Marshal(payload)
	if err != nil {
		return raw, nil
	}

	return string(encoded), nil
}
