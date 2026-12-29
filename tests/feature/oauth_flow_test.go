package feature_test

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"go.laravel.com/db"
	"go.laravel.com/laraveltest"
	"go.laravel.com/model"

	"app/database/factories"
	"app/models"
	"app/services"
	"app/services/contract"
	"app/tests"
)

type oauthRecordedRequest struct {
	Method        string
	Path          string
	ContentType   string
	Authorization string
	Body          []byte
}

type oauthFakeServer struct {
	mu       sync.Mutex
	requests []oauthRecordedRequest
	respond  func(w http.ResponseWriter, r *http.Request, body []byte)
}

func (s *oauthFakeServer) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	body, _ := io.ReadAll(r.Body)
	s.mu.Lock()
	s.requests = append(s.requests, oauthRecordedRequest{
		Method:        r.Method,
		Path:          r.URL.Path,
		ContentType:   r.Header.Get("Content-Type"),
		Authorization: r.Header.Get("Authorization"),
		Body:          body,
	})
	respond := s.respond
	s.mu.Unlock()
	respond(w, r, body)
}

func (s *oauthFakeServer) recorded() []oauthRecordedRequest {
	s.mu.Lock()
	defer s.mu.Unlock()

	return append([]oauthRecordedRequest(nil), s.requests...)
}

func oauthFlowFixture(t *testing.T) (*laraveltest.Client, *models.Workspace, *models.User, *laraveltest.Client) {
	t.Helper()
	client := tests.New(t)
	client.Seed("database")
	ws := client.Create(factories.Workspace)
	owner := client.Create(factories.User)
	memberWithRole(t, client, ws.ID, owner.ID, allPermissions(t, client))

	return client, &ws, &owner, client.ActingAs(&owner)
}

func configureOAuthAppForFlow(t *testing.T, browser *laraveltest.Client, provider, clientID, secret string, extra url.Values) {
	t.Helper()
	form := url.Values{
		"provider":      {provider},
		"client_id":     {clientID},
		"client_secret": {secret},
	}
	for key, values := range extra {
		form[key] = values
	}
	browser.From("/console/oauth-apps").Post("/console/oauth-apps", form).AssertRedirect("/console/oauth-apps")
}

func startOAuthConnectionRequest(t *testing.T, browser *laraveltest.Client, provider, name, returnURI string, options ...string) (*url.URL, string) {
	t.Helper()
	form := url.Values{
		"provider": {provider},
		"name":     {name},
	}
	if returnURI != "" {
		form.Set("return_uri", returnURI)
	}
	if len(options) > 0 {
		form.Set("authorization_options", strings.Join(options, ","))
	}
	response := browser.WithoutRedirects().From("/console/connections").Post("/console/connections/requests", form)
	response.AssertFound()
	parsed, err := url.Parse(response.Header.Get("Location"))
	if err != nil {
		t.Fatalf("parse authorization URL: %v", err)
	}

	return parsed, parsed.Query().Get("state")
}

func oauthStateByState(t *testing.T, client *laraveltest.Client, state string) (models.OAuthState, error) {
	t.Helper()

	return model.Query[models.OAuthState]().WhereEq("state", state).First(client.Context())
}

