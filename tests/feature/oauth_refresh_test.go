package feature_test

import (
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"go.laravel.com/db"
	"go.laravel.com/laraveltest"
	"go.laravel.com/model"

	"app/database/factories"
	"app/models"
	"app/services"
	"app/services/catalog"
	"app/services/runtime"
	"app/tests"
)

type oauthRuntimeFixture struct {
	client     *laraveltest.Client
	workspace  *models.Workspace
	app        *models.OAuthApp
	connection *models.Connection
	token      *models.RuntimeToken
	plain      string
}

func newOAuthRuntimeFixture(t *testing.T, accessToken, refreshToken string, expiresAt time.Time) *oauthRuntimeFixture {
	t.Helper()
	client := tests.New(t)
	client.Seed("database")
	ws := client.Create(factories.Workspace)

	app := &models.OAuthApp{WorkspaceID: ws.ID, Provider: "airtable", Name: "default", ClientID: "airtable-client-id"}
	app.SetSecret("airtable-client-secret")
	if err := model.Create(client.Context(), app); err != nil {
		t.Fatalf("create oauth app: %v", err)
	}

	credential := map[string]any{
		"authType":             "oauth2",
		"accessToken":          accessToken,
		"refreshToken":         refreshToken,
		"tokenType":            "Bearer",
		"expiresAt":            expiresAt.UTC().Format(time.RFC3339),
		"expiresIn":            3600,
		"scopes":               []string{"data.records:read"},
		"oauthAuthorizationId": "auth-1",
		"oauthAppId":           app.ID,
	}
	raw, err := json.Marshal(credential)
	if err != nil {
		t.Fatalf("encode credential: %v", err)
	}
	connection := &models.Connection{
		WorkspaceID: ws.ID,
		Provider:    "airtable",
		Name:        "default",
		AuthType:    models.AuthOAuth2,
		Status:      models.ConnectionActive,
		Revision:    1,
		Source:      models.ConnectionSourceSelfHosted,
	}
	connection.SetCredentials(string(raw))
	if err := model.Create(client.Context(), connection); err != nil {
		t.Fatalf("create connection: %v", err)
	}

	token, plain, err := runtime.IssueRuntimeToken(client.Context(), ws.ID, runtime.IssueRuntimeTokenInput{Name: "agent"})
	if err != nil {
		t.Fatalf("issue runtime token: %v", err)
	}

	return &oauthRuntimeFixture{
		client:     client,
		workspace:  &ws,
		app:        app,
		connection: connection,
		token:      token,
		plain:      plain,
	}
}

