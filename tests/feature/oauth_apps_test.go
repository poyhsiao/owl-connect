package feature_test

import (
	"net/url"
	"strings"
	"testing"

	"go.laravel.com/db"
	"go.laravel.com/laraveltest"
	"go.laravel.com/model"

	"app/database/factories"
	"app/models"
	"app/services"
	"app/tests"
)

// BDD credential-security.feature scenario 4: an OAuth App secret is
// ciphertext at rest.
func TestOAuthSecretIsCiphertextAtRest(t *testing.T) {
	client := tests.New(t)
	ws := client.Create(factories.Workspace)

	secret := "oauth-client-secret-value"
	app := models.OAuthApp{WorkspaceID: ws.ID, Provider: "github", Name: "default", ClientID: "client-id"}
	app.SetSecret(secret)
	if err := model.Create(client.Context(), &app); err != nil {
		t.Fatalf("create: %v", err)
	}

	raw, err := db.From(client.Context()).SelectOne[string](client.Context(), "SELECT client_secret FROM oauth_apps WHERE id = ?", app.ID)
	if err != nil {
		t.Fatalf("raw select: %v", err)
	}
	if strings.Contains(raw, secret) {
		t.Fatal("plaintext OAuth secret found in oauth_apps.client_secret")
	}
	if raw == "" {
		t.Fatal("OAuth secret column is empty")
	}

	reloaded, err := model.Find[models.OAuthApp](client.Context(), app.ID)
	if err != nil {
		t.Fatalf("reload: %v", err)
	}
	if reloaded.SecretValue() != secret {
		t.Fatal("OAuth secret does not round-trip")
	}
}

const oauthTestCallbackURL = "http://localhost:8000/oauth/callback"

func oauthAppMember(t *testing.T, client *laraveltest.Client, workspaceID int64, permissions ...string) *models.User {
	t.Helper()
	user := client.Create(factories.User)
	memberWithRole(t, client, workspaceID, user.ID, permissions)

	return &user
}

func oauthAppByProvider(t *testing.T, client *laraveltest.Client, workspaceID int64, provider string) (models.OAuthApp, error) {
	t.Helper()

	return model.Query[models.OAuthApp]().
		Scope(models.OAuthAppForWorkspace(workspaceID)).
		WhereEq("provider", provider).
		First(client.Context())
}