// BDD local-oauth.feature scenarios 8-10
// BDD connection-lifecycle.feature scenarios 16
// Start authorization redirect and the callback exchange create a self-hosted OAuth2 Connection.
func TestOAuthAuthorizationCodeFlowCreatesConnection(t *testing.T) {
	client, ws, _, browser := oauthFlowFixture(t)
	configureOAuthAppForFlow(t, browser, "airtable", "airtable-client-id", "airtable-client-secret", nil)

	redirect, state := startOAuthConnectionRequest(t, browser, "airtable", "", "/console/connections")
	if redirect.Scheme != "https" || redirect.Host != "airtable.com" || redirect.Path != "/oauth2/v1/authorize" {
		t.Fatalf("authorization URL = %s", redirect)
	}
	query := redirect.Query()
	if query.Get("client_id") != "airtable-client-id" || query.Get("redirect_uri") != oauthTestCallbackURL ||
		query.Get("response_type") != "code" || query.Get("state") != state || state == "" {
		t.Fatalf("authorization query = %v", query)
	}
	if query.Get("scope") != "data.records:read data.records:write schema.bases:read schema.bases:write workspacesAndBases:read" {
		t.Fatalf("scope = %q", query.Get("scope"))
	}
	if query.Get("code_challenge") == "" || query.Get("code_challenge_method") != "S256" {
		t.Fatalf("PKCE query = %v", query)
	}

	page := browser.Get("/console/connections")
	if strings.Contains(page.Body, state) {
		t.Fatal("connections page leaked the OAuth state capability")
	}
	oauthState, err := oauthStateByState(t, client, state)
	if err != nil {
		t.Fatalf("oauth state: %v", err)
	}
	app, err := oauthAppByProvider(t, client, ws.ID, "airtable")
	if err != nil {
		t.Fatalf("oauth app: %v", err)
	}
	if oauthState.WorkspaceID != ws.ID || oauthState.Provider != "airtable" || oauthState.ConnectionName != "default" || oauthState.OAuthAppID != app.ID {
		t.Fatalf("oauth state = %+v", oauthState)
	}
	if oauthState.RedirectURI != oauthTestCallbackURL || oauthState.PKCEVerifierValue() == "" {
		t.Fatalf("oauth state redirect/verifier = %q/%q", oauthState.RedirectURI, oauthState.PKCEVerifierValue())
	}
	if len(oauthState.FlowSecretHash) != 64 {
		t.Fatalf("oauth state flow secret hash = %q, want sha256 hex", oauthState.FlowSecretHash)
	}
	rawVerifier, err := db.From(client.Context()).SelectOne[string](client.Context(), "SELECT pkce_verifier FROM oauth_states WHERE state = ?", state)
	if err != nil {
		t.Fatalf("raw pkce verifier: %v", err)
	}
	if rawVerifier == "" || rawVerifier == oauthState.PKCEVerifierValue() {
		t.Fatalf("pkce_verifier column = %q, want ciphertext", rawVerifier)
	}

	request, err := model.Query[models.ConnectionRequest]().Scope(models.ConnectionRequestForWorkspace(ws.ID)).WhereEq("state", state).First(client.Context())
	if err != nil {
		t.Fatalf("connection request: %v", err)
	}
	if request.AuthType != models.AuthOAuth2 || request.Kind != models.ConnectionRequestLocal ||
		request.Status != models.ConnectionRequestInitiated || request.Value != nil ||
		request.ReturnURI == nil || *request.ReturnURI != "/console/connections" {
		t.Fatalf("connection request = %+v", request)
	}
	if remaining := time.Until(request.ExpiresAt); remaining < 14*time.Minute || remaining > 16*time.Minute {
		t.Fatalf("request expiry = %v", request.ExpiresAt)
	}

	fake := &oauthFakeServer{respond: func(w http.ResponseWriter, r *http.Request, _ []byte) {
		w.Header().Set("content-type", "application/json")
		_, _ = io.WriteString(w, `{"access_token":"airtable-access-token","refresh_token":"airtable-refresh-token","token_type":"Bearer","expires_in":3600,"scope":"data.records:read data.records:write"}`)
	}}
	httpServer := httptest.NewServer(fake)
	t.Cleanup(httpServer.Close)
	routeDefaultClient(t, httpServer)

	callback := browser.Get("/oauth/callback?code=airtable-code&state=" + url.QueryEscape(state))
	callback.AssertRedirect("/console/connections")
	callback.AssertFlash("status", "Connected airtable (default).")

	exchanged := fake.recorded()
	if len(exchanged) != 1 {
		t.Fatalf("token requests = %d, want 1", len(exchanged))
	}
	tokenRequest := exchanged[0]
	expectedBasic := "Basic " + base64.StdEncoding.EncodeToString([]byte("airtable-client-id:airtable-client-secret"))
	if tokenRequest.Method != http.MethodPost || tokenRequest.Path != "/oauth2/v1/token" ||
		tokenRequest.Authorization != expectedBasic || !strings.HasPrefix(tokenRequest.ContentType, "application/x-www-form-urlencoded") {
		t.Fatalf("token request = %+v", tokenRequest)
	}
	form, err := url.ParseQuery(string(tokenRequest.Body))
	if err != nil {
		t.Fatalf("parse token form: %v", err)
	}
	if form.Get("grant_type") != "authorization_code" || form.Get("code") != "airtable-code" ||
		form.Get("redirect_uri") != oauthTestCallbackURL || form.Get("code_verifier") != oauthState.PKCEVerifierValue() {
		t.Fatalf("token form = %v", form)
	}
	if form.Has("client_secret") || form.Has("client_id") {
		t.Fatal("client_secret_basic repeated client credentials in the body")
	}

	connection, err := model.Query[models.Connection]().
		Scope(models.ConnectionForWorkspace(ws.ID)).
		WhereEq("provider", "airtable").
		WhereEq("name", "default").
		First(client.Context())
	if err != nil {
		t.Fatalf("connection: %v", err)
	}
	if connection.AuthType != models.AuthOAuth2 || connection.Source != models.ConnectionSourceSelfHosted ||
		connection.Status != models.ConnectionActive || connection.Revision != 1 || connection.ProviderAccountID != nil {
		t.Fatalf("connection = %+v", connection)
	}
	rawCredentials, err := db.From(client.Context()).SelectOne[string](client.Context(), "SELECT credentials FROM connections WHERE id = ?", connection.ID)
	if err != nil {
		t.Fatalf("raw credentials: %v", err)
	}
	if strings.Contains(rawCredentials, "airtable-access-token") || strings.Contains(rawCredentials, "airtable-refresh-token") {
		t.Fatalf("credentials column holds plaintext token: %q", rawCredentials)
	}
	var credential map[string]any
	if err := json.Unmarshal([]byte(connection.CredentialJSON()), &credential); err != nil {
		t.Fatalf("decode credential: %v", err)
	}
	if credential["authType"] != "oauth2" || credential["accessToken"] != "airtable-access-token" ||
		credential["refreshToken"] != "airtable-refresh-token" || credential["tokenType"] != "Bearer" ||
		credential["oauthAuthorizationId"] != state || credential["oauthAppId"] != float64(app.ID) {
		t.Fatalf("credential = %v", credential)
	}
	if credential["expiresAt"] == "" || credential["expiresAt"] == nil {
		t.Fatalf("credential expiry = %v", credential["expiresAt"])
	}

	settled, err := model.Find[models.ConnectionRequest](client.Context(), request.ID)
	if err != nil {
		t.Fatalf("reload request: %v", err)
	}
	if settled.Status != models.ConnectionRequestConnected || settled.ConnectionID == nil || *settled.ConnectionID != connection.ID ||
		settled.Revision == nil || *settled.Revision != 1 || settled.Value != nil {
		t.Fatalf("settled request = %+v", settled)
	}
	if _, err := oauthStateByState(t, client, state); !db.IsNotFound(err) {
		t.Fatalf("oauth state was not consumed: %v", err)
	}

	// Replaying the state is rejected and creates nothing.
	replay := client.WithoutRedirects().Get("/oauth/callback?code=airtable-code&state=" + url.QueryEscape(state))
	replay.AssertStatus(http.StatusBadRequest)
	count, err := model.Query[models.Connection]().Scope(models.ConnectionForWorkspace(ws.ID)).Count(client.Context())
	if err != nil || count != 1 {
		t.Fatalf("connections after replay = %d, err=%v", count, err)
	}

	// The callback is public: an unknown state is rejected, never redirected to login.
	guest := client.WithoutRedirects().Get("/oauth/callback?state=unknown")
	guest.AssertStatus(http.StatusBadRequest)
}

