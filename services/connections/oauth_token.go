package connections

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"go.laravel.com/date"

	"app/models"
	"app/services/contract"
)

const (
	oauthTokenResponseMaxBytes = 1024 * 1024
	oauthTokenRequestTimeout   = 30 * time.Second
	// maxExpiresInSeconds rejects lifetimes that would overflow a time.Duration.
	maxExpiresInSeconds = 100 * 365 * 24 * 60 * 60
)

// OAuth2Credential is the encrypted credential payload of an OAuth2
// Connection (ADR-0005/#293). Runtime resolution adds the OAuth App client
// fields before handing it to a provider executor.
type OAuth2Credential struct {
	AuthType             string            `json:"authType"`
	AccessToken          string            `json:"accessToken"`
	RefreshToken         string            `json:"refreshToken,omitempty"`
	TokenType            string            `json:"tokenType"`
	ExpiresAt            string            `json:"expiresAt,omitempty"`
	ExpiresIn            int64             `json:"expiresIn,omitempty"`
	Scopes               []string          `json:"scopes,omitempty"`
	OAuthAuthorizationID string            `json:"oauthAuthorizationId"`
	OAuthAppID           int64             `json:"oauthAppId"`
	RefreshParameters    map[string]string `json:"oauthRefreshParameters,omitempty"`
}

// OAuthTokenResult is a normalized provider token response.
type OAuthTokenResult struct {
	AccessToken  string
	RefreshToken string
	TokenType    string
	ExpiresAt    *time.Time
	ExpiresIn    int64
	Scopes       []string
}

// OAuthTokenError is a provider token endpoint failure. Message is safe to
// persist or log: response bodies and request secrets are never included.
type OAuthTokenError struct {
	Status       int
	ProviderCode string
	Message      string
}

func (e *OAuthTokenError) Error() string { return e.Message }

type oauthTokenRequest struct {
	auth     *contract.OAuth2AuthDefinition
	clientID string
	secret   string
	tokenURL string
	fields   map[string]string
	secrets  []string
}

func exchangeOAuthAuthorizationCode(ctx context.Context, auth *contract.OAuth2AuthDefinition, app *models.OAuthApp, tokenURL, code, redirectURI, state, codeVerifier string, callbackParams map[string]string) (*OAuthTokenResult, error) {
	fields := authorizationCodeTokenFields(auth, code, redirectURI, state, codeVerifier, callbackParams)
	secrets := []string{app.SecretValue(), code, codeVerifier}
	for _, value := range callbackParams {
		secrets = append(secrets, value)
	}

	return requestOAuthToken(ctx, oauthTokenRequest{
		auth:     auth,
		clientID: app.ClientID,
		secret:   app.SecretValue(),
		tokenURL: tokenURL,
		fields:   fields,
		secrets:  secrets,
	})
}

func requestOAuthToken(ctx context.Context, input oauthTokenRequest) (*OAuthTokenResult, error) {
	auth := input.auth
	fields := make(map[string]string, len(input.fields)+3)
	for key, value := range input.fields {
		fields[key] = value
	}

	requestFields := auth.TokenRequestFields
	var clientIDField, clientSecretField *contract.OAuthFieldName
	if requestFields != nil {
		clientIDField = requestFields.ClientID
		clientSecretField = requestFields.ClientSecret
	}
	if auth.TokenEndpointAuthMethod != "client_secret_basic" || (requestFields != nil && requestFields.ClientID != nil) {
		if name, ok := clientIDField.Resolve("client_id"); ok {
			fields[name] = input.clientID
		}
	}

	headers := map[string]string{
		"accept":     "application/json",
		"user-agent": "Owl Connect",
	}
	contentType := "application/x-www-form-urlencoded"
	var body io.Reader
	switch auth.TokenEndpointAuthMethod {
	case "client_secret_basic":
		credential := url.QueryEscape(input.clientID) + ":" + url.QueryEscape(input.secret)
		headers["authorization"] = "Basic " + base64.StdEncoding.EncodeToString([]byte(credential))
	case "client_secret_post":
		if name, ok := clientSecretField.Resolve("client_secret"); ok {
			fields[name] = input.secret
		}
	}

	if auth.TokenRequestFormat == "json" {
		raw, err := json.Marshal(fields)
		if err != nil {
			return nil, contract.Errorf(contract.ErrOAuthTokenExchangeFailed, "OAuth token request fields are not JSON serializable.")
		}
		body = bytes.NewReader(raw)
		contentType = "application/json"
	} else {
		form := url.Values{}
		for key, value := range fields {
			form.Set(key, value)
		}
		body = strings.NewReader(form.Encode())
	}

	requestCtx, cancel := context.WithTimeout(ctx, oauthTokenRequestTimeout)
	defer cancel()
	request, err := http.NewRequestWithContext(requestCtx, http.MethodPost, input.tokenURL, body)
	if err != nil {
		return nil, &OAuthTokenError{Message: "OAuth token request URL is invalid."}
	}
	request.Header.Set("content-type", contentType)
	for name, value := range headers {
		request.Header.Set(name, value)
	}

	client := *http.DefaultClient
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	response, err := client.Do(request)
	if err != nil {
		if requestCtx.Err() != nil {
			return nil, &OAuthTokenError{Message: "OAuth token request timed out."}
		}

		return nil, &OAuthTokenError{Message: "OAuth token request failed without an HTTP response."}
	}
	defer response.Body.Close()

	raw, err := io.ReadAll(io.LimitReader(response.Body, oauthTokenResponseMaxBytes+1))
	if err != nil {
		return nil, &OAuthTokenError{Status: response.StatusCode, Message: fmt.Sprintf("OAuth token request failed (HTTP %d, response body could not be read).", response.StatusCode)}
	}
	if len(raw) > oauthTokenResponseMaxBytes {
		return nil, &OAuthTokenError{Status: response.StatusCode, Message: fmt.Sprintf("OAuth token response exceeds %d bytes", oauthTokenResponseMaxBytes)}
	}

	return parseOAuthTokenResponse(ctx, auth, input, response.StatusCode, raw)
}