// BDD local-oauth.feature scenario 24: an expired OAuth2 token refreshes
// transparently and the refreshed token is persisted and used.
func TestRuntimeOAuthRefreshOnExpiredToken(t *testing.T) {
	fixture := newOAuthRuntimeFixture(t, "old-access", "old-refresh", time.Now().Add(30*time.Second))
	ctx := fixture.client.Context()
	fake := &oauthFakeServer{respond: func(w http.ResponseWriter, r *http.Request, _ []byte) {
		switch r.URL.Path {
		case "/oauth2/v1/token":
			_, _ = io.WriteString(w, `{"access_token":"fresh-access","refresh_token":"fresh-refresh","token_type":"Bearer","expires_in":3600}`)
		case "/v0/meta/bases":
			_, _ = io.WriteString(w, `{"bases":[]}`)
		default:
			http.NotFound(w, r)
		}
	}}
	httpServer := httptest.NewServer(fake)
	t.Cleanup(httpServer.Close)
	routeDefaultClient(t, httpServer)

	response := fixture.client.WithToken(fixture.plain).PostJSON("/v1/actions/airtable.list_bases", map[string]any{"input": map[string]any{}})
	response.AssertStatus(http.StatusOK)
	for _, secret := range []string{"old-access", "old-refresh", "fresh-access", "fresh-refresh", "airtable-client-secret"} {
		if strings.Contains(response.Body, secret) {
			t.Fatalf("response leaked %q: %s", secret, response.Body)
		}
	}

	var tokenRequest oauthRecordedRequest
	var apiRequest oauthRecordedRequest
	for _, request := range fake.recorded() {
		switch request.Path {
		case "/oauth2/v1/token":
			tokenRequest = request
		case "/v0/meta/bases":
			apiRequest = request
		}
	}
	if tokenRequest.Method != http.MethodPost {
		t.Fatalf("token request = %+v", tokenRequest)
	}
	expectedBasic := "Basic " + base64.StdEncoding.EncodeToString([]byte("airtable-client-id:airtable-client-secret"))
	if tokenRequest.Authorization != expectedBasic {
		t.Fatalf("token Authorization = %q, want %q", tokenRequest.Authorization, expectedBasic)
	}
	form, err := url.ParseQuery(string(tokenRequest.Body))
	if err != nil {
		t.Fatalf("parse refresh form: %v", err)
	}
	if form.Get("grant_type") != "refresh_token" || form.Get("refresh_token") != "old-refresh" || form.Has("client_secret") {
		t.Fatalf("refresh form = %v", form)
	}
	if apiRequest.Authorization != "Bearer fresh-access" {
		t.Fatalf("API Authorization = %q, want Bearer fresh-access", apiRequest.Authorization)
	}

	connection, err := model.Find[models.Connection](ctx, fixture.connection.ID)
	if err != nil {
		t.Fatalf("reload connection: %v", err)
	}
	if connection.Revision != 2 || connection.Status != models.ConnectionActive {
		t.Fatalf("connection = revision %d status %s", connection.Revision, connection.Status)
	}
	var credential map[string]any
	if err := json.Unmarshal([]byte(connection.CredentialJSON()), &credential); err != nil {
		t.Fatalf("decode credential: %v", err)
	}
	if credential["accessToken"] != "fresh-access" || credential["refreshToken"] != "fresh-refresh" {
		t.Fatalf("stored credential = %v", credential)
	}
	if credential["oauthAuthorizationId"] != "auth-1" || credential["oauthAppId"] != float64(fixture.app.ID) {
		t.Fatalf("stored credential identity = %v", credential)
	}
	raw, err := db.From(ctx).SelectOne[string](ctx, "SELECT credentials FROM connections WHERE id = ?", fixture.connection.ID)
	if err != nil {
		t.Fatalf("raw credentials: %v", err)
	}
	if strings.Contains(raw, "fresh-access") || strings.Contains(raw, "fresh-refresh") {
		t.Fatalf("credentials column holds plaintext token: %q", raw)
	}

	run, err := model.Query[models.Run]().Scope(models.RunForWorkspace(fixture.workspace.ID)).OrderByDesc("id").First(ctx)
	if err != nil {
		t.Fatalf("run: %v", err)
	}
	if run.Status != models.RunSuccess {
		t.Fatalf("run status = %s, error = %v", run.Status, run.ErrorMessage)
	}
	runText := runTextOf(run)
	for _, secret := range []string{"old-access", "old-refresh", "fresh-access", "fresh-refresh", "airtable-client-secret"} {
		if strings.Contains(runText, secret) {
			t.Fatalf("run audit leaked %q: %s", secret, runText)
		}
	}
	reference, err := model.Query[models.RunConnectionReference]().WhereEq("run_id", run.ID).First(ctx)
	if err != nil {
		t.Fatalf("run connection reference: %v", err)
	}
	if reference.Revision != 2 {
		t.Fatalf("run pinned revision = %d, want 2", reference.Revision)
	}
}

func runTextOf(run models.Run) string {
	parts := []string{}
	for _, value := range []*string{run.InputSummary, run.OutputSummary, run.ErrorMessage} {
		if value != nil {
			parts = append(parts, *value)
		}
	}

	return strings.Join(parts, "\n")
}