// BDD local-oauth.feature scenario 36: an OAuth callback is rejected unless it
// comes from the browser session that started the authorization.
func TestOAuthCallbackRequiresInitiatingBrowser(t *testing.T) {
	client, ws, _, browser := oauthFlowFixture(t)
	configureOAuthAppForFlow(t, browser, "airtable", "airtable-client-id", "airtable-client-secret", nil)

	fake := &oauthFakeServer{respond: func(w http.ResponseWriter, r *http.Request, _ []byte) {
		w.Header().Set("content-type", "application/json")
		_, _ = io.WriteString(w, `{"access_token":"airtable-access-token","refresh_token":"airtable-refresh-token","token_type":"Bearer","expires_in":3600}`)
	}}
	httpServer := httptest.NewServer(fake)
	t.Cleanup(httpServer.Close)
	routeDefaultClient(t, httpServer)

	_, state := startOAuthConnectionRequest(t, browser, "airtable", "default", "")

	attacker := client.NewBrowser().WithoutRedirects()
	attacker.Get("/oauth/callback?code=attacker-code&state=" + url.QueryEscape(state)).AssertStatus(http.StatusBadRequest)
	if requests := fake.recorded(); len(requests) != 0 {
		t.Fatalf("unexpected token requests from the wrong browser: %v", requests)
	}
	if _, err := oauthStateByState(t, client, state); err != nil {
		t.Fatalf("state was consumed by the wrong browser: %v", err)
	}
	count, err := model.Query[models.Connection]().Scope(models.ConnectionForWorkspace(ws.ID)).Count(client.Context())
	if err != nil || count != 0 {
		t.Fatalf("connections after rejected callback = %d, err=%v", count, err)
	}

	browser.Get("/oauth/callback?code=airtable-code&state="+url.QueryEscape(state)).
		AssertFlash("status", "Connected airtable (default).")
	if requests := fake.recorded(); len(requests) != 1 {
		t.Fatalf("token requests after legitimate callback = %d, want 1", len(requests))
	}
	connection, err := model.Query[models.Connection]().
		Scope(models.ConnectionForWorkspace(ws.ID)).
		WhereEq("provider", "airtable").
		WhereEq("name", "default").
		First(client.Context())
	if err != nil || connection.Status != models.ConnectionActive {
		t.Fatalf("connection after legitimate callback = %+v err=%v", connection, err)
	}
}

// BDD local-oauth.feature scenario 34: a mixed-auth provider can still create
// a local api_key Connection Request when a credential value is submitted.
func TestMixedAuthProviderStillAcceptsAPIKeyRequest(t *testing.T) {
	client, ws, _, browser := oauthFlowFixture(t)

	browser.WithoutRedirects().From("/console/connections").
		Post("/console/connections/requests", url.Values{
			"provider": {"airtable"},
			"name":     {"legacy"},
			"value":    {`{"apiKey":"legacy-key"}`},
		}).
		AssertRedirect("/console/connections")

	request, err := model.Query[models.ConnectionRequest]().
		Scope(models.ConnectionRequestForWorkspace(ws.ID)).
		WhereEq("name", "legacy").
		First(client.Context())
	if err != nil {
		t.Fatalf("request: %v", err)
	}
	if request.AuthType != models.AuthAPIKey || request.Kind != models.ConnectionRequestLocal || request.Value == nil {
		t.Fatalf("mixed-auth api_key request = %+v, want local api_key request with value", request)
	}
}