func authorizationCodeTokenFields(auth *contract.OAuth2AuthDefinition, code, redirectURI, state, codeVerifier string, callbackParams map[string]string) map[string]string {
	fields := map[string]string{}
	requestFields := auth.TokenRequestFields
	var nested *contract.OAuthAuthorizationCodeFields
	var grantType, codeField, redirectField, stateField *contract.OAuthFieldName
	if requestFields != nil {
		grantType, codeField, redirectField = requestFields.GrantType, requestFields.Code, requestFields.RedirectURI
		nested = requestFields.AuthorizationCode
	}
	if nested != nil {
		if nested.GrantType != nil {
			grantType = nested.GrantType
		}
		if nested.Code != nil {
			codeField = nested.Code
		}
		if nested.RedirectURI != nil {
			redirectField = nested.RedirectURI
		}
		stateField = nested.State
	}
	setMappedField(fields, grantType, "grant_type", "authorization_code")
	setMappedField(fields, codeField, "code", code)
	setMappedField(fields, redirectField, "redirect_uri", redirectURI)
	if stateField != nil {
		setMappedField(fields, stateField, "state", state)
	}
	for name, value := range callbackParams {
		fields[name] = value
	}
	if codeVerifier != "" {
		fields["code_verifier"] = codeVerifier
	}

	return fields
}

func refreshTokenFields(auth *contract.OAuth2AuthDefinition, refreshToken string, extra map[string]string) map[string]string {
	fields := map[string]string{}
	requestFields := auth.TokenRequestFields
	var nested *contract.OAuthRefreshTokenRequestFields
	var grantType, refreshField *contract.OAuthFieldName
	if requestFields != nil {
		grantType, refreshField = requestFields.GrantType, requestFields.RefreshToken
		nested = requestFields.Refresh
	}
	if nested != nil {
		if nested.GrantType != nil {
			grantType = nested.GrantType
		}
		if nested.RefreshToken != nil {
			refreshField = nested.RefreshToken
		}
	}
	setMappedField(fields, grantType, "grant_type", "refresh_token")
	setMappedField(fields, refreshField, "refresh_token", refreshToken)
	for name, value := range extra {
		fields[name] = value
	}

	return fields
}

func setMappedField(fields map[string]string, field *contract.OAuthFieldName, fallback, value string) {
	if name, ok := field.Resolve(fallback); ok {
		fields[name] = value
	}
}

