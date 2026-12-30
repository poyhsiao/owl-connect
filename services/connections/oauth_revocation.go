package connections

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"time"

	"app/models"
	"app/services/contract"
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

	app, err := s.oauthAppForResolve(ctx, connection.WorkspaceID, connection.Provider)
	if err != nil {
		return "failed"
	}
	revocationURL, err := resolveOAuthEndpointURL(auth.RevocationURL, app)
	if err != nil {
		return "failed"
	}
	if err := requestOAuthTokenRevocation(ctx, auth, app, revocationURL, token, tokenTypeHint); err != nil {
		return "failed"
	}

	return "done"
}

func requestOAuthTokenRevocation(ctx context.Context, auth *contract.OAuth2AuthDefinition, app *models.OAuthApp, revocationURL, token, tokenTypeHint string) error {
	fields := url.Values{
		"token":           {token},
		"token_type_hint": {tokenTypeHint},
	}
	form := make(map[string]string, len(fields))
	for key, values := range fields {
		if len(values) > 0 {
			form[key] = values[0]
		}
	}
	clientID, secret := "", ""
	if app != nil && app.ClientID != "" {
		clientID, secret = app.ClientID, app.SecretValue()
		if auth.TokenEndpointAuthMethod != "client_secret_basic" {
			var clientIDField *contract.OAuthFieldName
			if auth.TokenRequestFields != nil {
				clientIDField = auth.TokenRequestFields.ClientID
			}
			if name, ok := clientIDField.Resolve("client_id"); ok {
				form[name] = clientID
			}
		}
	}

	status, raw, err := doOAuthEndpointRequest(
		ctx, revocationURL, auth, clientID, secret, form,
		false, oauthRevocationTimeout, oauthTokenResponseMaxBytes,
	)
	switch {
	case errors.Is(err, errOAuthInvalidURL):
		return fmt.Errorf("OAuth token revocation URL is invalid.")
	case errors.Is(err, errOAuthTimeout):
		return fmt.Errorf("OAuth token revocation timed out.")
	case errors.Is(err, errOAuthTransport):
		return fmt.Errorf("OAuth token revocation failed without an HTTP response.")
	case errors.Is(err, errOAuthReadBody):
		return fmt.Errorf("OAuth token revocation failed (HTTP %d, response body could not be read).", status)
	case err != nil:
		return fmt.Errorf("OAuth token revocation failed (HTTP %d).", status)
	}
	if status >= 200 && status < 300 {
		return nil
	}
	code := ""
	if payload := decodeOAuthJSONObject(raw); payload != nil {
		code = optionalString(payload["error"])
	}
	if code != "" {
		return fmt.Errorf("OAuth token revocation failed (HTTP %d, %s).", status, code)
	}

	return fmt.Errorf("OAuth token revocation failed (HTTP %d).", status)
}