// BDD local-oauth.feature scenario 11: reauthorizing the same name rotates the
// Connection revision.
func TestOAuthReauthorizationRotatesConnection(t *testing.T) {
	client, ws, _, browser := oauthFlowFixture(t)
	configureOAuthAppForFlow(t, browser, "airtable", "airtable-client-id", "airtable-client-secret", nil)

	fake := &oauthFakeServer{respond: func(w http.ResponseWriter, r *http.Request, _ []byte) {
		_, _ = io.WriteString(w, `{"access_token":"first-access","refresh_token":"first-refresh","token_type":"Bearer","expires_in":3600}`)
	}}
	httpServer := httptest.NewServer(fake)
	t.Cleanup(httpServer.Close)
	routeDefaultClient(t, httpServer)

	_, state := startOAuthConnectionRequest(t, browser, "airtable", "default", "")
	browser.Get("/oauth/callback?code=first&state="+url.QueryEscape(state)).AssertFlash("status", "Connected airtable (default).")

	fake.mu.Lock()
	fake.respond = func(w http.ResponseWriter, r *http.Request, _ []byte) {
		_, _ = io.WriteString(w, `{"access_token":"second-access","refresh_token":"second-refresh","token_type":"Bearer","expires_in":7200}`)
	}
	fake.mu.Unlock()

	_, nextState := startOAuthConnectionRequest(t, browser, "airtable", "default", "/dashboard")
	browser.WithoutRedirects().Get("/oauth/callback?code=second&state=" + url.QueryEscape(nextState)).AssertRedirect("/dashboard")

	connection, err := model.Query[models.Connection]().
		Scope(models.ConnectionForWorkspace(ws.ID)).
		WhereEq("provider", "airtable").
		First(client.Context())
	if err != nil {
		t.Fatalf("connection: %v", err)
	}
	if connection.Revision != 2 || connection.AuthType != models.AuthOAuth2 || connection.Status != models.ConnectionActive {
		t.Fatalf("rotated connection = %+v", connection)
	}
	var credential map[string]any
	if err := json.Unmarshal([]byte(connection.CredentialJSON()), &credential); err != nil {
		t.Fatalf("decode credential: %v", err)
	}
	if credential["accessToken"] != "second-access" || credential["refreshToken"] != "second-refresh" {
		t.Fatalf("rotated credential = %v", credential)
	}
}

// BDD local-oauth.feature scenario 12: provider-defined token request fields,
// JSON token requests, response envelopes and extra authorization fields.
func TestOAuthTokenRequestVariants(t *testing.T) {
	client, ws, _, browser := oauthFlowFixture(t)
	configureOAuthAppForFlow(t, browser, "tiktok_business", "tt-client", "tt-secret", url.Values{
		"extra[permissionScopeGuide]": {"checklist"},
	})

	redirect, state := startOAuthConnectionRequest(t, browser, "tiktok_business", "default", "")
	if redirect.Host != "business-api.tiktok.com" || redirect.Path != "/portal/auth" {
		t.Fatalf("authorization URL = %s", redirect)
	}
	query := redirect.Query()
	if query.Get("app_id") != "tt-client" || query.Get("client_id") != "" || query.Get("response_type") != "" || query.Get("scope") != "" {
		t.Fatalf("tiktok authorization query = %v", query)
	}

	fake := &oauthFakeServer{respond: func(w http.ResponseWriter, r *http.Request, _ []byte) {
		_, _ = io.WriteString(w, `{"code":0,"message":"OK","data":{"access_token":"tt-access","refresh_token":"tt-refresh","token_type":"Bearer","expires_in":3600}}`)
	}}
	httpServer := httptest.NewServer(fake)
	t.Cleanup(httpServer.Close)
	routeDefaultClient(t, httpServer)

	browser.Get("/oauth/callback?code=tt-code&state=" + url.QueryEscape(state)).AssertRedirect("/console/connections")

	requests := fake.recorded()
	if len(requests) != 1 {
		t.Fatalf("token requests = %d, want 1", len(requests))
	}
	tokenRequest := requests[0]
	if tokenRequest.Path != "/open_api/v1.3/oauth2/access_token/" || !strings.HasPrefix(tokenRequest.ContentType, "application/json") {
		t.Fatalf("token request = %+v", tokenRequest)
	}
	var body map[string]any
	if err := json.Unmarshal(tokenRequest.Body, &body); err != nil {
		t.Fatalf("decode token JSON: %v", err)
	}
	if body["auth_code"] != "tt-code" || body["app_id"] != "tt-client" || body["secret"] != "tt-secret" ||
		body["redirect_uri"] != oauthTestCallbackURL {
		t.Fatalf("token body = %v", body)
	}
	for _, unwanted := range []string{"grant_type", "client_id", "client_secret"} {
		if _, exists := body[unwanted]; exists {
			t.Fatalf("token body contains suppressed field %s: %v", unwanted, body)
		}
	}
	if tokenRequest.Authorization != "" {
		t.Fatalf("client_secret_post sent Authorization header %q", tokenRequest.Authorization)
	}

	connection, err := model.Query[models.Connection]().
		Scope(models.ConnectionForWorkspace(ws.ID)).
		WhereEq("provider", "tiktok_business").
		First(client.Context())
	if err != nil {
		t.Fatalf("connection: %v", err)
	}
	var credential map[string]any
	if err := json.Unmarshal([]byte(connection.CredentialJSON()), &credential); err != nil {
		t.Fatalf("decode credential: %v", err)
	}
	if credential["accessToken"] != "tt-access" || credential["refreshToken"] != "tt-refresh" {
		t.Fatalf("envelope credential = %v", credential)
	}
}