// BDD local-oauth.feature scenarios 1-4: a Workspace creates, updates and
// deletes its own OAuth App; the secret is ciphertext and never echoed, and an
// unchanged client id keeps the stored secret.
func TestOAuthAppManagementLifecycle(t *testing.T) {
	client := tests.New(t)
	client.Seed("database")
	ws := client.Create(factories.Workspace)
	owner := oauthAppMember(t, client, ws.ID, allPermissions(t, client)...)
	browser := client.ActingAs(owner)

	page := browser.Get("/console/oauth-apps").AssertOK().AssertInertia("console/Console")
	page.AssertProp("data.oauthProviders.0.service", "airtable")
	page.AssertProp("data.oauthProviders.0.configured", false)
	page.AssertProp("data.oauthProviders.0.expectedRedirectUri", oauthTestCallbackURL)
	page.AssertProp("data.oauthProviders.0.missingFields", []string{"clientId", "clientSecret"})

	const secret = "github-client-secret-value"
	created := browser.From("/console/oauth-apps").Post("/console/oauth-apps", url.Values{
		"provider":           {"github"},
		"client_id":          {"github-client-id"},
		"client_secret":      {secret},
		"requested_scopes[]": {"read:user", "repo"},
		"redirect_uri":       {"https://app.example/oauth/callback"},
	}).AssertRedirect("/console/oauth-apps").
		AssertProp("data.oauthProviders.0.service", "github").
		AssertProp("data.oauthProviders.0.configured", true).
		AssertProp("data.oauthProviders.0.clientId", "github-client-id").
		AssertProp("data.oauthProviders.0.missingFields", []string{}).
		AssertProp("data.oauthProviders.0.expectedRedirectUri", "https://app.example/oauth/callback")
	if strings.Contains(created.Body, secret) {
		t.Fatal("OAuth client secret was echoed in the Console page")
	}

	app, err := oauthAppByProvider(t, client, ws.ID, "github")
	if err != nil {
		t.Fatalf("created app: %v", err)
	}
	if app.ClientID != "github-client-id" || app.SecretValue() != secret {
		t.Fatalf("stored app = client %q secret %q", app.ClientID, app.SecretValue())
	}
	if len(app.Scopes.V) != 2 || app.Scopes.V[0] != "read:user" || app.Scopes.V[1] != "repo" {
		t.Fatalf("stored scopes = %v", app.Scopes.V)
	}
	if len(app.RedirectURIs.V) != 1 || app.RedirectURIs.V[0] != "https://app.example/oauth/callback" {
		t.Fatalf("stored redirect URIs = %v", app.RedirectURIs.V)
	}
	raw, err := db.From(client.Context()).SelectOne[string](client.Context(), "SELECT client_secret FROM oauth_apps WHERE id = ?", app.ID)
	if err != nil {
		t.Fatalf("raw secret: %v", err)
	}
	if raw == "" || strings.Contains(raw, secret) {
		t.Fatalf("client_secret column = %q, want ciphertext", raw)
	}

	// Updating the same client id with a blank secret keeps the stored secret
	// and replaces the requested scopes; omitting the redirect clears the override.
	browser.From("/console/oauth-apps").Post("/console/oauth-apps", url.Values{
		"provider":           {"github"},
		"client_id":          {"github-client-id"},
		"requested_scopes[]": {"repo"},
	}).AssertRedirect("/console/oauth-apps").
		AssertProp("data.oauthProviders.0.expectedRedirectUri", oauthTestCallbackURL).
		AssertProp("data.oauthProviders.0.requestedScopes", []string{"repo"})

	app, err = oauthAppByProvider(t, client, ws.ID, "github")
	if err != nil {
		t.Fatalf("reload app: %v", err)
	}
	if app.SecretValue() != secret {
		t.Fatal("update without a secret dropped the stored client secret")
	}
	if len(app.Scopes.V) != 1 || app.Scopes.V[0] != "repo" {
		t.Fatalf("updated scopes = %v, want [repo]", app.Scopes.V)
	}
	if len(app.RedirectURIs.V) != 0 {
		t.Fatalf("updated redirect URIs = %v, want cleared", app.RedirectURIs.V)
	}

	// A changed client id with no secret is rejected and leaves the app unchanged.
	browser.From("/console/oauth-apps").Post("/console/oauth-apps", url.Values{
		"provider":  {"github"},
		"client_id": {"different-client-id"},
	}).AssertInvalid("client_secret")
	unchanged, err := oauthAppByProvider(t, client, ws.ID, "github")
	if err != nil {
		t.Fatalf("reload after invalid update: %v", err)
	}
	if unchanged.ClientID != "github-client-id" || unchanged.SecretValue() != secret {
		t.Fatalf("invalid update changed the app: client %q", unchanged.ClientID)
	}

	// Deleting the OAuth App keeps existing Connections.
	connection := client.Create(factories.Connection, func(c *models.Connection) {
		c.WorkspaceID = ws.ID
		c.Provider = "github"
	})
	browser.Post("/console/oauth-apps/"+itoa(app.ID)+"/delete", nil).AssertRedirect("/console/oauth-apps")
	if _, err := oauthAppByProvider(t, client, ws.ID, "github"); !db.IsNotFound(err) {
		t.Fatalf("deleted app still exists: %v", err)
	}
	if _, err := model.Find[models.Connection](client.Context(), connection.ID); err != nil {
		t.Fatalf("deleting the OAuth App removed its Connection: %v", err)
	}
}

