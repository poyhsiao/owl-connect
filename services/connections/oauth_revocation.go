package connections

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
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
	headers := map[string]string{
		"accept":     "application/json",
		"user-agent": "Owl Connect",
	}
	var clientIDField, clientSecretField *contract.OAuthFieldName
	if auth.TokenRequestFields != nil {
		clientIDField = auth.TokenRequestFields.ClientID
		clientSecretField = auth.TokenRequestFields.ClientSecret
	}
	if app != nil && app.ClientID != "" {
		if auth.TokenEndpointAuthMethod == "client_secret_basic" {
			credential := url.QueryEscape(app.ClientID) + ":" + url.QueryEscape(app.SecretValue())
			headers["authorization"] = "Basic " + base64.StdEncoding.EncodeToString([]byte(credential))
		} else {
			if name, ok := clientIDField.Resolve("client_id"); ok {
				fields.Set(name, app.ClientID)
			}
			if auth.TokenEndpointAuthMethod == "client_secret_post" && app.SecretValue() != "" {
				if name, ok := clientSecretField.Resolve("client_secret"); ok {
					fields.Set(name, app.SecretValue())
				}
			}
		}
	}

	requestCtx, cancel := context.WithTimeout(ctx, oauthRevocationTimeout)
	defer cancel()
	request, err := http.NewRequestWithContext(requestCtx, http.MethodPost, revocationURL, strings.NewReader(fields.Encode()))
	if err != nil {
		return fmt.Errorf("OAuth token revocation URL is invalid.")
	}
	request.Header.Set("content-type", "application/x-www-form-urlencoded")
	for name, value := range headers {
		request.Header.Set(name, value)
	}
	client := *http.DefaultClient
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	response, err := client.Do(request)
	if err != nil {
		if requestCtx.Err() != nil {
			return fmt.Errorf("OAuth token revocation timed out.")
		}
		return fmt.Errorf("OAuth token revocation failed without an HTTP response.")
	}
	defer response.Body.Close()

	if response.StatusCode >= 200 && response.StatusCode < 300 {
		_, _ = io.Copy(io.Discard, io.LimitReader(response.Body, oauthTokenResponseMaxBytes))

		return nil
	}
	raw, _ := io.ReadAll(io.LimitReader(response.Body, oauthTokenResponseMaxBytes))
	code := ""
	if payload := decodeOAuthJSONObject(raw); payload != nil {
		code = optionalString(payload["error"])
	}
	if code != "" {
		return fmt.Errorf("OAuth token revocation failed (HTTP %d, %s).", response.StatusCode, code)
	}

	return fmt.Errorf("OAuth token revocation failed (HTTP %d).", response.StatusCode)
}
