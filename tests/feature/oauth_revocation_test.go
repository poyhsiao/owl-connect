package feature_test

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"go.laravel.com/config"
	"go.laravel.com/crypt"
	"go.laravel.com/db"
	"go.laravel.com/laraveltest"
	"go.laravel.com/model"

	"app/database/factories"
	"app/models"
	"app/services"
	"app/tests"
)

func newOAuthRevocationFixture(t *testing.T, provider, clientID, secret, credential string) (*laraveltest.Client, *models.Workspace, *models.Connection, *laraveltest.Client) {
	t.Helper()
	client := tests.New(t)
	client.Seed("database")
	ws := client.Create(factories.Workspace)
	owner := client.Create(factories.User)
	memberWithRole(t, client, ws.ID, owner.ID, allPermissions(t, client))

	if provider == "googledrive" {
		app := &models.OAuthApp{WorkspaceID: ws.ID, Provider: provider, Name: "default", ClientID: clientID}
		app.SetSecret(secret)
		if err := model.Create(client.Context(), app); err != nil {
			t.Fatalf("create oauth app: %v", err)
		}
	}
	connection := &models.Connection{
		WorkspaceID: ws.ID,
		Provider:    provider,
		Name:        "default",
		AuthType:    models.AuthOAuth2,
		Status:      models.ConnectionActive,
		Revision:    1,
		Source:      models.ConnectionSourceSelfHosted,
	}
	connection.SetCredentials(credential)
	if err := model.Create(client.Context(), connection); err != nil {
		t.Fatalf("create connection: %v", err)
	}

	return client, &ws, connection, client.ActingAs(&owner)
}

func oauthGoogleCredential(accessToken, refreshToken string) string {
	raw, _ := json.Marshal(map[string]any{
		"authType":             "oauth2",
		"accessToken":          accessToken,
		"refreshToken":         refreshToken,
		"tokenType":            "Bearer",
		"oauthAuthorizationId": "auth-1",
	})
	return string(raw)
}

// BDD local-oauth.feature scenario 33: retiring an OAuth2 Connection revokes
// the token using the provider's revocation endpoint and records the outcome.
func TestRetireOAuth2ConnectionRevokesToken(t *testing.T) {
	client, ws, connection, browser := newOAuthRevocationFixture(t, "googledrive", "drive-client", "drive-secret", oauthGoogleCredential("drive-access", "drive-refresh"))
	fake := &oauthFakeServer{respond: func(w http.ResponseWriter, r *http.Request, _ []byte) {
		if r.URL.Path == "/revoke" {
			w.WriteHeader(http.StatusOK)
			return
		}
		http.NotFound(w, r)
	}}
	httpServer := httptest.NewServer(fake)
	t.Cleanup(httpServer.Close)
	routeDefaultClient(t, httpServer)

	browser.From("/console/connections").Post("/console/connections/"+itoa(connection.ID)+"/retire", nil).AssertRedirect("/console/connections")

	requests := fake.recorded()
	if len(requests) != 1 {
		t.Fatalf("revocation requests = %d, want 1", len(requests))
	}
	revocation := requests[0]
	if revocation.Method != http.MethodPost || revocation.Path != "/revoke" ||
		!strings.HasPrefix(revocation.ContentType, "application/x-www-form-urlencoded") || revocation.Authorization != "" {
		t.Fatalf("revocation request = %+v", revocation)
	}
	form, err := url.ParseQuery(string(revocation.Body))
	if err != nil {
		t.Fatalf("parse revocation form: %v", err)
	}
	if form.Get("token") != "drive-refresh" || form.Get("token_type_hint") != "refresh_token" ||
		form.Get("client_id") != "drive-client" || form.Get("client_secret") != "drive-secret" {
		t.Fatalf("revocation form = %v", form)
	}

	ctx := client.Context()
	retired, err := model.Find[models.Connection](ctx, connection.ID)
	if err != nil {
		t.Fatalf("reload connection: %v", err)
	}
	if retired.Status != models.ConnectionRetired {
		t.Fatalf("connection status = %s, want retired", retired.Status)
	}
	retirement, err := model.Query[models.ConnectionRetirement]().Scope(models.ConnectionRetirementForWorkspace(ws.ID)).WhereEq("provider", "googledrive").First(ctx)
	if err != nil {
		t.Fatalf("retirement: %v", err)
	}
	if retirement.RevocationOutcome == nil || *retirement.RevocationOutcome != "done" {
		t.Fatalf("revocation outcome = %v, want done", retirement.RevocationOutcome)
	}

	page := browser.Get("/console/connections").AssertOK().AssertInertia("connections/Connections")
	page.AssertProp("retirements.0.revocation_outcome", "done")
}