// BDD local-oauth.feature scenario 25: concurrent calls on one connection
// trigger a single refresh.
func TestRuntimeOAuthRefreshSingleFlight(t *testing.T) {
	fixture := newOAuthRuntimeFixture(t, "old-access", "shared-refresh", time.Now().Add(-time.Minute))
	rt := services.From(fixture.client.Context()).Runtime
	token := fixture.token

	started := make(chan struct{})
	release := make(chan struct{})
	var once sync.Once
	var tokenCalls atomic.Int64
	fake := &oauthFakeServer{respond: func(w http.ResponseWriter, r *http.Request, _ []byte) {
		switch r.URL.Path {
		case "/oauth2/v1/token":
			tokenCalls.Add(1)
			once.Do(func() { close(started) })
			<-release
			_, _ = io.WriteString(w, `{"access_token":"fresh-access","refresh_token":"fresh-refresh","token_type":"Bearer","expires_in":3600}`)
		case "/v0/meta/bases":
			_, _ = io.WriteString(w, `{"bases":[]}`)
		default:
			http.NotFound(w, r)
		}
	}}
	httpServer := httptest.NewServer(fake)
	t.Cleanup(httpServer.Close)
	routeDefaultClient(t, httpServer)

	input := runtime.ExecuteActionInput{ActionID: "airtable.list_bases", Input: map[string]any{}}
	type outcome struct {
		result runtime.ExecuteActionResult
		err    error
	}
	results := make(chan outcome, 2)
	ctx1 := fixture.client.Context()
	ctx2 := fixture.client.Context()
	go func() {
		result, err := rt.ExecuteAction(ctx1, token, input)
		results <- outcome{result, err}
	}()
	<-started
	go func() {
		result, err := rt.ExecuteAction(ctx2, token, input)
		results <- outcome{result, err}
	}()
	time.Sleep(100 * time.Millisecond)
	close(release)
	for i := 0; i < 2; i++ {
		got := <-results
		if got.err != nil || got.result.Status != 200 {
			t.Fatalf("concurrent action %d = %+v, err=%v", i, got.result, got.err)
		}
	}
	if calls := tokenCalls.Load(); calls != 1 {
		t.Fatalf("token endpoint calls = %d, want 1", calls)
	}

	connection, err := model.Find[models.Connection](fixture.client.Context(), fixture.connection.ID)
	if err != nil {
		t.Fatalf("reload connection: %v", err)
	}
	if connection.Revision != 2 {
		t.Fatalf("connection revision = %d, want 2", connection.Revision)
	}
}

// BDD local-oauth.feature scenario 25: a caller that loaded a stale Connection
// before another request refreshed it reuses the fresh credential instead of
// spending the old refresh token again.
func TestRuntimeOAuthRefreshReusesFreshCredentialForStaleLoader(t *testing.T) {
	fixture := newOAuthRuntimeFixture(t, "old-access", "old-refresh", time.Now().Add(-time.Minute))
	ctx := fixture.client.Context()
	stale := *fixture.connection

	current, err := model.Find[models.Connection](ctx, fixture.connection.ID)
	if err != nil {
		t.Fatalf("reload connection: %v", err)
	}
	freshCredential := map[string]any{
		"authType":             "oauth2",
		"accessToken":          "fresh-access",
		"refreshToken":         "fresh-refresh",
		"tokenType":            "Bearer",
		"expiresAt":            time.Now().Add(time.Hour).UTC().Format(time.RFC3339),
		"scopes":               []string{"data.records:read"},
		"oauthAuthorizationId": "auth-1",
		"oauthAppId":           fixture.app.ID,
	}
	raw, _ := json.Marshal(freshCredential)
	current.Credentials = nil
	if err := model.Update(ctx, &current, db.Values{"credentials": string(raw), "revision": current.Revision + 1}); err != nil {
		t.Fatalf("persist concurrent refresh: %v", err)
	}

	fake := &oauthFakeServer{respond: func(w http.ResponseWriter, r *http.Request, _ []byte) {
		t.Errorf("stale loader called token endpoint %s", r.URL.Path)
		http.Error(w, "unexpected", http.StatusInternalServerError)
	}}
	httpServer := httptest.NewServer(fake)
	t.Cleanup(httpServer.Close)
	routeDefaultClient(t, httpServer)

	provider, ok := catalog.DefaultCatalog().Provider("airtable")
	if !ok {
		t.Fatal("airtable provider missing")
	}
	resolved, credentials, err := services.From(ctx).Connections.ResolveCredential(ctx, &stale, provider)
	if err != nil {
		t.Fatalf("resolve stale credential: %v", err)
	}
	if calls := len(fake.recorded()); calls != 0 {
		t.Fatalf("token endpoint calls = %d, want 0", calls)
	}
	if resolved.Revision != 2 {
		t.Fatalf("resolved revision = %d, want 2", resolved.Revision)
	}
	var resolvedCredential map[string]any
	if err := json.Unmarshal([]byte(credentials), &resolvedCredential); err != nil {
		t.Fatalf("decode resolved credential: %v", err)
	}
	if resolvedCredential["accessToken"] != "fresh-access" || resolvedCredential["refreshToken"] != "fresh-refresh" {
		t.Fatalf("resolved credential = %v, want fresh tokens", resolvedCredential)
	}
}

