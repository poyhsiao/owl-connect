// BDD console-i18n.feature scenarios 8-10: Console providers filtering and views.
// BDD console-i18n.feature scenarios 11-12: provider detail and workspace isolation.
// BDD console-i18n.feature scenarios 13-14: typed credential create and rotation.

package feature_test

import (
	"encoding/json"
	"html"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"app/database/factories"
	"app/models"
	"app/services/workspace"
	"app/tests"

	"go.laravel.com/db"
	"go.laravel.com/httpclienttest"
	"go.laravel.com/laraveltest"
	"go.laravel.com/model"
)

type consoleProviderView struct {
	Service     string   `json:"service"`
	DisplayName string   `json:"displayName"`
	Description string   `json:"description"`
	Categories  []string `json:"categories"`
	Scenario    string   `json:"scenario"`
	AuthTypes   []string `json:"authTypes"`
	Auth        []struct {
		Type        string `json:"type"`
		Label       string `json:"label"`
		Description string `json:"description"`
		Fields      []struct {
			Key       string `json:"key"`
			Label     string `json:"label"`
			InputType string `json:"inputType"`
			Required  bool   `json:"required"`
			Secret    bool   `json:"secret"`
		} `json:"fields"`
	} `json:"auth"`
}

func inertiaData(t *testing.T, body string) map[string]json.RawMessage {
	t.Helper()
	match := regexp.MustCompile(`(?s)<script data-page="[^"]+" type="application/json">(.*?)</script>`).FindStringSubmatch(body)
	if len(match) != 2 {
		t.Fatalf("Inertia data-page missing from response")
	}
	var page struct {
		Props struct {
			Data map[string]json.RawMessage `json:"data"`
		} `json:"props"`
	}
	if err := json.Unmarshal([]byte(html.UnescapeString(match[1])), &page); err != nil {
		t.Fatalf("decode inertia data: %v", err)
	}
	return page.Props.Data
}

func consoleProvisionedWorkspace(t *testing.T) (*laraveltest.Client, *models.Workspace, models.User) {
	t.Helper()
	client := tests.New(t)
	client.Seed("database")
	user := client.Create(factories.User)
	ws, err := workspace.ProvisionPersonalWorkspace(client.Context(), &user)
	if err != nil {
		t.Fatalf("provision: %v", err)
	}

	return client, ws, user
}

func TestConsoleProvidersBrowserExposesFiltersAndCredentialFields(t *testing.T) {
	client, _, user := consoleProvisionedWorkspace(t)
	browser := client.ActingAs(&user)

	page := browser.Get("/console/providers").AssertOK().AssertInertia("console/Console")
	data := inertiaData(t, page.Body)
	var providers []consoleProviderView
	if err := json.Unmarshal(data["providers"], &providers); err != nil {
		t.Fatalf("unmarshal providers: %v", err)
	}
	var oauthProviders []json.RawMessage
	if err := json.Unmarshal(data["oauthProviders"], &oauthProviders); err != nil {
		t.Fatalf("unmarshal oauthProviders: %v", err)
	}
	if len(oauthProviders) == 0 {
		t.Fatal("oauthProviders missing")
	}
	page.AssertProp("data.connections", []any{})

	byService := map[string]consoleProviderView{}
	for _, provider := range providers {
		byService[provider.Service] = provider
	}
	drive, ok := byService["googledrive"]
	if !ok {
		t.Fatal("googledrive missing from providers")
	}
	if drive.Scenario != "data-storage" {
		t.Fatalf("googledrive scenario = %q, want data-storage", drive.Scenario)
	}
	foundTextarea := false
	for _, auth := range drive.Auth {
		if auth.Type != "custom_credential" {
			continue
		}
		for _, field := range auth.Fields {
			if field.Key == "serviceAccountJson" && field.InputType == "textarea" && field.Required && field.Secret {
				foundTextarea = true
			}
		}
	}
	if !foundTextarea {
		t.Fatalf("googledrive custom_credential missing textarea secret field: %+v", drive.Auth)
	}
	slack, ok := byService["slack"]
	if !ok {
		t.Fatal("slack missing from providers")
	}
	foundAPIKeyField := false
	for _, auth := range slack.Auth {
		if auth.Type != "api_key" {
			continue
		}
		for _, field := range auth.Fields {
			if field.Key == "apiKey" && field.InputType == "password" && field.Required && field.Secret {
				foundAPIKeyField = true
			}
		}
	}
	if !foundAPIKeyField {
		t.Fatalf("slack api_key missing synthesized password secret field: %+v", slack.Auth)
	}

	// Other Workspace's connection must never leak into the browser's status.
	other := client.Create(factories.Workspace)
	client.Create(factories.Connection, func(c *models.Connection) {
		c.WorkspaceID = other.ID
		c.Provider = "googledrive"
		c.Name = "outside"
		c.Revision = 1
	})
	page = browser.Get("/console/providers").AssertOK().AssertInertia("console/Console")
	page.AssertProp("data.connections", []any{})
}