// BDD local-oauth.feature scenario 13: authorization options include required
// options and transitive requirements; unknown options are rejected.
func TestOAuthAuthorizationOptions(t *testing.T) {
	_, _, _, browser := oauthFlowFixture(t)
	configureOAuthAppForFlow(t, browser, "github", "github-client", "github-secret", nil)

	redirect, _ := startOAuthConnectionRequest(t, browser, "github", "default", "", "workflow")
	if got := redirect.Query().Get("scope"); got != "read:user repo workflow" {
		t.Fatalf("github scope = %q, want read:user repo workflow", got)
	}

	defaults, _ := startOAuthConnectionRequest(t, browser, "github", "defaults", "")
	if got := defaults.Query().Get("scope"); got != "read:user repo" {
		t.Fatalf("github default scope = %q, want read:user repo", got)
	}

	blank := browser.WithoutRedirects().From("/console/connections").Post("/console/connections/requests", url.Values{
		"provider":              {"github"},
		"name":                  {"blank"},
		"authorization_options": {""},
	})
	blank.AssertFound()
	blankRedirect, err := url.Parse(blank.Header.Get("Location"))
	if err != nil {
		t.Fatalf("parse blank option authorization URL: %v", err)
	}
	if got := blankRedirect.Query().Get("scope"); got != "read:user repo" {
		t.Fatalf("github blank option scope = %q, want read:user repo (location %s)", got, blankRedirect)
	}

	bad := browser.WithoutRedirects().From("/console/connections").Post("/console/connections/requests", url.Values{
		"provider":              {"github"},
		"authorization_options": {"not-a-scope"},
	})
	bad.AssertStatus(http.StatusUnprocessableEntity)
}

// BDD local-oauth.feature scenario 14: an OAuth2 provider identity query fills
// provider_account_id on completion.
func TestOAuthIdentityQueryFillsProviderAccount(t *testing.T) {
	client, ws, _, browser := oauthFlowFixture(t)
	configureOAuthAppForFlow(t, browser, "twitter", "twitter-client", "twitter-secret", nil)

	fake := &oauthFakeServer{respond: func(w http.ResponseWriter, r *http.Request, _ []byte) {
		switch r.URL.Path {
		case "/2/oauth2/token":
			_, _ = io.WriteString(w, `{"access_token":"twitter-access","refresh_token":"twitter-refresh","token_type":"Bearer","expires_in":3600}`)
		case "/2/users/me":
			_, _ = io.WriteString(w, `{"data":{"id":"4242","username":"alice"}}`)
		default:
			http.NotFound(w, r)
		}
	}}
	httpServer := httptest.NewServer(fake)
	t.Cleanup(httpServer.Close)
	routeDefaultClient(t, httpServer)

	_, state := startOAuthConnectionRequest(t, browser, "twitter", "default", "")
	browser.Get("/oauth/callback?code=twitter-code&state=" + url.QueryEscape(state)).AssertRedirect("/console/connections")

	connection, err := model.Query[models.Connection]().
		Scope(models.ConnectionForWorkspace(ws.ID)).
		WhereEq("provider", "twitter").
		First(client.Context())
	if err != nil {
		t.Fatalf("connection: %v", err)
	}
	if connection.ProviderAccountID == nil || *connection.ProviderAccountID != "4242" {
		t.Fatalf("provider_account_id = %v, want 4242", connection.ProviderAccountID)
	}
	var identityRequest *oauthRecordedRequest
	for _, request := range fake.recorded() {
		if request.Path == "/2/users/me" {
			copied := request
			identityRequest = &copied
		}
	}
	if identityRequest == nil || identityRequest.Authorization != "Bearer twitter-access" {
		t.Fatalf("identity request = %+v, want Bearer twitter-access", identityRequest)
	}
}

// BDD local-oauth.feature scenarios 15,23: expired OAuth states are rejected
// by the callback and removed by the expire job.
func TestExpireRequestsRemovesExpiredOAuthStates(t *testing.T) {
	client, _, _, browser := oauthFlowFixture(t)
	configureOAuthAppForFlow(t, browser, "airtable", "airtable-client-id", "airtable-client-secret", nil)
	_, state := startOAuthConnectionRequest(t, browser, "airtable", "default", "")

	if _, err := db.Exec(client.Context(), "UPDATE oauth_states SET expires_at = ? WHERE state = ?", time.Now().Add(-time.Minute), state); err != nil {
		t.Fatalf("expire state: %v", err)
	}
	client.WithoutRedirects().Get("/oauth/callback?code=code&state=" + url.QueryEscape(state)).AssertStatus(http.StatusBadRequest)
	if _, err := services.From(client.Context()).Connections.ExpireRequests(client.Context(), time.Now()); err != nil {
		t.Fatalf("expire requests: %v", err)
	}
	if _, err := oauthStateByState(t, client, state); !db.IsNotFound(err) {
		t.Fatalf("expired oauth state still exists: %v", err)
	}
}

// BDD local-oauth.feature scenario 12: a public OAuth client sends only its
// client_id and no client secret.
func TestOAuthPublicClientTokenRequest(t *testing.T) {
	client, ws, _, browser := oauthFlowFixture(t)
	configureOAuthAppForFlow(t, browser, "posthog", "posthog-client", "", nil)

	_, state := startOAuthConnectionRequest(t, browser, "posthog", "default", "")

	fake := &oauthFakeServer{respond: func(w http.ResponseWriter, r *http.Request, _ []byte) {
		_, _ = io.WriteString(w, `{"access_token":"posthog-access","refresh_token":"posthog-refresh","token_type":"Bearer","expires_in":3600}`)
	}}
	httpServer := httptest.NewServer(fake)
	t.Cleanup(httpServer.Close)
	routeDefaultClient(t, httpServer)

	browser.Get("/oauth/callback?code=posthog-code&state=" + url.QueryEscape(state)).AssertRedirect("/console/connections")

	requests := fake.recorded()
	if len(requests) != 1 {
		t.Fatalf("token requests = %d, want 1", len(requests))
	}
	tokenRequest := requests[0]
	if tokenRequest.Path != "/oauth/token/" || tokenRequest.Authorization != "" {
		t.Fatalf("token request = %+v", tokenRequest)
	}
	form, err := url.ParseQuery(string(tokenRequest.Body))
	if err != nil {
		t.Fatalf("parse token form: %v", err)
	}
	if form.Get("client_id") != "posthog-client" || form.Has("client_secret") {
		t.Fatalf("public client token form = %v", form)
	}
	connection, err := model.Query[models.Connection]().
		Scope(models.ConnectionForWorkspace(ws.ID)).
		WhereEq("provider", "posthog").
		First(client.Context())
	if err != nil {
		t.Fatalf("connection: %v", err)
	}
	if !strings.Contains(connection.CredentialJSON(), "posthog-access") {
		t.Fatalf("credential = %s", connection.CredentialJSON())
	}
}