// BDD local-oauth.feature scenario 33: a failed revocation does not block
// retirement and records failed.
func TestRetireOAuth2ConnectionRevocationFailureDoesNotBlock(t *testing.T) {
	client, ws, connection, browser := newOAuthRevocationFixture(t, "googledrive", "drive-client", "drive-secret", oauthGoogleCredential("drive-access", "drive-refresh"))
	fake := &oauthFakeServer{respond: func(w http.ResponseWriter, r *http.Request, _ []byte) {
		w.WriteHeader(http.StatusBadRequest)
		_, _ = io.WriteString(w, `{"error":"invalid_token","error_description":"drive-refresh drive-secret"}`)
	}}
	httpServer := httptest.NewServer(fake)
	t.Cleanup(httpServer.Close)
	routeDefaultClient(t, httpServer)

	browser.From("/console/connections").Post("/console/connections/"+itoa(connection.ID)+"/retire", nil).AssertRedirect("/console/connections")

	ctx := client.Context()
	retired, err := model.Find[models.Connection](ctx, connection.ID)
	if err != nil {
		t.Fatalf("reload connection: %v", err)
	}
	if retired.Status != models.ConnectionRetired {
		t.Fatalf("connection status = %s, want retired", retired.Status)
	}
	retirement, err := model.Query[models.ConnectionRetirement]().Scope(models.ConnectionRetirementForWorkspace(ws.ID)).WhereEq("provider", "googledrive").First(ctx)
	if err != nil {
		t.Fatalf("retirement: %v", err)
	}
	if retirement.RevocationOutcome == nil || *retirement.RevocationOutcome != "failed" {
		t.Fatalf("revocation outcome = %v, want failed", retirement.RevocationOutcome)
	}
	raw, err := db.From(ctx).SelectOne[string](ctx, "SELECT coalesce(revocation_outcome, '') FROM connection_retirements WHERE id = ?", retirement.ID)
	if err != nil || raw != "failed" {
		t.Fatalf("stored revocation outcome = %q err=%v", raw, err)
	}
	page := browser.Get("/console/connections").AssertOK().AssertInertia("connections/Connections")
	page.AssertProp("retirements.0.revocation_outcome", "failed")
}

// BDD local-oauth.feature scenario 33: providers without a revocation URL are
// recorded as unsupported.
func TestRetireOAuth2ConnectionWithoutRevocationURL(t *testing.T) {
	client, ws, connection, browser := newOAuthRevocationFixture(t, "airtable", "airtable-client", "", `{"authType":"oauth2","accessToken":"a","refreshToken":"r","tokenType":"Bearer"}`)
	browser.From("/console/connections").Post("/console/connections/"+itoa(connection.ID)+"/retire", nil).AssertRedirect("/console/connections")

	ctx := client.Context()
	retirement, err := model.Query[models.ConnectionRetirement]().Scope(models.ConnectionRetirementForWorkspace(ws.ID)).WhereEq("provider", "airtable").First(ctx)
	if err != nil {
		t.Fatalf("retirement: %v", err)
	}
	if retirement.RevocationOutcome == nil || *retirement.RevocationOutcome != "unsupported" {
		t.Fatalf("revocation outcome = %v, want unsupported", retirement.RevocationOutcome)
	}
}

// BDD local-oauth.feature scenario 33: an OAuth2 Connection with no token is
// skipped, and api_key retirement is unchanged.
func TestRetireOAuth2WithoutTokenAndAPIKeyUnchanged(t *testing.T) {
	client, ws, connection, browser := newOAuthRevocationFixture(t, "googledrive", "drive-client", "drive-secret", `{"authType":"oauth2","tokenType":"Bearer"}`)
	fake := &oauthFakeServer{respond: func(w http.ResponseWriter, r *http.Request, _ []byte) {
		t.Errorf("unexpected revocation call %s", r.URL.Path)
		http.NotFound(w, r)
	}}
	httpServer := httptest.NewServer(fake)
	t.Cleanup(httpServer.Close)
	routeDefaultClient(t, httpServer)

	browser.From("/console/connections").Post("/console/connections/"+itoa(connection.ID)+"/retire", nil).AssertRedirect("/console/connections")
	ctx := client.Context()
	retirement, err := model.Query[models.ConnectionRetirement]().Scope(models.ConnectionRetirementForWorkspace(ws.ID)).WhereEq("provider", "googledrive").First(ctx)
	if err != nil {
		t.Fatalf("retirement: %v", err)
	}
	if retirement.RevocationOutcome == nil || *retirement.RevocationOutcome != "skipped" {
		t.Fatalf("revocation outcome = %v, want skipped", retirement.RevocationOutcome)
	}

	apiKey := client.Create(factories.Connection, func(c *models.Connection) {
		c.WorkspaceID = ws.ID
		c.Provider = "example"
		c.Name = "key"
		c.AuthType = models.AuthAPIKey
	})
	browser.From("/console/connections").Post("/console/connections/"+itoa(apiKey.ID)+"/retire", nil).AssertRedirect("/console/connections")
	apiKeyRetirement, err := model.Query[models.ConnectionRetirement]().Scope(models.ConnectionRetirementForWorkspace(ws.ID)).WhereEq("provider", "example").First(ctx)
	if err != nil {
		t.Fatalf("api_key retirement: %v", err)
	}
	if apiKeyRetirement.RevocationOutcome != nil {
		t.Fatalf("api_key revocation outcome = %v, want nil", apiKeyRetirement.RevocationOutcome)
	}
	if calls := len(fake.recorded()); calls != 0 {
		t.Fatalf("revocation endpoint calls = %d, want 0", calls)
	}
}