// BDD local-oauth.feature scenario 26: invalid_grant marks the Connection
// reauth_required and returns oauth_reauth_required.
func TestRuntimeOAuthInvalidGrantMarksReauthRequired(t *testing.T) {
	fixture := newOAuthRuntimeFixture(t, "old-access", "revoked-refresh", time.Now().Add(-time.Minute))
	ctx := fixture.client.Context()
	beforeRaw, err := db.From(ctx).SelectOne[string](ctx, "SELECT credentials FROM connections WHERE id = ?", fixture.connection.ID)
	if err != nil {
		t.Fatalf("raw credentials before: %v", err)
	}
	var tokenCalls atomic.Int64
	fake := &oauthFakeServer{respond: func(w http.ResponseWriter, r *http.Request, _ []byte) {
		if r.URL.Path != "/oauth2/v1/token" {
			t.Errorf("unexpected provider call %s", r.URL.Path)
			http.NotFound(w, r)
			return
		}
		tokenCalls.Add(1)
		w.WriteHeader(http.StatusBadRequest)
		_, _ = io.WriteString(w, `{"error":"invalid_grant","error_description":"refresh token revoked for airtable-client-secret"}`)
	}}
	httpServer := httptest.NewServer(fake)
	t.Cleanup(httpServer.Close)
	routeDefaultClient(t, httpServer)

	response := fixture.client.WithToken(fixture.plain).PostJSON("/v1/actions/airtable.list_bases", map[string]any{"input": map[string]any{}})
	response.AssertStatus(http.StatusConflict)
	if !strings.Contains(response.Body, "oauth_reauth_required") {
		t.Fatalf("body = %s, want oauth_reauth_required", response.Body)
	}
	if strings.Contains(response.Body, "airtable-client-secret") || strings.Contains(response.Body, "revoked-refresh") {
		t.Fatalf("response leaked secret: %s", response.Body)
	}

	connection, err := model.Find[models.Connection](ctx, fixture.connection.ID)
	if err != nil {
		t.Fatalf("reload connection: %v", err)
	}
	if connection.Status != models.ConnectionReauthRequired || connection.Revision != 1 {
		t.Fatalf("connection = status %s revision %d, want reauth_required revision 1", connection.Status, connection.Revision)
	}
	afterRaw, err := db.From(ctx).SelectOne[string](ctx, "SELECT credentials FROM connections WHERE id = ?", fixture.connection.ID)
	if err != nil {
		t.Fatalf("raw credentials after: %v", err)
	}
	if afterRaw != beforeRaw {
		t.Fatal("invalid_grant modified the stored credential")
	}

	// A reauth_required Connection fails fast without spending another refresh.
	second := fixture.client.WithToken(fixture.plain).PostJSON("/v1/actions/airtable.list_bases", map[string]any{"input": map[string]any{}})
	second.AssertStatus(http.StatusConflict)
	if !strings.Contains(second.Body, "oauth_reauth_required") {
		t.Fatalf("second body = %s, want oauth_reauth_required", second.Body)
	}
	if calls := tokenCalls.Load(); calls != 1 {
		t.Fatalf("token endpoint calls = %d, want 1", calls)
	}
	run, err := model.Query[models.Run]().Scope(models.RunForWorkspace(fixture.workspace.ID)).OrderByDesc("id").First(ctx)
	if err != nil {
		t.Fatalf("run: %v", err)
	}
	if run.Status != models.RunFailed || run.ErrorMessage == nil || !strings.Contains(*run.ErrorMessage, "oauth_reauth_required") ||
		strings.Contains(runTextOf(run), "airtable-client-secret") || strings.Contains(runTextOf(run), "revoked-refresh") {
		t.Fatalf("failed run = %+v", run)
	}
}