func TestConsoleProviderDetailIsWorkspaceScoped(t *testing.T) {
	client, ws, user := consoleProvisionedWorkspace(t)
	browser := client.ActingAs(&user)

	for _, path := range []string{"/console/providers/googledrive", "/providers/googledrive"} {
		page := browser.Get(path).AssertOK().AssertInertia("console/Console")
		page.AssertProp("data.detail.service", "googledrive")
		page.AssertProp("data.detail.scenario", "data-storage")
		page.AssertProp("data.connections", []any{})
	}

	browser.Get("/console/providers/no-such-provider").AssertStatus(404)
	browser.Get("/console/providers/nonexistent").AssertStatus(404)

	client.Create(factories.Connection, func(c *models.Connection) {
		c.WorkspaceID = ws.ID
		c.Provider = "googledrive"
		c.Name = "service-account"
		c.Revision = 1
	})
	other := client.Create(factories.Workspace)
	client.Create(factories.Connection, func(c *models.Connection) {
		c.WorkspaceID = other.ID
		c.Provider = "googledrive"
		c.Name = "other-workspace"
		c.Revision = 1
	})
	page := browser.Get("/console/providers/googledrive").AssertOK().AssertInertia("console/Console")
	page.AssertProp("data.connections.0.name", "service-account")
	if strings.Contains(string(inertiaData(t, page.Body)["connections"]), "other-workspace") {
		t.Fatal("detail leaked another workspace's connection")
	}
}