// BDD local-oauth.feature scenario 16: denying authorization fails the request
// with a readable Console message and creates nothing.
func TestOAuthAuthorizationDenied(t *testing.T) {
	client, ws, _, browser := oauthFlowFixture(t)
	configureOAuthAppForFlow(t, browser, "airtable", "airtable-client-id", "airtable-client-secret", nil)
	_, state := startOAuthConnectionRequest(t, browser, "airtable", "default", "/console/connections")

	fake := &oauthFakeServer{respond: func(w http.ResponseWriter, r *http.Request, _ []byte) {
		t.Error("token endpoint was called after authorization denial")
		http.Error(w, "unexpected", http.StatusInternalServerError)
	}}
	httpServer := httptest.NewServer(fake)
	t.Cleanup(httpServer.Close)
	routeDefaultClient(t, httpServer)

	page := browser.Get("/oauth/callback?error=access_denied&state=" + url.QueryEscape(state))
	page.AssertRedirect("/console/connections")
	page.AssertFlash("error", "Authorization was denied.")

	request, err := model.Query[models.ConnectionRequest]().
		Scope(models.ConnectionRequestForWorkspace(ws.ID)).
		WhereEq("state", state).
		First(client.Context())
	if err != nil {
		t.Fatalf("request: %v", err)
	}
	if request.Status != models.ConnectionRequestFailed || request.ErrorCode == nil || *request.ErrorCode != "access_denied" ||
		request.ErrorMessage == nil || *request.ErrorMessage != "Authorization was denied." || request.Value != nil {
		t.Fatalf("failed request = %+v", request)
	}
	count, err := model.Query[models.Connection]().Scope(models.ConnectionForWorkspace(ws.ID)).Count(client.Context())
	if err != nil || count != 0 {
		t.Fatalf("connections = %d err=%v, want none", count, err)
	}
}

// BDD local-oauth.feature scenario 16: callback error descriptions redact
// callback secrets before they are stored or flashed.
func TestOAuthCallbackErrorDescriptionRedactsSecrets(t *testing.T) {
	client, ws, _, browser := oauthFlowFixture(t)
	configureOAuthAppForFlow(t, browser, "airtable", "airtable-client-id", "airtable-client-secret", nil)
	_, state := startOAuthConnectionRequest(t, browser, "airtable", "default", "/console/connections")

	description := "provider rejected " + state + " and callback-code"
	page := browser.Get("/oauth/callback?error=server_error&code=callback-code&error_description=" +
		url.QueryEscape(description) + "&state=" + url.QueryEscape(state))
	page.AssertRedirect("/console/connections")
	page.AssertFlash("error", "provider rejected [redacted] and [redacted]")

	request, err := model.Query[models.ConnectionRequest]().
		Scope(models.ConnectionRequestForWorkspace(ws.ID)).
		WhereEq("provider", "airtable").
		WhereEq("name", "default").
		First(client.Context())
	if err != nil {
		t.Fatalf("request: %v", err)
	}
	if request.ErrorMessage == nil || strings.Contains(*request.ErrorMessage, state) ||
		strings.Contains(*request.ErrorMessage, "callback-code") {
		t.Fatalf("failed request error_message = %v, want redacted", request.ErrorMessage)
	}
}

// BDD local-oauth.feature scenarios 17
// BDD credential-security.feature scenarios 7
// A token exchange failure is recorded without leaking secrets.
func TestOAuthTokenExchangeFailureRedactsSecrets(t *testing.T) {
	client, ws, _, browser := oauthFlowFixture(t)
	const secret = "airtable-client-secret"
	configureOAuthAppForFlow(t, browser, "airtable", "airtable-client-id", secret, nil)
	_, state := startOAuthConnectionRequest(t, browser, "airtable", "default", "/console/connections")

	fake := &oauthFakeServer{respond: func(w http.ResponseWriter, r *http.Request, _ []byte) {
		w.WriteHeader(http.StatusBadRequest)
		_, _ = io.WriteString(w, `{"error":"invalid_grant","error_description":"could not redeem `+secret+` and airtable-code"}`)
	}}
	httpServer := httptest.NewServer(fake)
	t.Cleanup(httpServer.Close)
	routeDefaultClient(t, httpServer)

	page := browser.Get("/oauth/callback?code=airtable-code&state=" + url.QueryEscape(state))
	page.AssertRedirect("/console/connections")
	if strings.Contains(page.Body, secret) {
		t.Fatal("client secret leaked into the callback response")
	}
	if !strings.Contains(page.Body, "[redacted]") {
		t.Fatalf("flash message did not show the redacted provider error: %s", page.Body)
	}

	request, err := model.Query[models.ConnectionRequest]().
		Scope(models.ConnectionRequestForWorkspace(ws.ID)).
		WhereEq("state", state).
		First(client.Context())
	if err != nil {
		t.Fatalf("request: %v", err)
	}
	if request.Status != models.ConnectionRequestFailed || request.ErrorCode == nil || *request.ErrorCode != "oauth_token_exchange_failed" {
		t.Fatalf("failed request = %+v", request)
	}
	if request.ErrorMessage == nil || strings.Contains(*request.ErrorMessage, secret) {
		t.Fatalf("request error_message = %v, want redacted", request.ErrorMessage)
	}
	count, err := model.Query[models.Connection]().Scope(models.ConnectionForWorkspace(ws.ID)).Count(client.Context())
	if err != nil || count != 0 {
		t.Fatalf("connections = %d err=%v, want none", count, err)
	}
}