// BDD credential-security.feature scenario 8: validation failures never flash
// OAuth client secrets into the session.
func TestOAuthAppValidationDoesNotFlashSecrets(t *testing.T) {
	client := tests.New(t)
	client.Seed("database")
	ws := client.Create(factories.Workspace)
	owner := oauthAppMember(t, client, ws.ID, allPermissions(t, client)...)
	browser := client.ActingAs(owner)

	const clientSecret = "flash-guard-client-secret"
	const extraSecret = "flash-guard-extra-secret"
	browser.From("/console/oauth-apps").Post("/console/oauth-apps", url.Values{
		"provider":              {"twitter"},
		"client_id":             {"flash-guard-client"},
		"client_secret":         {clientSecret},
		"extra[appBearerToken]": {extraSecret},
		"requested_scopes[]":    {strings.Repeat("x", 501)},
	}).AssertRedirectBack().
		AssertSessionMissingInput("client_secret").
		AssertSessionMissingInput("extra.appBearerToken").
		AssertSessionHasInput("client_id", "flash-guard-client")
}

// BDD local-oauth.feature scenario 5: provider-declared extra client fields are
// stored; secret-flagged fields never appear in plaintext.
func TestOAuthAppStoresDeclaredClientConfigFields(t *testing.T) {
	client := tests.New(t)
	client.Seed("database")
	ws := client.Create(factories.Workspace)
	owner := oauthAppMember(t, client, ws.ID, allPermissions(t, client)...)
	browser := client.ActingAs(owner)

	// BambooHR declares a required non-secret companyDomain field.
	browser.From("/console/oauth-apps").Post("/console/oauth-apps", url.Values{
		"provider":      {"bamboohr"},
		"client_id":     {"bamboo-client"},
		"client_secret": {"bamboo-secret"},
	}).AssertInvalid("extra.companyDomain")

	browser.From("/console/oauth-apps").Post("/console/oauth-apps", url.Values{
		"provider":             {"bamboohr"},
		"client_id":            {"bamboo-client"},
		"client_secret":        {"bamboo-secret"},
		"extra[companyDomain]": {"acme"},
	}).AssertRedirect("/console/oauth-apps").
		AssertProp("data.oauthProviders.0.service", "bamboohr").
		AssertProp("data.oauthProviders.0.missingFields", []string{}).
		AssertProp("data.oauthProviders.0.extra.companyDomain", "acme")

	// A stored config missing a required extra field reports it.
	app, err := oauthAppByProvider(t, client, ws.ID, "bamboohr")
	if err != nil {
		t.Fatalf("bamboohr app: %v", err)
	}
	if app.ExtraFields.V["companyDomain"] != "acme" {
		t.Fatalf("stored extra fields = %v", app.ExtraFields.V)
	}
	if err := model.Update(client.Context(), &app, db.Values{"extra_fields": db.NewJSON(map[string]string{})}); err != nil {
		t.Fatalf("clear extra fields: %v", err)
	}
	browser.Get("/console/oauth-apps").AssertOK().
		AssertProp("data.oauthProviders.0.service", "bamboohr").
		AssertProp("data.oauthProviders.0.missingFields", []string{"companyDomain"})

	// Twitter declares a secret-flagged appBearerToken extra field.
	const bearer = "twitter-app-bearer-secret"
	browser.From("/console/oauth-apps").Post("/console/oauth-apps", url.Values{
		"provider":              {"twitter"},
		"client_id":             {"twitter-client"},
		"client_secret":         {"twitter-secret"},
		"extra[appBearerToken]": {bearer},
	}).AssertRedirect("/console/oauth-apps")

	twitter, err := oauthAppByProvider(t, client, ws.ID, "twitter")
	if err != nil {
		t.Fatalf("twitter app: %v", err)
	}
	if values := twitter.SecretFieldValues(); values["appBearerToken"] != bearer {
		t.Fatalf("secret fields did not round-trip: %v", values)
	}
	raw, err := db.From(client.Context()).SelectOne[string](client.Context(), "SELECT secret_fields FROM oauth_apps WHERE id = ?", twitter.ID)
	if err != nil {
		t.Fatalf("raw secret fields: %v", err)
	}
	if raw == "" || strings.Contains(raw, bearer) {
		t.Fatalf("secret_fields column = %q, want ciphertext", raw)
	}
	if strings.Contains(browser.Get("/console/oauth-apps").Body, bearer) {
		t.Fatal("secret extra client field was echoed in the Console page")
	}
}

