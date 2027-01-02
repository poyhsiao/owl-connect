package connections

import (
	"context"
	"encoding/json"
	"strings"
	"time"

	"go.laravel.com/db"

	"app/models"
)

const oauthRevocationTimeout = 5 * time.Second

// oauthRevocationOutcome attempts RFC 7009 revocation for a retired OAuth2
// Connection. It returns "", "done", "failed", "unsupported" or "skipped".
func (s *Service) oauthRevocationOutcome(ctx context.Context, connection *models.Connection) string {
	if connection == nil || connection.AuthType != models.AuthOAuth2 {
		return ""
	}
	if s.Providers == nil {
		return "unsupported"
	}
	provider, ok := s.Providers.Provider(connection.Provider)
	if !ok || provider.OAuth2 == nil || strings.TrimSpace(provider.OAuth2.RevocationURL) == "" {
		return "unsupported"
	}
	auth := provider.OAuth2

	var credential OAuth2Credential
	if err := json.Unmarshal([]byte(connection.CredentialJSON()), &credential); err != nil {
		return "skipped"
	}
	token := credential.RefreshToken
	tokenTypeHint := "refresh_token"
	if token == "" {
		token = credential.AccessToken
		tokenTypeHint = "access_token"
	}
	if token == "" {
		return "skipped"
	}

	app, err := oauthAppForWorkspace(ctx, connection.WorkspaceID, oauthAppSelector{Provider: connection.Provider})
	if db.IsNotFound(err) {
		app = nil
	} else if err != nil {
		return "failed"
	}
	revocationURL, err := resolveOAuthEndpointURL(auth.RevocationURL, app)
	if err != nil {
		return "failed"
	}
	if err := s.oauthEndpoint.Revoke(ctx, auth, app, revocationURL, token, tokenTypeHint, oauthRevocationTimeout); err != nil {
		return "failed"
	}

	return "done"
}