// BDD local-oauth.feature scenario 18: a provider that omits a required scope
// fails the request with scope_missing.
func TestOAuthScopeMissingFailsRequest(t *testing.T) {
	client, ws, _, browser := oauthFlowFixture(t)
	configureOAuthAppForFlow(t, browser, "github", "github-client", "github-secret", nil)
	_, state := startOAuthConnectionRequest(t, browser, "github", "default", "", "repo")

	fake := &oauthFakeServer{respond: func(w http.ResponseWriter, r *http.Request, _ []byte) {
		_, _ = io.WriteString(w, `{"access_token":"github-access","token_type":"Bearer","scope":"repo"}`)
	}}
	httpServer := httptest.NewServer(fake)
	t.Cleanup(httpServer.Close)
	routeDefaultClient(t, httpServer)

	page := browser.Get("/oauth/callback?code=github-code&state=" + url.QueryEscape(state))
	page.AssertRedirect("/console/connections")
	page.AssertFlash("error", "The provider did not grant required OAuth scopes.")

	request, err := model.Query[models.ConnectionRequest]().
		Scope(models.ConnectionRequestForWorkspace(ws.ID)).
		WhereEq("state", state).
		First(client.Context())
	if err != nil {
		t.Fatalf("request: %v", err)
	}
	if request.Status != models.ConnectionRequestFailed || request.ErrorCode == nil || *request.ErrorCode != "scope_missing" {
		t.Fatalf("failed request = %+v", request)
	}
	count, err := model.Query[models.Connection]().Scope(models.ConnectionForWorkspace(ws.ID)).Count(client.Context())
	if err != nil || count != 0 {
		t.Fatalf("connections = %d err=%v, want none", count, err)
	}
}

// BDD local-oauth.feature scenario 19: starting without an OAuth App fails
// with oauth_client_config_required and does not redirect.
func TestOAuthStartRequiresConfiguredApp(t *testing.T) {
	client, ws, _, browser := oauthFlowFixture(t)
	response := browser.WithoutRedirects().From("/console/connections").Post("/console/connections/requests", url.Values{
		"provider": {"github"},
		"name":     {"default"},
	})
	response.AssertStatus(http.StatusUnprocessableEntity)
	if got := response.Header.Get("X-Error-Code"); got != "oauth_client_config_required" {
		t.Fatalf("X-Error-Code = %q, want oauth_client_config_required", got)
	}
	var runtimeError *contract.RuntimeError
	if !errors.As(response.Cause, &runtimeError) || runtimeError.Code != "oauth_client_config_required" {
		t.Fatalf("cause = %v, want oauth_client_config_required", response.Cause)
	}
	if count, err := model.Query[models.ConnectionRequest]().Scope(models.ConnectionRequestForWorkspace(ws.ID)).Count(client.Context()); err != nil || count != 0 {
		t.Fatalf("requests = %d err=%v, want none", count, err)
	}
	if count, err := model.Query[models.OAuthState]().Scope(models.OAuthStateForWorkspace(ws.ID)).Count(client.Context()); err != nil || count != 0 {
		t.Fatalf("oauth states = %d err=%v, want none", count, err)
	}
}

// BDD local-oauth.feature scenario 20: a return URI only accepts a local path.
func TestOAuthStartRejectsExternalReturnURI(t *testing.T) {
	client, ws, _, browser := oauthFlowFixture(t)
	configureOAuthAppForFlow(t, browser, "airtable", "airtable-client-id", "airtable-client-secret", nil)

	for _, returnURI := range []string{"https://evil.example/steal", "//evil.example/steal", "javascript:alert(1)"} {
		browser.WithoutRedirects().From("/console/connections").Post("/console/connections/requests", url.Values{
			"provider":   {"airtable"},
			"name":       {"default"},
			"return_uri": {returnURI},
		}).AssertInvalid("return_uri")
	}
	if count, err := model.Query[models.ConnectionRequest]().Scope(models.ConnectionRequestForWorkspace(ws.ID)).Count(client.Context()); err != nil || count != 0 {
		t.Fatalf("requests = %d err=%v, want none", count, err)
	}
}