func TestConsoleProviderTypedCredentialConnectAndRotation(t *testing.T) {
	client, ws, _ := consoleProvisionedWorkspace(t)
	writer := client.Create(factories.User)
	memberWithRole(t, client, ws.ID, writer.ID, allPermissions(t, client))
	browser := client.ActingAs(&writer)

	form := url.Values{
		"provider":                   {"googledrive"},
		"name":                       {"service-account"},
		"auth_type":                  {"custom_credential"},
		"values[serviceAccountJson]": {`{"type":"service_account"}`},
		"values[subject]":            {"ops@example.com"},
		"return_uri":                 {"/console/providers/googledrive"},
	}
	browser.From("/console/providers/googledrive").Post("/console/connections/requests", form).AssertRedirectBack()

	conn, err := model.Query[models.Connection]().
		Scope(models.ConnectionForWorkspace(ws.ID)).
		WhereEq("provider", "googledrive").
		First(client.Context())
	if err != nil {
		t.Fatalf("created connection: %v", err)
	}
	if conn.AuthType != models.AuthCustomCredential || conn.Name != "service-account" {
		t.Fatalf("connection = %s/%s, want custom_credential/service-account", conn.AuthType, conn.Name)
	}
	var stored map[string]string
	if err := json.Unmarshal([]byte(conn.CredentialJSON()), &stored); err != nil {
		t.Fatalf("credential is not JSON values: %v (%q)", err, conn.CredentialJSON())
	}
	if stored["serviceAccountJson"] != `{"type":"service_account"}` || stored["subject"] != "ops@example.com" {
		t.Fatalf("credential values = %+v", stored)
	}
	raw, err := db.From(client.Context()).SelectOne[string](client.Context(), "SELECT credentials FROM connections WHERE id = ?", conn.ID)
	if err != nil {
		t.Fatalf("raw credentials: %v", err)
	}
	if strings.Contains(raw, "service_account") {
		t.Fatal("plaintext credential found in connections.credentials")
	}

	// Rotating the credential uses the existing revision-guarded endpoint with
	// the same JSON values shape produced by the detail form.
	rotated := `{"serviceAccountJson":"{\"type\":\"service_account_v2\"}","subject":"ops@example.com"}`
	browser.From("/console/providers/googledrive").
		Post("/console/connections/"+strconv.FormatInt(conn.ID, 10)+"/credential", url.Values{
			"revision":    {strconv.FormatInt(conn.Revision, 10)},
			"credentials": {rotated},
		}).AssertRedirectBack()
	updated, err := model.Query[models.Connection]().
		Scope(models.ConnectionForWorkspace(ws.ID)).
		WhereEq("id", conn.ID).
		First(client.Context())
	if err != nil {
		t.Fatalf("rotated connection: %v", err)
	}
	if updated.Revision != conn.Revision+1 || updated.CredentialJSON() != rotated {
		t.Fatalf("rotation = rev %d / %q, want rev %d / %q", updated.Revision, updated.CredentialJSON(), conn.Revision+1, rotated)
	}
	rotatedRaw, err := db.From(client.Context()).SelectOne[string](client.Context(), "SELECT credentials FROM connections WHERE id = ?", conn.ID)
	if err != nil {
		t.Fatalf("raw rotated credentials: %v", err)
	}
	if strings.Contains(rotatedRaw, "service_account_v2") {
		t.Fatal("plaintext rotated credential found in connections.credentials")
	}

	// Invalid missing required field is rejected without creating a request.
	browser.From("/console/providers/googledrive").Post("/console/connections/requests", url.Values{
		"provider":        {"googledrive"},
		"name":            {"broken"},
		"auth_type":       {"custom_credential"},
		"values[subject]": {"ops@example.com"},
	}).AssertRedirectBack().AssertInvalidMessage("values[serviceAccountJson]", "is required")
}

func TestConsoleProviderApiKeyConnectAcceptsTypedFields(t *testing.T) {
	client, ws, _ := consoleProvisionedWorkspace(t)
	writer := client.Create(factories.User)
	memberWithRole(t, client, ws.ID, writer.ID, allPermissions(t, client))
	browser := client.ActingAs(&writer)

	browser.From("/console/providers/slack").Post("/console/connections/requests", url.Values{
		"provider":       {"slack"},
		"name":           {"api-key"},
		"auth_type":      {"api_key"},
		"values[apiKey]": {"xoxb-secret"},
	}).AssertRedirectBack()

	conn, err := model.Query[models.Connection]().
		Scope(models.ConnectionForWorkspace(ws.ID)).
		WhereEq("provider", "slack").
		First(client.Context())
	if err != nil {
		t.Fatalf("created connection: %v", err)
	}
	var stored map[string]string
	if err := json.Unmarshal([]byte(conn.CredentialJSON()), &stored); err != nil {
		t.Fatalf("credential is not JSON values: %v", err)
	}
	if stored["apiKey"] != "xoxb-secret" {
		t.Fatalf("apiKey = %q, want xoxb-secret", stored["apiKey"])
	}

	// Undeclared keys and missing declared keys cannot produce a usable credential.
	browser.From("/console/providers/slack").Post("/console/connections/requests", url.Values{
		"provider":    {"slack"},
		"name":        {"undeclared"},
		"auth_type":   {"api_key"},
		"values[foo]": {"bar"},
	}).AssertRedirectBack().AssertInvalidMessage("values[apiKey]", "is required")
	browser.From("/console/providers/slack").Post("/console/connections/requests", url.Values{
		"provider":       {"slack"},
		"name":           {"undeclared"},
		"auth_type":      {"api_key"},
		"values[apiKey]": {"xoxb-secret"},
		"values[foo]":    {"bar"},
	}).AssertRedirectBack().AssertInvalid("values[foo]")
}

