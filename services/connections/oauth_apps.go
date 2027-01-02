package connections

import (
	"context"
	"encoding/json"
	"errors"
	"net/url"
	"sort"
	"strings"

	"go.laravel.com/config"
	"go.laravel.com/db"
	"go.laravel.com/model"

	"app/models"
	"app/services/contract"
)

// ProviderLookup resolves provider metadata for OAuth flows. The catalog
// satisfies it; connections never imports the catalog package.
type ProviderLookup interface {
	Provider(service string) (*contract.Provider, bool)
	Providers() []*contract.Provider
}

// ErrOAuthAppNotFound reports an OAuth App outside the caller's Workspace.
var ErrOAuthAppNotFound = errors.New("oauth app: not found")

// OAuthAppFieldError reports one invalid OAuth App input field.
type OAuthAppFieldError struct {
	Field   string
	Message string
}

func (e *OAuthAppFieldError) Error() string { return e.Message }

// OAuthAppInput is one OAuth App create or update request.
type OAuthAppInput struct {
	Provider        string
	ClientID        string
	ClientSecret    string
	RequestedScopes []string
	RedirectURI     string
	Extra           map[string]string
	ClearSecrets    []string
}

// OAuthProviderSummary is one OAuth2-capable provider and the Workspace's
// current App configuration. It never carries a secret value.
type OAuthProviderSummary struct {
	Service             string                         `json:"service"`
	DisplayName         string                         `json:"displayName"`
	Description         string                         `json:"description,omitempty"`
	Configured          bool                           `json:"configured"`
	AppID               int64                          `json:"appId,omitempty"`
	ClientID            string                         `json:"clientId,omitempty"`
	SecretConfigured    bool                           `json:"secretConfigured"`
	MissingFields       []string                       `json:"missingFields"`
	ExpectedRedirectURI string                         `json:"expectedRedirectUri"`
	RedirectURI         string                         `json:"redirectUri,omitempty"`
	RequestedScopes     []string                       `json:"requestedScopes,omitempty"`
	EffectiveScopes     []string                       `json:"effectiveScopes"`
	Extra               map[string]string              `json:"extra,omitempty"`
	StoredSecretFields  []string                       `json:"storedSecretFields"`
	Auth                *contract.OAuth2AuthDefinition `json:"auth"`
}

const oauthCallbackPath = "/oauth/callback"

// oauthAppSelector narrows the single workspace-scoped OAuth App lookup.
// At least one field must be set; a non-nil ID always filters by that exact ID.
type oauthAppSelector struct {
	Provider string
	ID       *int64
}

// oauthAppForWorkspace is the single workspace-scoped OAuth App query.
// Not-found remains db.NotFoundError so each caller decides its own semantics
// (configuration error, optional app, or 404).
func oauthAppForWorkspace(ctx context.Context, workspaceID int64, selector oauthAppSelector) (*models.OAuthApp, error) {
	query := model.Query[models.OAuthApp]().Scope(models.OAuthAppForWorkspace(workspaceID))
	if selector.Provider != "" {
		query = query.WhereEq("provider", selector.Provider)
	}
	if selector.ID != nil {
		query = query.WhereEq("id", *selector.ID)
	}
	app, err := query.First(ctx)
	if err != nil {
		return nil, err
	}

	return &app, nil
}

// ListOAuthProviders returns every public OAuth2-capable provider with the
// Workspace's configuration status. Configured providers sort first.
func (s *Service) ListOAuthProviders(ctx context.Context, workspaceID int64) ([]OAuthProviderSummary, error) {
	apps := []models.OAuthApp{}
	if s.Providers != nil {
		rows, err := model.Query[models.OAuthApp]().
			Scope(models.OAuthAppForWorkspace(workspaceID)).
			OrderBy("id").
			Get(ctx)
		if err != nil {
			return nil, err
		}
		apps = rows
	}
	byProvider := make(map[string]*models.OAuthApp, len(apps))
	for i := range apps {
		byProvider[apps[i].Provider] = &apps[i]
	}

	summaries := []OAuthProviderSummary{}
	if s.Providers != nil {
		for _, provider := range s.Providers.Providers() {
			if provider.OAuth2 == nil {
				continue
			}
			summaries = append(summaries, s.oauthProviderSummary(ctx, provider, byProvider[provider.Service]))
		}
	}
	sort.SliceStable(summaries, func(i, j int) bool {
		if summaries[i].Configured != summaries[j].Configured {
			return summaries[i].Configured
		}

		return summaries[i].Service < summaries[j].Service
	})

	return summaries, nil
}

