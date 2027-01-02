package connections

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	"go.laravel.com/date"

	"app/models"
	"app/services/contract"
)

var (
	errOAuthInvalidURL       = errors.New("oauth endpoint url is invalid")
	errOAuthTimeout          = errors.New("oauth endpoint request timed out")
	errOAuthTransport        = errors.New("oauth endpoint request failed without an HTTP response")
	errOAuthReadBody         = errors.New("oauth endpoint response body could not be read")
	errOAuthResponseTooLarge = errors.New("oauth endpoint response exceeds the size limit")
)

var oauthEndpointField = regexp.MustCompile(`\{(\+?)([A-Za-z0-9_]+)\}`)

// oauthHTTPAdapter is the HTTP seam for token-endpoint requests. Production
// uses liveOAuthHTTPAdapter; tests can substitute httptestOAuthHTTPAdapter.
type oauthHTTPAdapter interface {
	Do(*http.Request) (*http.Response, error)
}

// liveOAuthHTTPAdapter is the production adapter. It never follows redirects
// so client credentials are not forwarded to another host.
type liveOAuthHTTPAdapter struct{}

func (liveOAuthHTTPAdapter) Do(request *http.Request) (*http.Response, error) {
	client := *http.DefaultClient
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }

	return client.Do(request)
}

// httptestOAuthHTTPAdapter executes a request directly against an http.Handler
// with httptest.NewRecorder, keeping token-endpoint unit tests socket-free.
type httptestOAuthHTTPAdapter struct {
	handler http.Handler
}

func (a httptestOAuthHTTPAdapter) Do(request *http.Request) (*http.Response, error) {
	recorder := httptest.NewRecorder()
	a.handler.ServeHTTP(recorder, request)
	if err := request.Context().Err(); err != nil {
		return nil, err
	}

	return recorder.Result(), nil
}

// oauthTokenEndpoint owns the provider token-endpoint protocol: client
// authentication, request field mapping, form/JSON encoding, endpoint
// templates, redirect policy, response/error parsing and secret masking.
type oauthTokenEndpoint struct {
	adapter oauthHTTPAdapter
	now     func(context.Context) time.Time
}

func newOAuthTokenEndpoint(adapter oauthHTTPAdapter) *oauthTokenEndpoint {
	return &oauthTokenEndpoint{adapter: adapter, now: date.Now}
}

// resolveOAuthEndpointURL expands {field} and {+field} placeholders from the
// OAuth App's extra fields and requires an https endpoint.
func resolveOAuthEndpointURL(raw string, app *models.OAuthApp) (string, error) {
	var extra map[string]string
	if app != nil {
		extra = app.ExtraFields.V
	}
	var missing string
	resolved := oauthEndpointField.ReplaceAllStringFunc(raw, func(match string) string {
		groups := oauthEndpointField.FindStringSubmatch(match)
		key := groups[2]
		value := strings.TrimSpace(extra[key])
		if value == "" {
			missing = key
			return match
		}
		if groups[1] == "+" {
			return strings.TrimRight(value, "/")
		}
		return url.PathEscape(value)
	})
	if missing != "" {
		return "", contract.Errorf(contract.ErrOAuthClientConfigRequired, "OAuth client field %s is required.", missing)
	}
	parsed, err := url.Parse(resolved)
	if err != nil || parsed.Scheme != "https" || parsed.Host == "" {
		return "", contract.Errorf(contract.ErrInvalidInput, "OAuth endpoint URL must use https.")
	}

	return resolved, nil
}

// ExchangeCode performs an authorization_code grant and normalizes the result.
func (p *oauthTokenEndpoint) ExchangeCode(
	ctx context.Context,
	auth *contract.OAuth2AuthDefinition,
	app *models.OAuthApp,
	tokenURL, code, redirectURI, state, codeVerifier string,
	callbackParams map[string]string,
	timeout time.Duration,
) (*OAuthTokenResult, error) {
	clientID, secret := oauthAppCredentials(app)
	secrets := []string{secret, code, codeVerifier}
	for _, value := range callbackParams {
		secrets = append(secrets, value)
	}
	fields := authorizationCodeTokenFields(auth, code, redirectURI, state, codeVerifier, callbackParams)

	return p.requestToken(ctx, auth, clientID, secret, tokenURL, fields, secrets, auth != nil && auth.TokenRequestFormat == "json", timeout)
}