func TestConsoleProviderExplicitLocalCredentialBypassesHostedOAuth(t *testing.T) {
	client, ws, _ := consoleProvisionedWorkspace(t)
	writer := client.Create(factories.User)
	memberWithRole(t, client, ws.ID, writer.ID, allPermissions(t, client))
	createManagedProject(t, client, "https://saas.example")
	createOAuthSource(t, client, "googledrive", "pc_drive")
	fake := httpclienttest.New(client).PreventStrayRequests()

	client.ActingAs(&writer).WithoutRedirects().
		From("/console/providers/googledrive").Post("/console/connections/requests", url.Values{
		"provider":                   {"googledrive"},
		"name":                       {"service-account"},
		"auth_type":                  {"custom_credential"},
		"values[serviceAccountJson]": {`{"type":"service_account"}`},
		"return_uri":                 {"/console/providers/googledrive"},
	}).AssertRedirectBack()
	fake.AssertNothingSent()

	conn, err := model.Query[models.Connection]().
		Scope(models.ConnectionForWorkspace(ws.ID)).
		WhereEq("provider", "googledrive").
		First(client.Context())
	if err != nil {
		t.Fatalf("created connection: %v", err)
	}
	if conn.AuthType != models.AuthCustomCredential || conn.Source != models.ConnectionSourceSelfHosted {
		t.Fatalf("connection = %s/%s, want custom_credential/local", conn.AuthType, conn.Source)
	}
}

func TestConsoleProviderRotationPersistsAuthTypeWithRevisionGuard(t *testing.T) {
	client, ws, _ := consoleProvisionedWorkspace(t)
	writer := client.Create(factories.User)
	memberWithRole(t, client, ws.ID, writer.ID, allPermissions(t, client))
	browser := client.ActingAs(&writer)

	browser.From("/console/providers/github").Post("/console/connections/requests", url.Values{
		"provider":       {"github"},
		"name":           {"default"},
		"auth_type":      {"api_key"},
		"values[apiKey]": {"ghp-secret"},
	}).AssertRedirectBack()
	conn, err := model.Query[models.Connection]().
		Scope(models.ConnectionForWorkspace(ws.ID)).
		WhereEq("provider", "github").
		First(client.Context())
	if err != nil {
		t.Fatalf("created connection: %v", err)
	}
	if conn.AuthType != models.AuthAPIKey {
		t.Fatalf("auth type = %s, want api_key", conn.AuthType)
	}

	path := "/console/connections/" + strconv.FormatInt(conn.ID, 10) + "/credential"
	fields := url.Values{
		"auth_type":              {"custom_credential"},
		"values[appId]":          {"123"},
		"values[installationId]": {"456"},
		"values[privateKey]":     {"private-key-v2"},
	}
	stale := url.Values{"revision": {strconv.FormatInt(conn.Revision+1, 10)}}
	for key, values := range fields {
		stale[key] = values
	}
	browser.From("/console/providers/github").Post(path, stale).AssertRedirectBack()

	current, err := model.Query[models.Connection]().WhereEq("id", conn.ID).First(client.Context())
	if err != nil {
		t.Fatalf("connection after stale rotation: %v", err)
	}
	if current.Revision != conn.Revision || current.AuthType != models.AuthAPIKey {
		t.Fatalf("stale rotation changed connection to rev %d / %s", current.Revision, current.AuthType)
	}

	valid := url.Values{"revision": {strconv.FormatInt(conn.Revision, 10)}}
	for key, values := range fields {
		valid[key] = values
	}
	browser.From("/console/providers/github").Post(path, valid).AssertRedirectBack()
	updated, err := model.Query[models.Connection]().WhereEq("id", conn.ID).First(client.Context())
	if err != nil {
		t.Fatalf("rotated connection: %v", err)
	}
	if updated.Revision != conn.Revision+1 || updated.AuthType != models.AuthCustomCredential {
		t.Fatalf("rotation = rev %d / %s, want rev %d / custom_credential", updated.Revision, updated.AuthType, conn.Revision+1)
	}
	var stored map[string]string
	if err := json.Unmarshal([]byte(updated.CredentialJSON()), &stored); err != nil {
		t.Fatalf("rotated credential is not JSON values: %v (%q)", err, updated.CredentialJSON())
	}
	if stored["privateKey"] != "private-key-v2" || stored["apiKey"] != "" {
		t.Fatalf("rotated credential values = %+v", stored)
	}
	raw, err := db.From(client.Context()).SelectOne[string](client.Context(), "SELECT credentials FROM connections WHERE id = ?", conn.ID)
	if err != nil {
		t.Fatalf("raw rotated credentials: %v", err)
	}
	if strings.Contains(raw, "private-key-v2") {
		t.Fatal("plaintext rotated credential found in connections.credentials")
	}

	// Switching from a local credential to OAuth2 must not use the credential-only
	// rotation endpoint.
	browser.From("/console/providers/github").Post(path, url.Values{
		"revision":  {strconv.FormatInt(updated.Revision, 10)},
		"auth_type": {"oauth2"},
	}).AssertRedirectBack().AssertInvalid("auth_type")
}