// OAuthProviderSummaryFor returns one provider's OAuth2 client configuration
// status for the Workspace, without exposing secrets.
func (s *Service) OAuthProviderSummaryFor(ctx context.Context, workspaceID int64, service string) (*OAuthProviderSummary, error) {
	if s.Providers == nil {
		return nil, nil
	}
	provider, ok := s.Providers.Provider(service)
	if !ok || provider.OAuth2 == nil {
		return nil, nil
	}
	app, err := oauthAppForWorkspace(ctx, workspaceID, oauthAppSelector{Provider: service})
	if err != nil && !db.IsNotFound(err) {
		return nil, err
	}
	summary := s.oauthProviderSummary(ctx, provider, app)

	return &summary, nil
}

// UpsertOAuthApp creates or updates the Workspace's OAuth App for a provider.
// A blank secret keeps the stored secret when the client id is unchanged.
func (s *Service) UpsertOAuthApp(ctx context.Context, workspaceID int64, input OAuthAppInput) (*models.OAuthApp, error) {
	if s.Providers == nil {
		return nil, &OAuthAppFieldError{Field: "provider", Message: "OAuth providers are unavailable."}
	}
	provider, ok := s.Providers.Provider(strings.TrimSpace(input.Provider))
	if !ok || provider.OAuth2 == nil {
		return nil, &OAuthAppFieldError{Field: "provider", Message: "Choose an OAuth2-capable provider."}
	}
	auth := provider.OAuth2

	clientID := strings.TrimSpace(input.ClientID)
	if clientID == "" {
		return nil, &OAuthAppFieldError{Field: "client_id", Message: "The client ID is required."}
	}

	existing, err := oauthAppForWorkspace(ctx, workspaceID, oauthAppSelector{Provider: provider.Service})
	var row models.OAuthApp
	switch {
	case err == nil:
		row = *existing
	case db.IsNotFound(err):
	default:
		return nil, err
	}
	sameClient := row.ID != 0 && row.ClientID == clientID

	scopes, err := normalizeOAuthScopes(provider.Service, auth, input.RequestedScopes)
	if err != nil {
		return nil, err
	}
	redirectURI, err := normalizeOAuthRedirectURI(input.RedirectURI)
	if err != nil {
		return nil, err
	}

	cleared, err := validateClearedSecrets(auth, input.ClearSecrets)
	if err != nil {
		return nil, err
	}
	extra, secretExtra, err := normalizeOAuthClientFields(auth, input.Extra, row.SecretFieldValues(), sameClient, cleared)
	if err != nil {
		return nil, err
	}

	clientSecret := strings.TrimSpace(input.ClientSecret)
	if clientSecret == "" && !sameClient && auth.TokenEndpointAuthMethod != "none" {
		return nil, &OAuthAppFieldError{Field: "client_secret", Message: "The client secret is required."}
	}

	app := row
	app.WorkspaceID = workspaceID
	app.Provider = provider.Service
	if app.Name == "" {
		app.Name = "default"
	}
	app.ClientID = clientID
	app.Scopes = db.JSON[[]string]{V: scopes}
	if redirectURI == "" {
		app.RedirectURIs = db.JSON[[]string]{}
	} else {
		app.RedirectURIs = db.JSON[[]string]{V: []string{redirectURI}}
	}
	if len(extra) == 0 {
		app.ExtraFields = db.JSON[map[string]string]{}
	} else {
		app.ExtraFields = db.NewJSON(extra)
	}
	if clientSecret != "" {
		app.SetSecret(clientSecret)
	} else if !sameClient {
		app.ClientSecret = nil
	}
	if len(secretExtra) == 0 {
		app.SecretFields = nil
	} else {
		raw, err := json.Marshal(secretExtra)
		if err != nil {
			return nil, err
		}
		app.SetSecretFields(string(raw))
	}

	if app.ID == 0 {
		if err := model.Create(ctx, &app); err != nil {
			return nil, err
		}
		return &app, nil
	}
	if err := model.Save(ctx, &app); err != nil {
		return nil, err
	}

	return &app, nil
}