// Refresh performs a refresh_token grant and normalizes the result.
func (p *oauthTokenEndpoint) Refresh(
	ctx context.Context,
	auth *contract.OAuth2AuthDefinition,
	app *models.OAuthApp,
	tokenURL, refreshToken, accessToken string,
	extra map[string]string,
	timeout time.Duration,
) (*OAuthTokenResult, error) {
	clientID, secret := oauthAppCredentials(app)

	return p.requestToken(ctx, auth, clientID, secret, tokenURL,
		refreshTokenFields(auth, refreshToken, extra),
		[]string{refreshToken, accessToken, secret},
		auth != nil && auth.TokenRequestFormat == "json", timeout)
}

// Revoke performs an RFC 7009 form revocation request.
func (p *oauthTokenEndpoint) Revoke(
	ctx context.Context,
	auth *contract.OAuth2AuthDefinition,
	app *models.OAuthApp,
	revocationURL, token, tokenTypeHint string,
	timeout time.Duration,
) error {
	clientID, secret := oauthAppCredentials(app)
	fields := map[string]string{"token": token, "token_type_hint": tokenTypeHint}
	status, raw, err := p.post(ctx, auth, clientID, secret, revocationURL, fields, false, timeout)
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
	if code := optionalString(decodeOAuthJSONObject(raw)["error"]); code != "" {
		return fmt.Errorf("OAuth token revocation failed (HTTP %d, %s).", status, code)
	}

	return fmt.Errorf("OAuth token revocation failed (HTTP %d).", status)
}

func (p *oauthTokenEndpoint) requestToken(
	ctx context.Context,
	auth *contract.OAuth2AuthDefinition,
	clientID, secret, tokenURL string,
	fields map[string]string,
	secrets []string,
	jsonBody bool,
	timeout time.Duration,
) (*OAuthTokenResult, error) {
	status, raw, err := p.post(ctx, auth, clientID, secret, tokenURL, fields, jsonBody, timeout)
	switch {
	case errors.Is(err, errOAuthInvalidURL):
		return nil, &OAuthTokenError{Message: "OAuth token request URL is invalid."}
	case errors.Is(err, errOAuthTimeout):
		return nil, &OAuthTokenError{Message: "OAuth token request timed out."}
	case errors.Is(err, errOAuthTransport):
		return nil, &OAuthTokenError{Message: "OAuth token request failed without an HTTP response."}
	case errors.Is(err, errOAuthResponseTooLarge):
		return nil, &OAuthTokenError{Status: status, Message: fmt.Sprintf("OAuth token response exceeds %d bytes", oauthTokenResponseMaxBytes)}
	case errors.Is(err, errOAuthReadBody):
		return nil, &OAuthTokenError{Status: status, Message: fmt.Sprintf("OAuth token request failed (HTTP %d, response body could not be read).", status)}
	case err != nil:
		return nil, &OAuthTokenError{Status: status, Message: fmt.Sprintf("OAuth token request failed (HTTP %d).", status)}
	}

	return p.parseTokenResponse(ctx, auth, secrets, status, raw)
}

func oauthCallbackParameters(auth *contract.OAuth2AuthDefinition, query url.Values) map[string]string {
	params := map[string]string{}
	if auth == nil {
		return params
	}
	for _, name := range auth.TokenRequestCallbackParameters {
		if value := strings.TrimSpace(query.Get(name)); value != "" {
			params[name] = value
		}
	}

	return params
}

func oauthAppCredentials(app *models.OAuthApp) (string, string) {
	if app == nil {
		return "", ""
	}
	return app.ClientID, app.SecretValue()
}

func setMappedField(fields map[string]string, field *contract.OAuthFieldName, fallback, value string) {
	if name, ok := field.Resolve(fallback); ok {
		fields[name] = value
	}
}

func setMappedFieldValues(values url.Values, field *contract.OAuthFieldName, fallback, value string) {
	if name, ok := field.Resolve(fallback); ok {
		values.Set(name, value)
	}
}