// BDD local-oauth.feature scenario 27: expired token without a refresh token.
func TestRuntimeOAuthExpiredWithoutRefreshToken(t *testing.T) {
	fixture := newOAuthRuntimeFixture(t, "old-access", "", time.Now().Add(-time.Minute))
	fake := &oauthFakeServer{respond: func(w http.ResponseWriter, r *http.Request, _ []byte) {
		t.Errorf("unexpected provider call %s", r.URL.Path)
		http.NotFound(w, r)
	}}
	httpServer := httptest.NewServer(fake)
	t.Cleanup(httpServer.Close)
	routeDefaultClient(t, httpServer)

	response := fixture.client.WithToken(fixture.plain).PostJSON("/v1/actions/airtable.list_bases", map[string]any{"input": map[string]any{}})
	response.AssertStatus(http.StatusConflict)
	if !strings.Contains(response.Body, "oauth_token_expired") {
		t.Fatalf("body = %s, want oauth_token_expired", response.Body)
	}
	if len(fake.recorded()) != 0 {
		t.Fatalf("provider was called: %+v", fake.recorded())
	}
	connection, err := model.Find[models.Connection](fixture.client.Context(), fixture.connection.ID)
	if err != nil {
		t.Fatalf("reload connection: %v", err)
	}
	if connection.Status != models.ConnectionActive || connection.Revision != 1 {
		t.Fatalf("connection = %+v, want active revision 1", connection)
	}
}

// BDD local-oauth.feature scenario 28: a deleted OAuth App makes refresh fail
// with oauth_client_config_required while the Connection stays active.
func TestRuntimeOAuthMissingOAuthApp(t *testing.T) {
	fixture := newOAuthRuntimeFixture(t, "old-access", "old-refresh", time.Now().Add(-time.Minute))
	if err := model.Delete(fixture.client.Context(), fixture.app); err != nil {
		t.Fatalf("delete oauth app: %v", err)
	}
	fake := &oauthFakeServer{respond: func(w http.ResponseWriter, r *http.Request, _ []byte) {
		t.Errorf("unexpected provider call %s", r.URL.Path)
		http.NotFound(w, r)
	}}
	httpServer := httptest.NewServer(fake)
	t.Cleanup(httpServer.Close)
	routeDefaultClient(t, httpServer)

	response := fixture.client.WithToken(fixture.plain).PostJSON("/v1/actions/airtable.list_bases", map[string]any{"input": map[string]any{}})
	response.AssertStatus(http.StatusUnprocessableEntity)
	if !strings.Contains(response.Body, "oauth_client_config_required") {
		t.Fatalf("body = %s, want oauth_client_config_required", response.Body)
	}
	connection, err := model.Find[models.Connection](fixture.client.Context(), fixture.connection.ID)
	if err != nil {
		t.Fatalf("reload connection: %v", err)
	}
	if connection.Status != models.ConnectionActive || connection.Revision != 1 {
		t.Fatalf("connection = %+v, want active revision 1", connection)
	}
}

// BDD local-oauth.feature scenario 29: a transient refresh failure leaves the
// Connection active and returns oauth_token_refresh_failed.
func TestRuntimeOAuthTransientRefreshFailure(t *testing.T) {
	fixture := newOAuthRuntimeFixture(t, "old-access", "old-refresh", time.Now().Add(-time.Minute))
	ctx := fixture.client.Context()
	beforeRaw, err := db.From(ctx).SelectOne[string](ctx, "SELECT credentials FROM connections WHERE id = ?", fixture.connection.ID)
	if err != nil {
		t.Fatalf("raw credentials before: %v", err)
	}
	fake := &oauthFakeServer{respond: func(w http.ResponseWriter, r *http.Request, _ []byte) {
		if r.URL.Path != "/oauth2/v1/token" {
			http.NotFound(w, r)
			return
		}
		w.WriteHeader(http.StatusBadGateway)
		_, _ = io.WriteString(w, "upstream failed old-refresh airtable-client-secret")
	}}
	httpServer := httptest.NewServer(fake)
	t.Cleanup(httpServer.Close)
	routeDefaultClient(t, httpServer)

	response := fixture.client.WithToken(fixture.plain).PostJSON("/v1/actions/airtable.list_bases", map[string]any{"input": map[string]any{}})
	response.AssertStatus(http.StatusConflict)
	if !strings.Contains(response.Body, "oauth_token_refresh_failed") {
		t.Fatalf("body = %s, want oauth_token_refresh_failed", response.Body)
	}
	for _, secret := range []string{"old-refresh", "airtable-client-secret"} {
		if strings.Contains(response.Body, secret) {
			t.Fatalf("response leaked %q: %s", secret, response.Body)
		}
	}
	connection, err := model.Find[models.Connection](ctx, fixture.connection.ID)
	if err != nil {
		t.Fatalf("reload connection: %v", err)
	}
	if connection.Status != models.ConnectionActive || connection.Revision != 1 {
		t.Fatalf("connection = %+v, want active revision 1", connection)
	}
	afterRaw, err := db.From(ctx).SelectOne[string](ctx, "SELECT credentials FROM connections WHERE id = ?", fixture.connection.ID)
	if err != nil {
		t.Fatalf("raw credentials after: %v", err)
	}
	if afterRaw != beforeRaw {
		t.Fatal("transient failure modified the stored credential")
	}
	run, err := model.Query[models.Run]().Scope(models.RunForWorkspace(fixture.workspace.ID)).OrderByDesc("id").First(ctx)
	if err != nil {
		t.Fatalf("run: %v", err)
	}
	for _, secret := range []string{"old-refresh", "airtable-client-secret"} {
		if strings.Contains(runTextOf(run), secret) {
			t.Fatalf("run audit leaked %q: %s", secret, runTextOf(run))
		}
	}
}