func TestConsoleProviderRotationFromHostedOAuthQueuesCleanup(t *testing.T) {
	client, ws, _ := consoleProvisionedWorkspace(t)
	writer := client.Create(factories.User)
	memberWithRole(t, client, ws.ID, writer.ID, allPermissions(t, client))
	createManagedProject(t, client, "https://saas.example")

	conn := client.Create(factories.Connection, func(c *models.Connection) {
		c.WorkspaceID = ws.ID
		c.Provider = "github"
		c.Name = "hosted"
		c.AuthType = models.AuthOAuth2
		c.Source = models.ConnectionSourceSaas
		c.ManagedProjectID = new("mp_1")
		c.ProviderConfigID = new("pc_1")
		c.ExternalUserID = new("user_1")
		c.RemoteAccountID = new("remote_1")
		c.ProviderAccountID = new("account_1")
		c.Revision = 1
	})

	client.ActingAs(&writer).From("/console/providers/github").
		Post("/console/connections/"+strconv.FormatInt(conn.ID, 10)+"/credential", url.Values{
			"revision":       {"1"},
			"auth_type":      {"api_key"},
			"values[apiKey]": {"ghp-local"},
		}).AssertRedirectBack()

	updated, err := model.Query[models.Connection]().WhereEq("id", conn.ID).First(client.Context())
	if err != nil {
		t.Fatalf("rotated connection: %v", err)
	}
	if updated.AuthType != models.AuthAPIKey || updated.Source != models.ConnectionSourceSelfHosted ||
		updated.ManagedProjectID != nil || updated.ProviderConfigID != nil || updated.ExternalUserID != nil ||
		updated.RemoteAccountID != nil || updated.ProviderAccountID != nil {
		t.Fatalf("hosted references remain after local switch: %+v", updated)
	}
	cleanup, err := model.Query[models.SaasCleanup]().WhereEq("id", "account:mp_1:remote_1").First(client.Context())
	if err != nil {
		t.Fatalf("expected queued SaaS account cleanup: %v", err)
	}
	if cleanup.RemoteAccountID == nil || *cleanup.RemoteAccountID != "remote_1" {
		t.Fatalf("cleanup = %+v, want remote_1", cleanup)
	}
}

func TestConsoleProviderRotationRejectsUnknownProviderValues(t *testing.T) {
	client, ws, _ := consoleProvisionedWorkspace(t)
	writer := client.Create(factories.User)
	memberWithRole(t, client, ws.ID, writer.ID, allPermissions(t, client))

	conn := client.Create(factories.Connection, func(c *models.Connection) {
		c.WorkspaceID = ws.ID
		c.Provider = "removed-provider"
		c.Name = "default"
		c.AuthType = models.AuthAPIKey
		c.Revision = 1
	})

	client.ActingAs(&writer).From("/console/providers/removed-provider").
		Post("/console/connections/"+strconv.FormatInt(conn.ID, 10)+"/credential", url.Values{
			"revision":    {"1"},
			"auth_type":   {"oauth2"},
			"values[foo]": {"bar"},
		}).AssertRedirectBack().AssertInvalid("auth_type")
	client.ActingAs(&writer).From("/console/providers/removed-provider").
		Post("/console/connections/"+strconv.FormatInt(conn.ID, 10)+"/credential", url.Values{
			"revision":    {"1"},
			"values[foo]": {"bar"},
		}).AssertRedirectBack().AssertInvalid("values")
}