func authorizationCodeTokenFields(auth *contract.OAuth2AuthDefinition, code, redirectURI, state, codeVerifier string, callbackParams map[string]string) map[string]string {
	fields := map[string]string{}
	var requestFields *contract.OAuthTokenRequestFields
	if auth != nil {
		requestFields = auth.TokenRequestFields
	}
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
	var requestFields *contract.OAuthTokenRequestFields
	if auth != nil {
		requestFields = auth.TokenRequestFields
	}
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

func oauthClientAuthHeaders(auth *contract.OAuth2AuthDefinition, clientID, secret string, fields map[string]string) map[string]string {
	headers := map[string]string{
		"accept":     "application/json",
		"user-agent": "Owl Connect",
	}
	if clientID == "" || auth == nil {
		return headers
	}
	var requestFields *contract.OAuthTokenRequestFields
	var clientIDField, clientSecretField *contract.OAuthFieldName
	if auth.TokenRequestFields != nil {
		requestFields = auth.TokenRequestFields
		clientIDField, clientSecretField = requestFields.ClientID, requestFields.ClientSecret
	}
	switch auth.TokenEndpointAuthMethod {
	case "client_secret_basic":
		credential := url.QueryEscape(clientID) + ":" + url.QueryEscape(secret)
		headers["authorization"] = "Basic " + base64.StdEncoding.EncodeToString([]byte(credential))
	case "client_secret_post":
		setMappedField(fields, clientSecretField, "client_secret", secret)
	}
	if auth.TokenEndpointAuthMethod != "client_secret_basic" || (requestFields != nil && requestFields.ClientID != nil) {
		setMappedField(fields, clientIDField, "client_id", clientID)
	}

	return headers
}

func (p *oauthTokenEndpoint) post(
	ctx context.Context,
	auth *contract.OAuth2AuthDefinition,
	clientID, secret, target string,
	fields map[string]string,
	jsonBody bool,
	timeout time.Duration,
) (int, []byte, error) {
	bodyFields := make(map[string]string, len(fields)+3)
	for key, value := range fields {
		bodyFields[key] = value
	}
	headers := oauthClientAuthHeaders(auth, clientID, secret, bodyFields)

	contentType := "application/x-www-form-urlencoded"
	var body io.Reader
	if jsonBody {
		raw, err := json.Marshal(bodyFields)
		if err != nil {
			return 0, nil, errOAuthInvalidURL
		}
		body = bytes.NewReader(raw)
		contentType = "application/json"
	} else {
		form := url.Values{}
		for key, value := range bodyFields {
			form.Set(key, value)
		}
		body = strings.NewReader(form.Encode())
	}

	requestCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	request, err := http.NewRequestWithContext(requestCtx, http.MethodPost, target, body)
	if err != nil {
		return 0, nil, errOAuthInvalidURL
	}
	request.Header.Set("content-type", contentType)
	for name, value := range headers {
		request.Header.Set(name, value)
	}
	response, err := p.adapter.Do(request)
	if err != nil {
		if requestCtx.Err() != nil {
			return 0, nil, errOAuthTimeout
		}
		return 0, nil, errOAuthTransport
	}
	defer response.Body.Close()

	raw, err := io.ReadAll(io.LimitReader(response.Body, int64(oauthTokenResponseMaxBytes)+1))
	if requestCtx.Err() != nil {
		return response.StatusCode, nil, errOAuthTimeout
	}
	if err != nil {
		return response.StatusCode, nil, fmt.Errorf("%w: %v", errOAuthReadBody, err)
	}
	if len(raw) > oauthTokenResponseMaxBytes {
		return response.StatusCode, nil, fmt.Errorf("%w: %d bytes", errOAuthResponseTooLarge, len(raw))
	}

	return response.StatusCode, raw, nil
}

func (p *oauthTokenEndpoint) parseTokenResponse(ctx context.Context, auth *contract.OAuth2AuthDefinition, secrets []string, status int, raw []byte) (*OAuthTokenResult, error) {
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
		message := redactOAuthSecrets(oauthTokenErrorMessage(rawPayload, payload, envelope, status), secrets...)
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
		expiresAt := p.now(ctx).Add(lifetime)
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