// BDD local-oauth.feature scenario 30: a refresh retries against the latest
// revision and clears a concurrent reauth_required mark without overwriting
// unrelated fields.
func TestRuntimeOAuthRefreshRevisionSafeRetry(t *testing.T) {
	fixture := newOAuthRuntimeFixture(t, "old-access", "old-refresh", time.Now().Add(-time.Minute))
	ctx := fixture.client.Context()
	fake := &oauthFakeServer{respond: func(w http.ResponseWriter, r *http.Request, _ []byte) {
		if r.URL.Path == "/oauth2/v1/token" {
			if _, err := db.Exec(ctx, "UPDATE connections SET revision = revision + 1, metadata = ?, status = ? WHERE id = ?",
				"concurrent-metadata", string(models.ConnectionReauthRequired), fixture.connection.ID); err != nil {
				t.Errorf("concurrent update: %v", err)
			}
			_, _ = io.WriteString(w, `{"access_token":"fresh-access","refresh_token":"fresh-refresh","token_type":"Bearer","expires_in":3600}`)
			return
		}
		_, _ = io.WriteString(w, `{"bases":[]}`)
	}}
	httpServer := httptest.NewServer(fake)
	t.Cleanup(httpServer.Close)
	routeDefaultClient(t, httpServer)

	response := fixture.client.WithToken(fixture.plain).PostJSON("/v1/actions/airtable.list_bases", map[string]any{"input": map[string]any{}})
	response.AssertStatus(http.StatusOK)

	connection, err := model.Find[models.Connection](ctx, fixture.connection.ID)
	if err != nil {
		t.Fatalf("reload connection: %v", err)
	}
	if connection.Revision != 3 || connection.Status != models.ConnectionActive {
		t.Fatalf("connection = revision %d status %s, want revision 3 active", connection.Revision, connection.Status)
	}
	if connection.Metadata == nil || *connection.Metadata != "concurrent-metadata" {
		t.Fatalf("concurrent metadata was overwritten: %v", connection.Metadata)
	}
	var credential map[string]any
	if err := json.Unmarshal([]byte(connection.CredentialJSON()), &credential); err != nil {
		t.Fatalf("decode credential: %v", err)
	}
	if credential["accessToken"] != "fresh-access" {
		t.Fatalf("credential = %v, want fresh-access", credential)
	}
}