// DeleteOAuthApp removes the Workspace's OAuth App. Existing Connections are
// untouched; the next refresh fails with oauth_client_config_required.
func (s *Service) DeleteOAuthApp(ctx context.Context, workspaceID, appID int64) error {
	app, err := oauthAppForWorkspace(ctx, workspaceID, oauthAppSelector{ID: new(appID)})
	if err != nil {
		if db.IsNotFound(err) {
			return ErrOAuthAppNotFound
		}
		return err
	}

	return model.Delete(ctx, app)
}

func (s *Service) oauthProviderSummary(ctx context.Context, provider *contract.Provider, app *models.OAuthApp) OAuthProviderSummary {
	auth := provider.OAuth2
	summary := OAuthProviderSummary{
		Service:             provider.Service,
		DisplayName:         provider.DisplayName,
		Description:         provider.Description,
		MissingFields:       []string{},
		ExpectedRedirectURI: oauthExpectedRedirectURI(ctx, nil),
		EffectiveScopes:     append([]string{}, auth.Scopes...),
		Auth:                auth,
	}
	if app == nil {
		summary.MissingFields = oauthMissingFields(auth, nil)
		return summary
	}

	summary.Configured = true
	summary.AppID = app.ID
	summary.ClientID = app.ClientID
	summary.SecretConfigured = app.SecretValue() != ""
	summary.ExpectedRedirectURI = oauthExpectedRedirectURI(ctx, app)
	if len(app.RedirectURIs.V) > 0 {
		summary.RedirectURI = app.RedirectURIs.V[0]
	}
	if len(app.Scopes.V) > 0 {
		summary.RequestedScopes = append([]string{}, app.Scopes.V...)
		summary.EffectiveScopes = append([]string{}, app.Scopes.V...)
	}
	if len(app.ExtraFields.V) > 0 {
		summary.Extra = make(map[string]string, len(app.ExtraFields.V))
		for key, value := range app.ExtraFields.V {
			summary.Extra[key] = value
		}
	}
	summary.StoredSecretFields = []string{}
	for key := range app.SecretFieldValues() {
		summary.StoredSecretFields = append(summary.StoredSecretFields, key)
	}
	sort.Strings(summary.StoredSecretFields)
	summary.MissingFields = oauthMissingFields(auth, app)

	return summary
}

func oauthExpectedRedirectURI(ctx context.Context, app *models.OAuthApp) string {
	if app != nil && len(app.RedirectURIs.V) > 0 && strings.TrimSpace(app.RedirectURIs.V[0]) != "" {
		return app.RedirectURIs.V[0]
	}
	origin := strings.TrimRight(config.From(ctx).App.URL, "/")

	return origin + oauthCallbackPath
}

func oauthMissingFields(auth *contract.OAuth2AuthDefinition, app *models.OAuthApp) []string {
	missing := []string{}
	if app == nil || strings.TrimSpace(app.ClientID) == "" {
		missing = append(missing, "clientId")
	}
	if auth.TokenEndpointAuthMethod != "none" && (app == nil || strings.TrimSpace(app.SecretValue()) == "") {
		missing = append(missing, "clientSecret")
	}
	if app == nil {
		app = &models.OAuthApp{}
	}
	secretExtra := app.SecretFieldValues()
	for _, field := range auth.ClientConfigFields {
		if !field.Required {
			continue
		}
		var value string
		if oauthClientFieldIsSecret(field) {
			value = secretExtra[field.Key]
		} else {
			value = app.ExtraFields.V[field.Key]
		}
		if strings.TrimSpace(value) == "" {
			value = field.DefaultValue
		}
		if strings.TrimSpace(value) == "" {
			missing = append(missing, field.Key)
		}
	}

	return missing
}

