package connections

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/model"

	"app/models"
	"app/services/contract"
)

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

// ResolveCredential resolves the credential handed to a provider executor.
// api_key/custom credentials pass through unchanged; an OAuth2 credential is
// enriched with its OAuth App client fields and refreshed when it is within
// 60 seconds of expiry.
func (s *Service) ResolveCredential(ctx context.Context, connection *models.Connection, provider *contract.Provider) (*models.Connection, string, error) {
	if connection == nil {
		return nil, "", nil
	}
	if connection.Source == models.ConnectionSourceSaas {
		return connection, "", contract.Errorf(contract.ErrOAuthSourceUnavailable, "SaaS credentials are not available locally.")
	}
	if connection.Status != models.ConnectionActive {
		if connection.Status == models.ConnectionReauthRequired && connection.AuthType == models.AuthOAuth2 {
			return connection, "", contract.Errorf(contract.ErrOAuthReauthRequired, "OAuth authorization is no longer valid. Reconnect %s.", connection.Provider)
		}
		return connection, "", contract.Errorf(contract.ErrConnectionInactive, "Connection %q is %s.", connection.Name, string(connection.Status))
	}
	if connection.AuthType != models.AuthOAuth2 {
		return connection, connection.CredentialJSON(), nil
	}

	raw := connection.CredentialJSON()
	var credential OAuth2Credential
	if err := json.Unmarshal([]byte(raw), &credential); err != nil {
		return connection, raw, nil
	}
	app, err := s.oauthAppForResolve(ctx, connection.WorkspaceID, connection.Provider)
	if err != nil {
		return connection, "", err
	}
	var auth *contract.OAuth2AuthDefinition
	if provider != nil {
		auth = provider.OAuth2
	}
	if !oauthCredentialExpired(&credential, date.Now(ctx)) {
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

	return s.refreshSingleFlight(ctx, connection, provider, app, &credential)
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

func (s *Service) oauthAppForResolve(ctx context.Context, workspaceID int64, provider string) (*models.OAuthApp, error) {
	app, err := model.Query[models.OAuthApp]().
		Scope(models.OAuthAppForWorkspace(workspaceID)).
		WhereEq("provider", provider).
		First(ctx)
	if err != nil {
		if db.IsNotFound(err) {
			return nil, nil
		}
		return nil, err
	}

	return &app, nil
}

func (s *Service) refreshSingleFlight(ctx context.Context, connection *models.Connection, provider *contract.Provider, app *models.OAuthApp, spent *OAuth2Credential) (*models.Connection, string, error) {
	key := oauthRefreshKey{
		ConnectionID:    connection.ID,
		RefreshToken:    spent.RefreshToken,
		AuthorizationID: spent.OAuthAuthorizationID,
	}
	s.oauthRefreshMu.Lock()
	if s.oauthRefreshes == nil {
		s.oauthRefreshes = make(map[oauthRefreshKey]*oauthRefreshCall)
	}
	if call, ok := s.oauthRefreshes[key]; ok {
		s.oauthRefreshMu.Unlock()
		select {
		case <-call.done:
			return call.connection, call.credentials, call.err
		case <-ctx.Done():
			return connection, "", contract.Errorf(contract.ErrOAuthTokenRefreshFailed, "OAuth token refresh was cancelled.")
		}
	}
	call := &oauthRefreshCall{done: make(chan struct{})}
	s.oauthRefreshes[key] = call
	s.oauthRefreshMu.Unlock()

	refreshedConnection, credentials, err := s.refreshOAuthCredential(ctx, connection, provider, app, spent)

	s.oauthRefreshMu.Lock()
	call.connection, call.credentials, call.err = refreshedConnection, credentials, err
	delete(s.oauthRefreshes, key)
	close(call.done)
	s.oauthRefreshMu.Unlock()

	return refreshedConnection, credentials, err
}

func (s *Service) oauthConnectionByID(ctx context.Context, workspaceID, connectionID int64) (*models.Connection, error) {
	connection, err := model.Query[models.Connection]().
		Scope(models.ConnectionForWorkspace(workspaceID)).
		WhereEq("id", connectionID).
		First(ctx)
	if err != nil {
		return nil, err
	}

	return &connection, nil
}

func (s *Service) refreshOAuthCredential(ctx context.Context, connection *models.Connection, provider *contract.Provider, app *models.OAuthApp, spent *OAuth2Credential) (*models.Connection, string, error) {
	current, err := s.oauthConnectionByID(ctx, connection.WorkspaceID, connection.ID)
	if err != nil {
		if db.IsNotFound(err) {
			return connection, "", contract.Errorf(contract.ErrConnectionNotFound, "Connection %q no longer exists.", connection.Name)
		}
		return connection, "", err
	}
	if current.Status != models.ConnectionActive {
		if current.Status == models.ConnectionReauthRequired && current.AuthType == models.AuthOAuth2 {
			return current, "", contract.Errorf(contract.ErrOAuthReauthRequired, "OAuth authorization is no longer valid. Reconnect %s.", current.Provider)
		}
		return current, "", contract.Errorf(contract.ErrConnectionInactive, "Connection %q is %s.", current.Name, string(current.Status))
	}
	if current.AuthType != models.AuthOAuth2 {
		return current, current.CredentialJSON(), nil
	}
	var currentCredential OAuth2Credential
	if err := json.Unmarshal([]byte(current.CredentialJSON()), &currentCredential); err != nil {
		return current, "", contract.Errorf(contract.ErrOAuthTokenRefreshFailed, "The stored OAuth credential is invalid.")
	}
	if !oauthCredentialExpired(&currentCredential, date.Now(ctx)) {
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

	result, err := requestOAuthToken(ctx, oauthTokenRequest{
		auth:     auth,
		clientID: app.ClientID,
		secret:   app.SecretValue(),
		tokenURL: tokenURL,
		fields:   refreshTokenFields(auth, spent.RefreshToken, spent.RefreshParameters),
		secrets:  []string{spent.RefreshToken, spent.AccessToken, app.SecretValue()},
	})
	if err != nil {
		var tokenError *OAuthTokenError
		if errors.As(err, &tokenError) && tokenError.ProviderCode == "invalid_grant" && (tokenError.Status == 400 || tokenError.Status == 401) {
			applied, rejectErr := connectionStates.reject(ctx, connection)
			if rejectErr != nil {
				return connection, "", rejectErr
			}
			if !applied {
				if fresh, reloadErr := s.oauthConnectionByID(ctx, connection.WorkspaceID, connection.ID); reloadErr == nil &&
					fresh.Status == models.ConnectionActive {
					var freshCredential OAuth2Credential
					if json.Unmarshal([]byte(fresh.CredentialJSON()), &freshCredential) == nil &&
						!oauthCredentialExpired(&freshCredential, date.Now(ctx)) {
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

	return s.persistRefreshedCredential(ctx, connection, app, auth, spent, result)
}

func (s *Service) persistRefreshedCredential(ctx context.Context, connection *models.Connection, app *models.OAuthApp, auth *contract.OAuth2AuthDefinition, spent *OAuth2Credential, result *OAuthTokenResult) (*models.Connection, string, error) {
	current := connection
	now := date.Now(ctx)
	for attempt := 0; attempt < 3; attempt++ {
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
		rows, err := model.Query[models.Connection]().
			Scope(models.ConnectionForWorkspace(current.WorkspaceID)).
			WhereEq("id", current.ID).
			WhereEq("revision", current.Revision).
			WhereEq("auth_type", models.AuthOAuth2).
			WhereIn("status", []string{string(models.ConnectionActive), string(models.ConnectionReauthRequired)}).
			Update(ctx, db.Values{
				"credentials": string(mergedJSON),
				"revision":    current.Revision + 1,
				"status":      models.ConnectionActive,
			})
		if err != nil {
			return current, "", err
		}
		if rows == 1 {
			fresh, err := s.oauthConnectionByID(ctx, current.WorkspaceID, current.ID)
			if err != nil {
				return current, "", err
			}
			enriched, _ := enrichOAuthCredential(fresh.CredentialJSON(), app, auth)

			return fresh, enriched, nil
		}

		reloaded, err := s.oauthConnectionByID(ctx, current.WorkspaceID, current.ID)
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