func parseOAuthTokenResponse(ctx context.Context, auth *contract.OAuth2AuthDefinition, input oauthTokenRequest, status int, raw []byte) (*OAuthTokenResult, error) {
	rawPayload := decodeOAuthJSONObject(raw)
	payload := rawPayload
	envelope := auth.TokenResponseEnvelope
	if envelope != nil {
		if nested, ok := rawPayload[envelope.DataField].(map[string]any); ok {
			payload = nested
		} else {
			payload = map[string]any{}
		}
	}

	success := status >= 200 && status < 300
	if envelope != nil && envelope.CodeField != "" {
		want := 0
		if envelope.SuccessCode != nil {
			want = *envelope.SuccessCode
		}
		if !oauthCodeMatches(rawPayload[envelope.CodeField], want) {
			success = false
		}
	}
	if !success {
		message := oauthTokenErrorMessage(rawPayload, payload, envelope, status)
		message = redactOAuthSecrets(message, input.secrets...)
		providerCode, _ := payload["error"].(string)
		if providerCode == "" {
			providerCode, _ = rawPayload["error"].(string)
		}

		return nil, &OAuthTokenError{Status: status, ProviderCode: providerCode, Message: message}
	}

	accessToken := firstString(payload["access_token"], payload["token"])
	if accessToken == "" {
		return nil, &OAuthTokenError{Status: status, Message: "OAuth token response is missing access_token."}
	}
	tokenType := firstString(payload["token_type"])
	if tokenType == "" {
		tokenType = "Bearer"
	}
	result := &OAuthTokenResult{
		AccessToken:  accessToken,
		RefreshToken: firstString(payload["refresh_token"]),
		TokenType:    tokenType,
		Scopes:       parseOAuthScopes(firstString(payload["scope"])),
	}
	if lifetime, ok := parseExpiresIn(payload["expires_in"]); ok {
		expiresAt := date.Now(ctx).Add(lifetime)
		result.ExpiresAt = &expiresAt
		result.ExpiresIn = int64(lifetime / time.Second)
	}

	return result, nil
}

func decodeOAuthJSONObject(raw []byte) map[string]any {
	if len(bytes.TrimSpace(raw)) == 0 {
		return map[string]any{}
	}
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	var payload map[string]any
	if err := decoder.Decode(&payload); err != nil || payload == nil {
		return map[string]any{}
	}

	return payload
}

func oauthCodeMatches(value any, want int) bool {
	switch typed := value.(type) {
	case json.Number:
		parsed, err := typed.Int64()
		return err == nil && parsed == int64(want)
	case float64:
		return typed == float64(want)
	case int:
		return typed == want
	case int64:
		return typed == int64(want)
	default:
		return false
	}
}

func oauthTokenErrorMessage(raw, payload map[string]any, envelope *contract.OAuthTokenResponseEnvelope, status int) string {
	for _, value := range []any{
		raw["error_description"],
		payload["error_description"],
	} {
		if text := optionalString(value); text != "" {
			return text
		}
	}
	if envelope != nil && envelope.MessageField != "" {
		if text := optionalString(raw[envelope.MessageField]); text != "" {
			return text
		}
	}
	for _, value := range []any{raw["error"], payload["error"]} {
		if text := optionalString(value); text != "" {
			return text
		}
	}
	if status != 0 {
		return fmt.Sprintf("OAuth token request failed (HTTP %d).", status)
	}

	return "OAuth token request failed."
}

func firstString(values ...any) string {
	for _, value := range values {
		switch typed := value.(type) {
		case string:
			if trimmed := strings.TrimSpace(typed); trimmed != "" {
				return trimmed
			}
		case json.Number:
			if text := strings.TrimSpace(typed.String()); text != "" {
				return text
			}
		}
	}

	return ""
}

func optionalString(value any) string {
	text, _ := value.(string)
	return strings.TrimSpace(text)
}

func parseOAuthScopes(raw string) []string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil
	}
	parts := strings.FieldsFunc(raw, func(r rune) bool { return r == ',' || r == ' ' || r == '\t' || r == '\n' || r == '\r' })
	scopes := make([]string, 0, len(parts))
	seen := map[string]bool{}
	for _, part := range parts {
		if part == "" || seen[part] {
			continue
		}
		seen[part] = true
		scopes = append(scopes, part)
	}

	return scopes
}

func parseExpiresIn(value any) (time.Duration, bool) {
	var seconds float64
	switch typed := value.(type) {
	case float64:
		seconds = typed
	case json.Number:
		parsed, err := typed.Float64()
		if err != nil {
			return 0, false
		}
		seconds = parsed
	case string:
		parsed, err := strconv.ParseFloat(strings.TrimSpace(typed), 64)
		if err != nil {
			return 0, false
		}
		seconds = parsed
	default:
		return 0, false
	}
	if math.IsNaN(seconds) || math.IsInf(seconds, 0) || seconds <= 0 || seconds > maxExpiresInSeconds {
		return 0, false
	}

	return time.Duration(seconds * float64(time.Second)), true
}

func redactOAuthSecrets(message string, secrets ...string) string {
	for _, secret := range secrets {
		if secret == "" {
			continue
		}
		message = strings.ReplaceAll(message, secret, "[redacted]")
	}

	return message
}