// BDD local-oauth.feature scenarios 21
// BDD connection-lifecycle.feature scenarios 17
// An authorization started before the connection name was retired cannot recreate it.
func TestOAuthRetirementFenceBlocksStaleAuthorization(t *testing.T) {
	client, ws, _, browser := oauthFlowFixture(t)
	configureOAuthAppForFlow(t, browser, "airtable", "airtable-client-id", "airtable-client-secret", nil)
	_, state := startOAuthConnectionRequest(t, browser, "airtable", "fenced", "")

	// The name is retired after the authorization started: generation moves to 1
	// while the state still holds generation 0.
	if err := model.Create(client.Context(), &models.ConnectionRetirement{
		WorkspaceID: ws.ID,
		Provider:    "airtable",
		Name:        "fenced",
		Generation:  1,
	}); err != nil {
		t.Fatalf("create retirement: %v", err)
	}

	fake := &oauthFakeServer{respond: func(w http.ResponseWriter, r *http.Request, _ []byte) {
		_, _ = io.WriteString(w, `{"access_token":"fenced-access","refresh_token":"fenced-refresh","token_type":"Bearer","expires_in":3600}`)
	}}
	httpServer := httptest.NewServer(fake)
	t.Cleanup(httpServer.Close)
	routeDefaultClient(t, httpServer)

	page := browser.Get("/oauth/callback?code=fenced-code&state=" + url.QueryEscape(state))
	page.AssertRedirect("/console/connections")
	page.AssertFlash("error", "The connection was retired during authorization.")

	request, err := model.Query[models.ConnectionRequest]().
		Scope(models.ConnectionRequestForWorkspace(ws.ID)).
		WhereEq("state", state).
		First(client.Context())
	if err != nil {
		t.Fatalf("request: %v", err)
	}
	if request.Status != models.ConnectionRequestFailed || request.ErrorCode == nil || *request.ErrorCode != "connection_retired" {
		t.Fatalf("failed request = %+v", request)
	}
	count, err := model.Query[models.Connection]().
		Scope(models.ConnectionForWorkspace(ws.ID)).
		WhereEq("name", "fenced").
		Count(client.Context())
	if err != nil || count != 0 {
		t.Fatalf("fenced connections = %d err=%v, want none", count, err)
	}
}

// BDD local-oauth.feature scenarios 22
// BDD connection-lifecycle.feature scenarios 18
// A rejected OAuth2 identity query leaves the previous Connection revision and credentials unchanged.
func TestOAuthIdentityRejectionPreservesConnection(t *testing.T) {
	client, ws, _, browser := oauthFlowFixture(t)
	configureOAuthAppForFlow(t, browser, "twitter", "twitter-client", "twitter-secret", nil)

	var rejectIdentity bool
	var fake *oauthFakeServer
	fake = &oauthFakeServer{respond: func(w http.ResponseWriter, r *http.Request, _ []byte) {
		switch r.URL.Path {
		case "/2/oauth2/token":
			_, _ = io.WriteString(w, `{"access_token":"twitter-access","refresh_token":"twitter-refresh","token_type":"Bearer","expires_in":3600}`)
		case "/2/users/me":
			fake.mu.Lock()
			rejected := rejectIdentity
			fake.mu.Unlock()
			if rejected {
				w.WriteHeader(http.StatusUnauthorized)
				_, _ = io.WriteString(w, `{"title":"token rejected"}`)
				return
			}
			_, _ = io.WriteString(w, `{"data":{"id":"4242","username":"alice"}}`)
		default:
			http.NotFound(w, r)
		}
	}}
	httpServer := httptest.NewServer(fake)
	t.Cleanup(httpServer.Close)
	routeDefaultClient(t, httpServer)

	_, firstState := startOAuthConnectionRequest(t, browser, "twitter", "default", "")
	browser.Get("/oauth/callback?code=first&state=" + url.QueryEscape(firstState)).AssertRedirect("/console/connections")
	before, err := model.Query[models.Connection]().
		Scope(models.ConnectionForWorkspace(ws.ID)).
		WhereEq("provider", "twitter").
		First(client.Context())
	if err != nil {
		t.Fatalf("initial connection: %v", err)
	}
	if before.Revision != 1 || before.ProviderAccountID == nil || *before.ProviderAccountID != "4242" {
		t.Fatalf("initial connection = %+v", before)
	}

	fake.mu.Lock()
	rejectIdentity = true
	fake.mu.Unlock()

	_, secondState := startOAuthConnectionRequest(t, browser, "twitter", "default", "")
	page := browser.Get("/oauth/callback?code=second&state=" + url.QueryEscape(secondState))
	page.AssertRedirect("/console/connections")
	if !strings.Contains(page.Body, "token rejected") {
		t.Fatalf("callback response lacks the identity rejection message: %s", page.Body)
	}

	after, err := model.Query[models.Connection]().
		Scope(models.ConnectionForWorkspace(ws.ID)).
		WhereEq("provider", "twitter").
		First(client.Context())
	if err != nil {
		t.Fatalf("reload connection: %v", err)
	}
	if after.Revision != before.Revision || after.Status != models.ConnectionActive ||
		after.CredentialJSON() != before.CredentialJSON() ||
		after.ProviderAccountID == nil || *after.ProviderAccountID != "4242" {
		t.Fatalf("connection changed after rejection: before=%+v after=%+v", before, after)
	}
	request, err := model.Query[models.ConnectionRequest]().
		Scope(models.ConnectionRequestForWorkspace(ws.ID)).
		WhereEq("state", secondState).
		First(client.Context())
	if err != nil {
		t.Fatalf("request: %v", err)
	}
	if request.Status != models.ConnectionRequestFailed || request.ErrorCode == nil || *request.ErrorCode != contract.ErrCredentialInvalid.Code {
		t.Fatalf("failed request = %+v", request)
	}
}