// BDD local-oauth.feature scenario 6: OAuth App mutations require
// oauth_apps.write; read access is not enough.
func TestOAuthAppMutationsRequireWritePermission(t *testing.T) {
	client := tests.New(t)
	client.Seed("database")
	ws := client.Create(factories.Workspace)
	owner := oauthAppMember(t, client, ws.ID, allPermissions(t, client)...)
	reader := oauthAppMember(t, client, ws.ID, models.PermissionOAuthAppsRead)

	app := &models.OAuthApp{WorkspaceID: ws.ID, Provider: "github", Name: "default", ClientID: "client-id"}
	app.SetSecret("secret")
	if err := model.Create(client.Context(), app); err != nil {
		t.Fatalf("create app: %v", err)
	}

	readerBrowser := client.ActingAs(reader)
	readerBrowser.Get("/console/oauth-apps").AssertOK().AssertInertia("console/Console")
	readerBrowser.Post("/console/oauth-apps", url.Values{
		"provider": {"github"}, "client_id": {"other"}, "client_secret": {"other-secret"},
	}).AssertForbidden()
	readerBrowser.Post("/console/oauth-apps/"+itoa(app.ID)+"/delete", nil).AssertForbidden()

	stored, err := model.Find[models.OAuthApp](client.Context(), app.ID)
	if err != nil {
		t.Fatalf("reload app: %v", err)
	}
	if stored.ClientID != "client-id" {
		t.Fatalf("reader changed the app: client %q", stored.ClientID)
	}

	// The owner can delete it.
	client.ActingAs(owner).Post("/console/oauth-apps/"+itoa(app.ID)+"/delete", nil).AssertRedirect("/console/oauth-apps")
}

// BDD local-oauth.feature scenario 7: another Workspace's OAuth Apps are
// invisible and unreachable.
func TestOAuthAppsAreIsolatedAcrossWorkspaces(t *testing.T) {
	client := tests.New(t)
	client.Seed("database")
	wsA := client.Create(factories.Workspace)
	wsB := client.Create(factories.Workspace)
	ownerA := oauthAppMember(t, client, wsA.ID, allPermissions(t, client)...)
	ownerBUser := oauthAppMember(t, client, wsB.ID, allPermissions(t, client)...)
	ownerB := client.ActingAs(ownerBUser)

	ownerB.From("/console/oauth-apps").Post("/console/oauth-apps", url.Values{
		"provider":      {"airtable"},
		"client_id":     {"workspace-b-client"},
		"client_secret": {"workspace-b-secret"},
	}).AssertRedirect("/console/oauth-apps")

	bPage := ownerB.Get("/console/oauth-apps").AssertOK().AssertInertia("console/Console")
	bPage.AssertProp("data.oauthProviders.0.service", "airtable")
	bPage.AssertProp("data.oauthProviders.0.configured", true)

	aPage := client.ActingAs(ownerA).Get("/console/oauth-apps").AssertOK().AssertInertia("console/Console")
	aPage.AssertProp("data.oauthProviders.0.service", "airtable")
	aPage.AssertProp("data.oauthProviders.0.configured", false)
	aPage.AssertProp("data.oauthProviders.0.missingFields", []string{"clientId", "clientSecret"})

	appB, err := oauthAppByProvider(t, client, wsB.ID, "airtable")
	if err != nil {
		t.Fatalf("workspace B app: %v", err)
	}
	client.ActingAs(ownerA).Post("/console/oauth-apps/"+itoa(appB.ID)+"/delete", nil).AssertNotFound()

	// A's own save never overwrites B's app.
	client.ActingAs(ownerA).From("/console/oauth-apps").Post("/console/oauth-apps", url.Values{
		"provider":      {"airtable"},
		"client_id":     {"workspace-a-client"},
		"client_secret": {"workspace-a-secret"},
	}).AssertRedirect("/console/oauth-apps")
	appB, err = oauthAppByProvider(t, client, wsB.ID, "airtable")
	if err != nil || appB.ClientID != "workspace-b-client" {
		t.Fatalf("workspace B app changed: %+v err=%v", appB, err)
	}
	appA, err := oauthAppByProvider(t, client, wsA.ID, "airtable")
	if err != nil || appA.ClientID != "workspace-a-client" {
		t.Fatalf("workspace A app = %+v err=%v", appA, err)
	}
}