func normalizeOAuthScopes(service string, auth *contract.OAuth2AuthDefinition, requested []string) ([]string, error) {
	if len(requested) == 0 {
		return nil, nil
	}
	declared := make(map[string]bool, len(auth.Scopes)+len(auth.OptionalScopes))
	for _, scope := range auth.Scopes {
		declared[scope] = true
	}
	for _, scope := range auth.OptionalScopes {
		declared[scope] = true
	}
	seen := make(map[string]bool, len(requested))
	scopes := make([]string, 0, len(requested))
	for _, raw := range requested {
		scope := strings.TrimSpace(raw)
		if scope == "" {
			return nil, &OAuthAppFieldError{Field: "requested_scopes", Message: "Requested scopes must not be empty."}
		}
		if !declared[scope] {
			return nil, &OAuthAppFieldError{Field: "requested_scopes", Message: "The scope " + scope + " is not declared by " + service + "."}
		}
		if seen[scope] {
			continue
		}
		seen[scope] = true
		scopes = append(scopes, scope)
	}

	return scopes, nil
}

func normalizeOAuthRedirectURI(raw string) (string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "", nil
	}
	invalid := &OAuthAppFieldError{Field: "redirect_uri", Message: "The redirect URI must be an absolute URL."}
	if strings.ContainsAny(trimmed, " \t\r\n\\") {
		return "", invalid
	}
	parsed, err := url.Parse(trimmed)
	if err != nil || parsed.Scheme == "" {
		return "", invalid
	}
	switch strings.ToLower(parsed.Scheme) {
	case "javascript", "vbscript", "data", "file", "blob", "about":
		return "", &OAuthAppFieldError{Field: "redirect_uri", Message: "The redirect URI scheme is not allowed."}
	}
	if strings.Contains(trimmed, "#") || parsed.User != nil {
		return "", &OAuthAppFieldError{Field: "redirect_uri", Message: "The redirect URI must not contain user info or a fragment."}
	}

	return trimmed, nil
}

func oauthClientFieldIsSecret(field contract.OAuthClientConfigField) bool {
	return field.Secret || field.Location == "secretExtra"
}

func validateClearedSecrets(auth *contract.OAuth2AuthDefinition, requested []string) (map[string]bool, error) {
	declared := make(map[string]bool, len(auth.ClientConfigFields))
	for _, field := range auth.ClientConfigFields {
		if oauthClientFieldIsSecret(field) {
			declared[field.Key] = true
		}
	}
	cleared := make(map[string]bool, len(requested))
	for _, key := range requested {
		if !declared[key] {
			return nil, &OAuthAppFieldError{Field: "clear_secrets", Message: "Unknown secret OAuth client field: " + key + "."}
		}
		cleared[key] = true
	}

	return cleared, nil
}

func normalizeOAuthClientFields(auth *contract.OAuth2AuthDefinition, submitted, previousSecret map[string]string, keepPreviousSecret bool, cleared map[string]bool) (map[string]string, map[string]string, error) {
	declared := make(map[string]bool, len(auth.ClientConfigFields))
	for _, field := range auth.ClientConfigFields {
		declared[field.Key] = true
	}
	for key, value := range submitted {
		if len(value) > 4096 {
			return nil, nil, &OAuthAppFieldError{Field: "extra." + key, Message: "The OAuth client field value is too long."}
		}
		if !declared[key] && strings.TrimSpace(value) != "" {
			return nil, nil, &OAuthAppFieldError{Field: "extra." + key, Message: "Unknown OAuth client field: " + key + "."}
		}
	}

	extra := map[string]string{}
	secretExtra := map[string]string{}
	for _, field := range auth.ClientConfigFields {
		value := strings.TrimSpace(submitted[field.Key])
		if oauthClientFieldIsSecret(field) {
			if value == "" && keepPreviousSecret && !cleared[field.Key] {
				value = previousSecret[field.Key]
			}
			if value == "" {
				value = field.DefaultValue
			}
			if field.Required && value == "" {
				return nil, nil, &OAuthAppFieldError{Field: "extra." + field.Key, Message: field.Label + " is required."}
			}
			if value != "" {
				secretExtra[field.Key] = value
			}
			continue
		}
		if value == "" {
			value = field.DefaultValue
		}
		if field.Required && value == "" {
			return nil, nil, &OAuthAppFieldError{Field: "extra." + field.Key, Message: field.Label + " is required."}
		}
		if value != "" {
			extra[field.Key] = value
		}
	}

	return extra, secretExtra, nil
}