// BDD local-oauth.feature scenario 31: a refresh never overwrites a newer
// authorization that landed while it was in flight.
func TestRuntimeOAuthRefreshDoesNotOverwriteNewAuthorization(t *testing.T) {
	fixture := newOAuthRuntimeFixture(t, "old-access", "old-refresh", time.Now().Add(-time.Minute))
	ctx := fixture.client.Context()
	fake := &oauthFakeServer{respond: func(w http.ResponseWriter, r *http.Request, _ []byte) {
		if r.URL.Path == "/oauth2/v1/token" {
			current, err := model.Find[models.Connection](ctx, fixture.connection.ID)
			if err != nil {
				t.Errorf("reload for concurrent authorization: %v", err)
			} else {
				newCredential := map[string]any{
					"authType": "oauth2", "accessToken": "new-auth-access", "refreshToken": "new-auth-refresh",
					"tokenType": "Bearer", "expiresAt": time.Now().Add(time.Hour).UTC().Format(time.RFC3339),
					"oauthAuthorizationId": "auth-2", "oauthAppId": fixture.app.ID,
				}
				raw, _ := json.Marshal(newCredential)
				current.Credentials = nil
				if err := model.Update(ctx, &current, db.Values{"credentials": string(raw), "revision": current.Revision + 1}); err != nil {
					t.Errorf("concurrent authorization update: %v", err)
				}
			}
			_, _ = io.WriteString(w, `{"access_token":"stale-refresh-access","refresh_token":"stale-refresh-token","token_type":"Bearer","expires_in":3600}`)
			return
		}
		_, _ = io.WriteString(w, `{"bases":[]}`)
	}}
	httpServer := httptest.NewServer(fake)
	t.Cleanup(httpServer.Close)
	routeDefaultClient(t, httpServer)

	response := fixture.client.WithToken(fixture.plain).PostJSON("/v1/actions/airtable.list_bases", map[string]any{"input": map[string]any{}})
	response.AssertStatus(http.StatusConflict)
	if !strings.Contains(response.Body, "oauth_token_refresh_failed") {
		t.Fatalf("body = %s, want oauth_token_refresh_failed", response.Body)
	}

	connection, err := model.Find[models.Connection](ctx, fixture.connection.ID)
	if err != nil {
		t.Fatalf("reload connection: %v", err)
	}
	if connection.Revision != 2 {
		t.Fatalf("connection revision = %d, want 2", connection.Revision)
	}
	var credential map[string]any
	if err := json.Unmarshal([]byte(connection.CredentialJSON()), &credential); err != nil {
		t.Fatalf("decode credential: %v", err)
	}
	if credential["accessToken"] != "new-auth-access" || credential["refreshToken"] != "new-auth-refresh" || credential["oauthAuthorizationId"] != "auth-2" {
		t.Fatalf("new authorization was overwritten: %v", credential)
	}
}

// BDD local-oauth.feature scenario 32: reauthorizing a reauth_required
// Connection restores it to active with the refreshed credential.
func TestOAuthReauthorizationRestoresActiveConnection(t *testing.T) {
	fixture := newOAuthRuntimeFixture(t, "old-access", "old-refresh", time.Now().Add(-time.Minute))
	ctx := fixture.client.Context()
	connection, err := model.Find[models.Connection](ctx, fixture.connection.ID)
	if err != nil {
		t.Fatalf("reload connection: %v", err)
	}
	if err := model.Update(ctx, &connection, db.Values{"status": models.ConnectionReauthRequired}); err != nil {
		t.Fatalf("mark reauth_required: %v", err)
	}
	owner := fixture.client.Create(factories.User)
	memberWithRole(t, fixture.client, fixture.workspace.ID, owner.ID, allPermissions(t, fixture.client))
	browser := fixture.client.ActingAs(&owner)

	fake := &oauthFakeServer{respond: func(w http.ResponseWriter, r *http.Request, _ []byte) {
		if r.URL.Path != "/oauth2/v1/token" {
			http.NotFound(w, r)
			return
		}
		_, _ = io.WriteString(w, `{"access_token":"reauth-access","refresh_token":"reauth-refresh","token_type":"Bearer","expires_in":3600}`)
	}}
	httpServer := httptest.NewServer(fake)
	t.Cleanup(httpServer.Close)
	routeDefaultClient(t, httpServer)

	_, state := startOAuthConnectionRequest(t, browser, "airtable", "default", "")
	browser.Get("/oauth/callback?code=reauth-code&state=" + url.QueryEscape(state)).AssertRedirect("/console/connections")

	restored, err := model.Find[models.Connection](ctx, fixture.connection.ID)
	if err != nil {
		t.Fatalf("reload restored connection: %v", err)
	}
	if restored.Status != models.ConnectionActive || restored.Revision != 2 || restored.AuthType != models.AuthOAuth2 {
		t.Fatalf("restored connection = status %s revision %d auth %s", restored.Status, restored.Revision, restored.AuthType)
	}
	var credential map[string]any
	if err := json.Unmarshal([]byte(restored.CredentialJSON()), &credential); err != nil {
		t.Fatalf("decode credential: %v", err)
	}
	if credential["accessToken"] != "reauth-access" || credential["refreshToken"] != "reauth-refresh" {
		t.Fatalf("restored credential = %v", credential)
	}
}