// BDD local-oauth.feature scenario 38: an explicit clear request removes a
// stored secret extra field while unmarked blank fields keep their value.
func TestOAuthAppClearsStoredSecretFields(t *testing.T) {
	client := tests.New(t)
	client.Seed("database")
	ws := client.Create(factories.Workspace)
	owner := oauthAppMember(t, client, ws.ID, allPermissions(t, client)...)
	browser := client.ActingAs(owner)

	const secret = "twitter-client-secret"
	const bearer = "twitter-app-bearer-secret"
	browser.From("/console/oauth-apps").Post("/console/oauth-apps", url.Values{
		"provider":              {"twitter"},
		"client_id":             {"twitter-client"},
		"client_secret":         {secret},
		"extra[appBearerToken]": {bearer},
	}).AssertRedirect("/console/oauth-apps")

	app, err := oauthAppByProvider(t, client, ws.ID, "twitter")
	if err != nil {
		t.Fatalf("created app: %v", err)
	}
	if got := app.SecretFieldValues()["appBearerToken"]; got != bearer {
		t.Fatalf("stored bearer = %q, want %q", got, bearer)
	}

	// Blank secret field without clear_secrets keeps the stored value.
	browser.From("/console/oauth-apps").Post("/console/oauth-apps", url.Values{
		"provider":  {"twitter"},
		"client_id": {"twitter-client"},
	}).AssertRedirect("/console/oauth-apps")
	app, err = oauthAppByProvider(t, client, ws.ID, "twitter")
	if err != nil {
		t.Fatalf("reload app: %v", err)
	}
	if got := app.SecretFieldValues()["appBearerToken"]; got != bearer {
		t.Fatalf("blank secret field dropped stored value: %q", got)
	}

	// Clearing the declared field removes only that secret; client secret stays.
	browser.From("/console/oauth-apps").Post("/console/oauth-apps", url.Values{
		"provider":        {"twitter"},
		"client_id":       {"twitter-client"},
		"clear_secrets[]": {"appBearerToken"},
	}).AssertRedirect("/console/oauth-apps")
	app, err = oauthAppByProvider(t, client, ws.ID, "twitter")
	if err != nil {
		t.Fatalf("reload after clear: %v", err)
	}
	if got := app.SecretFieldValues()["appBearerToken"]; got != "" {
		t.Fatalf("cleared secret field still stored: %q", got)
	}
	if got := app.SecretValue(); got != secret {
		t.Fatalf("client secret was changed: %q", got)
	}

	browser.From("/console/oauth-apps").Post("/console/oauth-apps", url.Values{
		"provider":        {"twitter"},
		"client_id":       {"twitter-client"},
		"clear_secrets[]": {"unknownField"},
	}).AssertInvalid("clear_secrets")
}

// Ensure the service exposes the same provider list the Console renders.
func TestOAuthProviderSummariesListOnlyOAuth2Providers(t *testing.T) {
	client := tests.New(t)
	client.Seed("database")
	ws := client.Create(factories.Workspace)

	summaries, err := services.From(client.Context()).Connections.ListOAuthProviders(client.Context(), ws.ID)
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	if len(summaries) == 0 {
		t.Fatal("no OAuth2 providers listed")
	}
	seen := map[string]bool{}
	for _, summary := range summaries {
		seen[summary.Service] = true
		if summary.Auth == nil || summary.Auth.TokenEndpointAuthMethod == "" {
			t.Fatalf("summary %s has no OAuth2 definition", summary.Service)
		}
		if summary.ExpectedRedirectURI != oauthTestCallbackURL {
			t.Fatalf("summary %s callback = %q", summary.Service, summary.ExpectedRedirectURI)
		}
	}
	for _, service := range []string{"airtable", "github", "linear"} {
		if !seen[service] {
			t.Fatalf("summary list is missing %s", service)
		}
	}
	if seen["example"] {
		t.Fatal("non-oauth2 provider appeared in the OAuth provider list")
	}
}