// BDD local-oauth.feature scenario 33: retiring an OAuth2 Connection revokes
// the latest stored credential even when it changed while retirement started.
func TestRetireOAuth2ConnectionRevokesLatestCredential(t *testing.T) {
	client, ws, connection, _ := newOAuthRevocationFixture(t, "googledrive", "drive-client", "drive-secret", oauthGoogleCredential("drive-access", "drive-refresh"))
	fake := &oauthFakeServer{respond: func(w http.ResponseWriter, r *http.Request, _ []byte) {
		w.WriteHeader(http.StatusOK)
	}}
	httpServer := httptest.NewServer(fake)
	t.Cleanup(httpServer.Close)
	routeDefaultClient(t, httpServer)

	ctx := client.Context()
	refreshed := oauthGoogleCredential("new-access", "new-refresh")
	cfg := config.From(ctx)
	encrypter, err := crypt.New(cfg.App.Key, cfg.App.Cipher, cfg.App.PreviousKeys...)
	if err != nil {
		t.Fatalf("encrypter: %v", err)
	}
	encrypted, err := crypt.NewEncrypted(refreshed).Encrypt(encrypter)
	if err != nil {
		t.Fatalf("encrypt refreshed credential: %v", err)
	}
	if _, err := db.Exec(ctx, `
		create function test_rotate_credentials_before_retire() returns trigger as $fn$
		begin
			new.credentials := '`+strings.ReplaceAll(encrypted, "'", "''")+`';
			new.revision := old.revision + 1;
			return new;
		end;
		$fn$ language plpgsql`); err != nil {
		t.Fatalf("create trigger function: %v", err)
	}
	if _, err := db.Exec(ctx, `
		create trigger test_rotate_credentials_before_retire
		before update on connections
		for each row
		when (old.status is distinct from 'retired' and new.status = 'retired')
		execute function test_rotate_credentials_before_retire()`); err != nil {
		t.Fatalf("create trigger: %v", err)
	}

	retirement, err := services.From(ctx).Connections.RetireConnection(ctx, ws.ID, connection.ID, 0, "retire after refresh")
	if err != nil {
		t.Fatalf("retire: %v", err)
	}
	if retirement.RevocationOutcome == nil || *retirement.RevocationOutcome != "done" {
		t.Fatalf("revocation outcome = %v, want done", retirement.RevocationOutcome)
	}
	requests := fake.recorded()
	if len(requests) != 1 {
		t.Fatalf("revocation requests = %d, want 1", len(requests))
	}
	form, err := url.ParseQuery(string(requests[0].Body))
	if err != nil {
		t.Fatalf("parse revocation form: %v", err)
	}
	if form.Get("token") != "new-refresh" {
		t.Fatalf("revoked token = %q, want the latest refresh token", form.Get("token"))
	}
}

// BDD local-oauth.feature scenario 33: revocation timeout does not block
// retirement.
func TestRetireOAuth2ConnectionRevocationTimeoutDoesNotBlock(t *testing.T) {
	client, ws, connection, _ := newOAuthRevocationFixture(t, "googledrive", "drive-client", "drive-secret", oauthGoogleCredential("drive-access", "drive-refresh"))
	released := make(chan struct{})
	stop := make(chan struct{})
	fake := &oauthFakeServer{respond: func(w http.ResponseWriter, r *http.Request, _ []byte) {
		select {
		case <-r.Context().Done():
			close(released)
		case <-stop:
		}
	}}
	httpServer := httptest.NewServer(fake)
	t.Cleanup(func() {
		close(stop)
		httpServer.Close()
	})
	routeDefaultClient(t, httpServer)

	ctx := client.Context()
	started := time.Now()
	retirement, err := services.From(ctx).Connections.RetireConnection(ctx, ws.ID, connection.ID, 0, "retire timeout")
	if err != nil {
		t.Fatalf("retire: %v", err)
	}
	if retirement.RevocationOutcome == nil || *retirement.RevocationOutcome != "failed" {
		t.Fatalf("revocation outcome = %v, want failed", retirement.RevocationOutcome)
	}
	if elapsed := time.Since(started); elapsed > 8*time.Second {
		t.Fatalf("retirement took %s, want a bounded revocation timeout", elapsed)
	}
	select {
	case <-released:
	case <-time.After(time.Second):
		t.Fatal("revocation request was not cancelled by its timeout")
	}
	retired, err := model.Find[models.Connection](ctx, connection.ID)
	if err != nil || retired.Status != models.ConnectionRetired {
		t.Fatalf("connection = %+v err=%v, want retired", retired, err)
	}
}
