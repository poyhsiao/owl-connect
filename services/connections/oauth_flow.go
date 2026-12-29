package connections

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/url"
	"regexp"
	"strings"
	"time"

	"github.com/google/uuid"
	"go.laravel.com/db"
	"go.laravel.com/model"

	"app/models"
	"app/services/contract"
)

const oauthConnectionRequestTTL = 15 * time.Minute

var connectionNamePattern = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_-]{0,63}$`)
var oauthEndpointField = regexp.MustCompile(`\{(\+?)([A-Za-z0-9_]+)\}`)

// StartOAuthInput starts a local OAuth2 connection authorization.
type StartOAuthInput struct {
	WorkspaceID          int64
	Provider             string
	Name                 string
	ReturnURI            *string
	AuthorizationOptions []string
}

// OAuthAuthorizationStart is the provider redirect a started authorization returns.
type OAuthAuthorizationStart struct {
	AuthorizationURL string
	State            string
	FlowSecret       string
	Request          *models.ConnectionRequest
}

// OAuthCallbackResult is what a completed callback produced. ReturnURI is the
// stored local return path (empty when the caller should use the default).
type OAuthCallbackResult struct {
	Connection *models.Connection
	Request    *models.ConnectionRequest
	ReturnURI  string
}

// StartOAuthAuthorization creates a pending local OAuth2 Connection Request
// and state, and builds the provider authorization redirect.
func (s *Service) StartOAuthAuthorization(ctx context.Context, input StartOAuthInput) (*OAuthAuthorizationStart, error) {
	if s.Providers == nil {
		return nil, contract.Errorf(contract.ErrServiceNotFound, "No providers are available.")
	}
	provider, ok := s.Providers.Provider(strings.TrimSpace(input.Provider))
	if !ok || provider.OAuth2 == nil {
		return nil, contract.Errorf(contract.ErrInvalidInput, "Provider %s does not support OAuth2.", input.Provider)
	}
	auth := provider.OAuth2
	connectionName, err := normalizeConnectionName(input.Name)
	if err != nil {
		return nil, err
	}
	app, err := s.oauthAppForService(ctx, input.WorkspaceID, provider.Service)
	if err != nil {
		return nil, err
	}
	if len(oauthMissingFields(auth, app)) > 0 {
		return nil, contract.Errorf(contract.ErrOAuthClientConfigRequired, "Configure an OAuth App for %s first.", provider.Service)
	}

	var configuredScopes []string
	if len(app.Scopes.V) > 0 {
		configuredScopes = append([]string{}, app.Scopes.V...)
	}
	scopes, err := resolveAuthorizationScopes(auth, input.AuthorizationOptions, configuredScopes)
	if err != nil {
		return nil, err
	}
	redirectURI := oauthExpectedRedirectURI(ctx, app)

	pkceVerifier := ""
	if auth.PKCE != nil {
		pkceVerifier, err = generateOAuthPKCEVerifier()
		if err != nil {
			return nil, err
		}
	}

	flowSecret, err := generateOAuthFlowSecret()
	if err != nil {
		return nil, err
	}
	state := uuid.NewString()
	authorizationURL, err := buildOAuthAuthorizationURL(auth, app, state, redirectURI, pkceVerifier, scopes)
	if err != nil {
		return nil, err
	}
	generation, err := s.oauthRetirementGeneration(ctx, input.WorkspaceID, provider.Service, connectionName)
	if err != nil {
		return nil, err
	}

	var request *models.ConnectionRequest
	err = db.Transaction(ctx, func(ctx context.Context) error {
		created, err := s.StartRequest(ctx, RequestInput{
			WorkspaceID: input.WorkspaceID,
			Provider:    provider.Service,
			Name:        connectionName,
			Kind:        models.ConnectionRequestLocal,
			AuthType:    models.AuthOAuth2,
			State:       state,
			ReturnURI:   input.ReturnURI,
			TTL:         oauthConnectionRequestTTL,
		})
		if err != nil {
			return err
		}
		request = created

		oauthState := &models.OAuthState{
			ID:                     state,
			WorkspaceID:            input.WorkspaceID,
			Provider:               provider.Service,
			ConnectionName:         connectionName,
			OAuthAppID:             app.ID,
			FlowSecretHash:         hashOAuthFlowSecret(flowSecret),
			RedirectURI:            redirectURI,
			RequestedScopes:        db.JSON[[]string]{V: scopes},
			ConnectionRequestState: state,
			RetirementGeneration:   generation,
			ExpiresAt:              created.ExpiresAt,
		}
		if pkceVerifier != "" {
			oauthState.SetPKCEVerifier(pkceVerifier)
		}
		return model.Create(ctx, oauthState)
	})
	if err != nil {
		return nil, err
	}

	return &OAuthAuthorizationStart{AuthorizationURL: authorizationURL, State: state, FlowSecret: flowSecret, Request: request}, nil
}

// CompleteOAuthCallback consumes the single-use state, exchanges the code,
// validates the credential and creates or rotates the Connection.
func (s *Service) CompleteOAuthCallback(ctx context.Context, state, flowSecret string, query url.Values) (*OAuthCallbackResult, error) {
	state = strings.TrimSpace(state)
	if state == "" || len(state) > 64 {
		return nil, contract.Errorf(contract.ErrInvalidOAuthState, "OAuth state is missing or expired.")
	}
	oauthState, err := takeOAuthState(ctx, state, flowSecret, time.Now())
	if err != nil {
		return nil, err
	}
	request, err := requestTransitions.findForWorkspace(ctx, oauthState.WorkspaceID, oauthState.ConnectionRequestState)
	if err != nil || request.Status != models.ConnectionRequestInitiated || request.AuthType != models.AuthOAuth2 {
		return nil, contract.Errorf(contract.ErrInvalidOAuthState, "OAuth state is missing or expired.")
	}
	result := &OAuthCallbackResult{Request: request, ReturnURI: ptrValue(request.ReturnURI)}

	if providerError := strings.TrimSpace(query.Get("error")); providerError != "" {
		message := "OAuth connection failed."
		if providerError == "access_denied" {
			message = "Authorization was denied."
		} else if description := strings.TrimSpace(query.Get("error_description")); description != "" {
			message = redactOAuthSecrets(description, query.Get("code"), state)
		}
		s.failOAuthRequest(ctx, request, providerError, message)

		return result, &contract.RuntimeError{Code: providerError, Status: 400, Message: message}
	}

	if s.Providers == nil {
		s.failOAuthRequest(ctx, request, contract.ErrOAuthClientConfigRequired.Code, "Configure an OAuth App before connecting.")
		return result, contract.Errorf(contract.ErrOAuthClientConfigRequired, "Configure an OAuth App for %s first.", oauthState.Provider)
	}
	provider, ok := s.Providers.Provider(oauthState.Provider)
	if !ok || provider.OAuth2 == nil {
		s.failOAuthRequest(ctx, request, contract.ErrOAuthClientConfigRequired.Code, "The provider no longer supports OAuth2.")
		return result, contract.Errorf(contract.ErrOAuthClientConfigRequired, "The provider %s no longer supports OAuth2.", oauthState.Provider)
	}
	auth := provider.OAuth2
	app, err := s.oauthAppByID(ctx, oauthState.WorkspaceID, oauthState.OAuthAppID)
	if err != nil {
		s.failOAuthRequest(ctx, request, contract.ErrOAuthClientConfigRequired.Code, "Configure an OAuth App before connecting.")
		return result, contract.Errorf(contract.ErrOAuthClientConfigRequired, "Configure an OAuth App for %s first.", provider.Service)
	}

	code := strings.TrimSpace(query.Get("code"))
	if code == "" {
		message := "The authorization code is missing."
		s.failOAuthRequest(ctx, request, contract.ErrOAuthTokenExchangeFailed.Code, message)
		return result, contract.Errorf(contract.ErrOAuthTokenExchangeFailed, "%s", message)
	}
	tokenURL, err := resolveOAuthEndpointURL(auth.TokenURL, app)
	if err != nil {
		message := "OAuth token endpoint is invalid."
		s.failOAuthRequest(ctx, request, contract.ErrOAuthTokenExchangeFailed.Code, message)
		return result, contract.Errorf(contract.ErrOAuthTokenExchangeFailed, "%s", message)
	}
	callbackParams := oauthCallbackParameters(auth, query)
	verifier := oauthState.PKCEVerifierValue()
	tokenResult, err := exchangeOAuthAuthorizationCode(ctx, auth, app, tokenURL, code, oauthState.RedirectURI, oauthState.ID, verifier, callbackParams)
	if err != nil {
		message := "OAuth token exchange failed."
		var tokenError *OAuthTokenError
		if errors.As(err, &tokenError) && tokenError.Message != "" {
			message = tokenError.Message
		}
		s.failOAuthRequest(ctx, request, contract.ErrOAuthTokenExchangeFailed.Code, message)
		return result, contract.Errorf(contract.ErrOAuthTokenExchangeFailed, "%s", message)
	}

	grantedScopes := tokenResult.Scopes
	if len(grantedScopes) == 0 {
		grantedScopes = append([]string{}, oauthState.RequestedScopes.V...)
	}
	if missing := missingRequiredOAuthScopes(auth, grantedScopes); len(missing) > 0 {
		message := "The provider did not grant required OAuth scopes."
		s.failOAuthRequest(ctx, request, contract.ErrScopeMissing.Code, message)
		return result, contract.Errorf(contract.ErrScopeMissing, "%s", message)
	}

	credential := OAuth2Credential{
		AuthType:             "oauth2",
		AccessToken:          tokenResult.AccessToken,
		RefreshToken:         tokenResult.RefreshToken,
		TokenType:            tokenResult.TokenType,
		Scopes:               grantedScopes,
		OAuthAuthorizationID: oauthState.ID,
		OAuthAppID:           app.ID,
	}
	if tokenResult.ExpiresAt != nil {
		credential.ExpiresAt = tokenResult.ExpiresAt.UTC().Format(time.RFC3339)
		credential.ExpiresIn = tokenResult.ExpiresIn
	}
	if len(callbackParams) > 0 {
		credential.RefreshParameters = callbackParams
	}
	credentialJSON, err := json.Marshal(credential)
	if err != nil {
		return result, err
	}

	identity, err := s.validateCredential(ctx, provider.Service, string(credentialJSON))
	if err != nil {
		code := "provider_error"
		message := "OAuth connection failed."
		var runtimeError *contract.RuntimeError
		if errors.As(err, &runtimeError) {
			code, message = runtimeError.Code, runtimeError.Message
		}
		s.failOAuthRequest(ctx, request, code, message)
		return result, credentialError(err)
	}

	var connection *models.Connection
	err = db.Transaction(ctx, func(ctx context.Context) error {
		generation, err := s.oauthRetirementGeneration(ctx, oauthState.WorkspaceID, oauthState.Provider, oauthState.ConnectionName)
		if err != nil {
			return err
		}
		if generation != oauthState.RetirementGeneration {
			return contract.Errorf(contract.ErrConnectionRetired, "The connection was retired during authorization.")
		}

		existing, err := model.Query[models.Connection]().
			Scope(models.ConnectionForWorkspace(oauthState.WorkspaceID)).
			WhereEq("provider", oauthState.Provider).
			WhereEq("name", oauthState.ConnectionName).
			First(ctx)
		transition := connectionTransition{
			kind:        connectionWrite,
			workspaceID: oauthState.WorkspaceID,
			provider:    oauthState.Provider,
			name:        oauthState.ConnectionName,
			credential:  string(credentialJSON),
			identity:    &identity,
			authType:    models.AuthOAuth2,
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
			if errors.Is(err, ErrConnectionRetired) {
				return contract.Errorf(contract.ErrConnectionRetired, "The connection was retired during authorization.")
			}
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
		code := "provider_error"
		message := "OAuth connection failed."
		var runtimeError *contract.RuntimeError
		if errors.As(err, &runtimeError) {
			code, message = runtimeError.Code, runtimeError.Message
		}
		s.failOAuthRequest(ctx, request, code, message)
		return result, err
	}

	result.Connection = connection

	return result, nil
}

func (s *Service) oauthAppForService(ctx context.Context, workspaceID int64, provider string) (*models.OAuthApp, error) {
	app, err := model.Query[models.OAuthApp]().
		Scope(models.OAuthAppForWorkspace(workspaceID)).
		WhereEq("provider", provider).
		First(ctx)
	if err != nil {
		if db.IsNotFound(err) {
			return nil, contract.Errorf(contract.ErrOAuthClientConfigRequired, "Configure an OAuth App for %s first.", provider)
		}
		return nil, err
	}

	return &app, nil
}

func (s *Service) oauthAppByID(ctx context.Context, workspaceID, appID int64) (*models.OAuthApp, error) {
	app, err := model.Query[models.OAuthApp]().
		Scope(models.OAuthAppForWorkspace(workspaceID)).
		WhereEq("id", appID).
		First(ctx)
	if err != nil {
		if db.IsNotFound(err) {
			return nil, contract.Errorf(contract.ErrOAuthClientConfigRequired, "Configure an OAuth App first.")
		}
		return nil, err
	}

	return &app, nil
}

func (s *Service) oauthRetirementGeneration(ctx context.Context, workspaceID int64, provider, name string) (int64, error) {
	row, err := model.Query[models.ConnectionRetirement]().
		Scope(models.ConnectionRetirementForWorkspace(workspaceID)).
		WhereEq("provider", provider).
		WhereEq("name", name).
		First(ctx)
	if err != nil {
		if db.IsNotFound(err) {
			return 0, nil
		}
		return 0, err
	}

	return row.Generation, nil
}

func takeOAuthState(ctx context.Context, state, flowSecret string, now time.Time) (*models.OAuthState, error) {
	var oauthState models.OAuthState
	// The opaque state plus the browser-bound flow secret are the capability; an
	// atomic DELETE RETURNING makes single-use consumption race-free and a wrong
	// secret leaves the state available to the initiating browser.
	err := db.From(ctx).SelectOneInto(ctx, &oauthState,
		`delete from oauth_states where state = ? and flow_secret_hash = ? and expires_at > ? returning *`,
		state, hashOAuthFlowSecret(flowSecret), now)
	if err != nil {
		if db.IsNotFound(err) {
			return nil, contract.Errorf(contract.ErrInvalidOAuthState, "OAuth state is missing or expired.")
		}
		return nil, err
	}

	return &oauthState, nil
}

func (s *Service) failOAuthRequest(ctx context.Context, request *models.ConnectionRequest, code, message string) {
	_, _ = requestTransitions.failHosted(ctx, request, "", code, message)
}

func normalizeConnectionName(value string) (string, error) {
	name := strings.TrimSpace(value)
	if name == "" {
		name = "default"
	}
	if !connectionNamePattern.MatchString(name) {
		return "", contract.Errorf(contract.ErrInvalidConnectionName, "The connection name must start with a letter or digit, contain only letters, digits, underscores or hyphens, and be at most 64 characters.")
	}

	return name, nil
}

func resolveAuthorizationScopes(auth *contract.OAuth2AuthDefinition, optionIDs []string, configured []string) ([]string, error) {
	if len(auth.AuthorizationOptions) == 0 {
		if len(optionIDs) > 0 {
			return nil, contract.Errorf(contract.ErrInvalidInput, "This provider does not declare authorization options.")
		}
		if configured != nil {
			return configured, nil
		}
		return append([]string{}, auth.Scopes...), nil
	}
	byID := make(map[string]contract.OAuthAuthorizationOption, len(auth.AuthorizationOptions))
	for _, option := range auth.AuthorizationOptions {
		byID[option.ID] = option
	}
	selected := map[string]bool{}
	switch {
	case optionIDs != nil:
		for _, id := range optionIDs {
			if _, ok := byID[id]; !ok {
				return nil, contract.Errorf(contract.ErrInvalidInput, "Unknown OAuth authorization option: %s.", id)
			}
			selected[id] = true
		}
	case configured != nil:
		for _, scope := range configured {
			if _, ok := byID[scope]; ok {
				selected[scope] = true
			}
		}
	default:
		for _, option := range auth.AuthorizationOptions {
			if option.Required || option.DefaultSelected {
				selected[option.ID] = true
			}
		}
	}
	for _, option := range auth.AuthorizationOptions {
		if option.Required {
			selected[option.ID] = true
		}
	}
	for changed := true; changed; {
		changed = false
		for id := range selected {
			for _, required := range byID[id].Requires {
				if _, ok := byID[required]; ok && !selected[required] {
					selected[required] = true
					changed = true
				}
			}
		}
	}
	scopes := make([]string, 0, len(selected)+len(configured))
	for _, option := range auth.AuthorizationOptions {
		if selected[option.ID] {
			scopes = append(scopes, option.ID)
		}
	}
	if optionIDs == nil && configured != nil {
		for _, scope := range configured {
			if _, isOption := byID[scope]; isOption {
				continue
			}
			found := false
			for _, existing := range scopes {
				if existing == scope {
					found = true
					break
				}
			}
			if !found {
				scopes = append(scopes, scope)
			}
		}
	}

	return scopes, nil
}

func missingRequiredOAuthScopes(auth *contract.OAuth2AuthDefinition, granted []string) []string {
	if len(auth.AuthorizationOptions) == 0 {
		return nil
	}
	grantedSet := make(map[string]bool, len(granted))
	for _, scope := range granted {
		grantedSet[scope] = true
	}
	missing := []string{}
	for _, option := range auth.AuthorizationOptions {
		if option.Required && !grantedSet[option.ID] {
			missing = append(missing, option.ID)
		}
	}

	return missing
}

func oauthCallbackParameters(auth *contract.OAuth2AuthDefinition, query url.Values) map[string]string {
	params := map[string]string{}
	for _, name := range auth.TokenRequestCallbackParameters {
		if value := strings.TrimSpace(query.Get(name)); value != "" {
			params[name] = value
		}
	}

	return params
}

func buildOAuthAuthorizationURL(auth *contract.OAuth2AuthDefinition, app *models.OAuthApp, state, redirectURI, pkceVerifier string, scopes []string) (string, error) {
	endpoint, err := resolveOAuthEndpointURL(auth.AuthorizationURL, app)
	if err != nil {
		return "", err
	}
	parsed, err := url.Parse(endpoint)
	if err != nil || parsed.Scheme == "" || parsed.Host == "" {
		return "", contract.Errorf(contract.ErrInvalidInput, "OAuth authorization endpoint is invalid.")
	}
	query := parsed.Query()
	for key, value := range auth.AuthorizationParams {
		query.Set(key, value)
	}
	var clientIDField, redirectField, responseTypeField, stateField, scopeField *contract.OAuthFieldName
	if fields := auth.AuthorizationRequestFields; fields != nil {
		clientIDField, redirectField = fields.ClientID, fields.RedirectURI
		responseTypeField, stateField, scopeField = fields.ResponseType, fields.State, fields.Scope
	}
	setMappedFieldValues(query, clientIDField, "client_id", app.ClientID)
	setMappedFieldValues(query, redirectField, "redirect_uri", redirectURI)
	setMappedFieldValues(query, responseTypeField, "response_type", "code")
	setMappedFieldValues(query, stateField, "state", state)
	if len(scopes) > 0 {
		separator := auth.ScopeSeparator
		if separator == "" {
			separator = " "
		}
		setMappedFieldValues(query, scopeField, "scope", strings.Join(scopes, separator))
	}
	if pkceVerifier != "" {
		query.Set("code_challenge", oauthPKCEChallenge(pkceVerifier))
		method := auth.PKCE.Method
		if method == "" {
			method = "S256"
		}
		query.Set("code_challenge_method", method)
	}
	parsed.RawQuery = query.Encode()

	return parsed.String(), nil
}

func setMappedFieldValues(values url.Values, field *contract.OAuthFieldName, fallback, value string) {
	if name, ok := field.Resolve(fallback); ok {
		values.Set(name, value)
	}
}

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

func generateOAuthPKCEVerifier() (string, error) {
	random := make([]byte, 48)
	if _, err := rand.Read(random); err != nil {
		return "", err
	}

	return base64.RawURLEncoding.EncodeToString(random), nil
}

func generateOAuthFlowSecret() (string, error) {
	random := make([]byte, 32)
	if _, err := rand.Read(random); err != nil {
		return "", err
	}

	return base64.RawURLEncoding.EncodeToString(random), nil
}

func hashOAuthFlowSecret(secret string) string {
	sum := sha256.Sum256([]byte(secret))

	return hex.EncodeToString(sum[:])
}

func oauthPKCEChallenge(verifier string) string {
	sum := sha256.Sum256([]byte(verifier))

	return base64.RawURLEncoding.EncodeToString(sum[:])
}
